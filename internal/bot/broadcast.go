/*
 * TgMusicBot - Telegram Music Bot
 *  Copyright (c) 2025-2026 Ashok Shau
 *
 *  Licensed under GNU GPL v3
 *  See https://github.com/AshokShau/TgMusicBot
 */

package bot

import (
	"ashokshau/tgmusic/internal/cache"
	"ashokshau/tgmusic/internal/config"
	"ashokshau/tgmusic/internal/db"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	td "github.com/AshokShau/gotdbot"
)

// 0 = idle, 1 = sending, 2 = stopping.
var broadcastState atomic.Int32

const broadcastCleanupPrefix = "broadcast_cleanup_"

type broadcastErrorReport struct {
	mu            sync.Mutex
	chatID        int64
	messageID     int64
	groups        []int64
	users         []int64
	removedGroups int
	removedUsers  int
	processing    bool
	complete      bool
}

var broadcastErrorReports = cache.NewCache[*broadcastErrorReport](24 * time.Hour)

func broadcastCleanupKeyboard(token string, count int) *td.ReplyMarkupInlineKeyboard {
	return &td.ReplyMarkupInlineKeyboard{Rows: [][]td.InlineKeyboardButton{{{
		Text: fmt.Sprintf("Remove %d failed IDs from DB", count),
		Type: &td.InlineKeyboardButtonTypeCallback{Data: []byte(broadcastCleanupPrefix + token)},
	}}}}
}

func newBroadcastReportToken() (string, error) {
	var bytes [12]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}

func broadcastCleanupHandler(c *td.Client, cb *td.UpdateNewCallbackQuery) error {
	allowed := slices.Contains(config.DEVS, cb.SenderUserId)
	if !allowed {
		_ = cb.Answer(c, "Only developers can remove broadcast recipients.", &td.CallbackAnswerOpts{ShowAlert: true})
		return td.EndGroups
	}
	token := strings.TrimPrefix(cb.DataString(), broadcastCleanupPrefix)
	report, ok := broadcastErrorReports.Get(token)
	if !ok || report.chatID != cb.ChatId || report.messageID != cb.MessageId {
		_ = cb.Answer(c, "This cleanup button has expired. Run a new broadcast.", &td.CallbackAnswerOpts{ShowAlert: true})
		return td.EndGroups
	}
	report.mu.Lock()
	if report.complete {
		report.mu.Unlock()
		_ = cb.Answer(c, "These failed IDs were already removed.", nil)
		return td.EndGroups
	}
	if report.processing {
		report.mu.Unlock()
		_ = cb.Answer(c, "Cleanup is already running.", nil)
		return td.EndGroups
	}
	report.processing = true
	report.mu.Unlock()
	_ = cb.Answer(c, "Removing failed IDs from the database...", nil)

	go func() {
		defer func() {
			report.mu.Lock()
			report.processing = false
			report.mu.Unlock()
		}()
		var failures []string
		if err := db.Instance.RemoveChats(report.groups); err != nil {
			failures = append(failures, fmt.Sprintf("groups: %v", err))
		} else {
			report.removedGroups += len(report.groups)
			report.groups = nil
		}
		if err := db.Instance.RemoveUsers(report.users); err != nil {
			failures = append(failures, fmt.Sprintf("users: %v", err))
		} else {
			report.removedUsers += len(report.users)
			report.users = nil
		}
		if len(failures) > 0 {
			c.Logger.Warn("Broadcast cleanup failed", "errors", strings.Join(failures, "; "))
			if _, err := c.EditMessageCaption(cb.ChatId, cb.MessageId,
				fmt.Sprintf("Broadcast delivery errors. Removed groups: %d, users: %d. Cleanup failed; tap again to retry.", report.removedGroups, report.removedUsers),
				&td.EditMessageCaptionOpts{ReplyMarkup: broadcastCleanupKeyboard(token, len(report.groups)+len(report.users))}); err != nil {
				c.Logger.Warn("Could not update broadcast cleanup failure", "error", err)
			}
			return
		}
		if _, err := c.EditMessageCaption(cb.ChatId, cb.MessageId,
			fmt.Sprintf("Broadcast delivery errors. Removed %d groups and %d users from DB.", report.removedGroups, report.removedUsers),
			&td.EditMessageCaptionOpts{}); err != nil {
			c.Logger.Warn("Could not update broadcast cleanup report", "error", err)
		} else {
			report.mu.Lock()
			report.complete = true
			report.mu.Unlock()
			broadcastErrorReports.Delete(token)
		}
	}()
	return td.EndGroups
}

func getFloodWait(err error) int {
	if tdErr, ok := errors.AsType[*td.Error](err); ok {
		return tdErr.GetRetryAfter()
	}
	return 0
}

func cancelBroadcastHandler(c *td.Client, m *td.Message) error {
	if !isDev(c, m) {
		return td.EndGroups
	}

	if broadcastState.Load() == 0 {
		_, _ = m.ReplyText(c, "No broadcast in progress.", nil)
		return td.EndGroups
	}

	broadcastState.CompareAndSwap(1, 2)
	_, _ = m.ReplyText(c, "Stopping broadcast...", nil)
	return td.EndGroups
}

func broadcastHandler(c *td.Client, m *td.Message) error {
	if !isDev(c, m) {
		return td.EndGroups
	}

	if broadcastState.Load() != 0 {
		_, _ = m.ReplyText(c, "A broadcast is already in progress.", nil)
		return td.EndGroups
	}

	reply, err := m.GetRepliedMessage(c)
	if err != nil {
		usage := `Please reply to a message to broadcast.

Usage:
-chat  : groups only
-user  : users only
-both  : groups + users (default)
-copy  : send as copy

Examples:
/broadcast
/broadcast -chat
/broadcast -user -copy
`

		_, _ = m.ReplyText(c, usage, nil)
		return td.EndGroups
	}

	args := strings.Fields(Args(m))

	copyMode := false
	mode := "both" // default

	for _, a := range args {
		switch a {
		case "-copy":
			copyMode = true
		case "-chat":
			mode = "chat"
		case "-user":
			mode = "user"
		case "-both":
			mode = "both"
		}
	}

	var chats, users []int64
	if mode != "user" {
		chats, err = db.Instance.GetAllChats()
		if err != nil {
			_, _ = m.ReplyText(c, fmt.Sprintf("Could not load broadcast groups: %v", err), nil)
			return td.EndGroups
		}
	}
	if mode != "chat" {
		users, err = db.Instance.GetAllUsers()
		if err != nil {
			_, _ = m.ReplyText(c, fmt.Sprintf("Could not load broadcast users: %v", err), nil)
			return td.EndGroups
		}
	}

	groupsMap := make(map[int64]bool, len(chats))
	seen := make(map[int64]bool, len(chats)+len(users))
	var targets []int64
	for _, id := range chats {
		if id == 0 || id == c.Me().Id || seen[id] {
			continue
		}
		seen[id] = true
		groupsMap[id] = true
		targets = append(targets, id)
	}
	for _, id := range users {
		if id == 0 || id == c.Me().Id || seen[id] {
			continue
		}
		seen[id] = true
		targets = append(targets, id)
	}

	if len(targets) == 0 {
		_, _ = m.ReplyText(c, "No targets found.", nil)
		return td.EndGroups
	}

	if !broadcastState.CompareAndSwap(0, 1) {
		_, _ = m.ReplyText(c, "A broadcast is already in progress.", nil)
		return td.EndGroups
	}

	sentMsg, err := m.ReplyText(c, fmt.Sprintf("Broadcast started. Targets: %d", len(targets)), nil)
	if err != nil {
		broadcastState.Store(0)
		return err
	}

	go func() {
		defer broadcastState.Store(0)

		var failedBuilder strings.Builder
		count, ucount, failed, rateLimited := 0, 0, 0, 0
		var failedGroups, failedUsers []int64
		stopped := false

		for _, chatID := range targets {
			if broadcastState.Load() == 2 {
				stopped = true
				break
			}

			var errSend error
			skippedForFlood := false
			for attempt := 0; attempt < 2; attempt++ {
				if broadcastState.Load() == 2 {
					stopped = true
					break
				}
				if copyMode {
					_, errSend = reply.Copy(c, chatID, &td.CopyMessageOpts{ReplyMarkup: reply.ReplyMarkup})
				} else {
					_, errSend = reply.Forward(c, chatID, &td.ForwardMessageOpts{})
				}
				if errSend == nil {
					break
				}
				wait := getFloodWait(errSend)
				if wait <= 0 {
					break
				}
				retryAt := time.Now().Add(time.Duration(wait+10) * time.Second)
				c.Logger.Warn("Broadcast paused by Telegram flood wait", "chat_id", chatID, "retry_after_seconds", wait)
				for time.Now().Before(retryAt) && broadcastState.Load() != 2 {
					time.Sleep(min(time.Until(retryAt), time.Second))
				}
				if broadcastState.Load() == 2 {
					stopped = true
					break
				}
				if attempt == 1 {
					skippedForFlood = true
				}
			}
			if stopped {
				break
			}
			if skippedForFlood {
				rateLimited++
				fmt.Fprintf(&failedBuilder, "%d - %v (rate limited; kept in DB)\n", chatID, errSend)
				continue
			}

			if errSend == nil {
				if groupsMap[chatID] {
					count++
				} else {
					ucount++
				}
				if broadcastState.Load() != 2 {
					time.Sleep(200 * time.Millisecond)
				}
			} else {
				failed++
				if groupsMap[chatID] {
					failedGroups = append(failedGroups, chatID)
				} else {
					failedUsers = append(failedUsers, chatID)
				}
				c.Logger.Warn("Broadcast delivery failed", "chat_id", chatID, "error", errSend)
				fmt.Fprintf(&failedBuilder, "%d - %v\n", chatID, errSend)
			}
		}

		status := "ended"
		if stopped {
			status = "stopped"
		}
		text := fmt.Sprintf("Broadcast %s.\nGroups: %d\nUsers: %d\nFailed: %d\nSkipped after 429: %d\nProcessed: %d/%d", status, count, ucount, failed, rateLimited, count+ucount+failed+rateLimited, len(targets))
		failedStr := failedBuilder.String()
		if _, err := sentMsg.EditText(c, text, nil); err != nil {
			c.Logger.Warn("Could not update broadcast status", "error", err)
		}

		if failedStr != "" {
			errFile := filepath.Join(
				os.TempDir(),
				fmt.Sprintf("errors_%d.txt", time.Now().UnixNano()),
			)

			if err = os.WriteFile(errFile, []byte(failedStr), 0600); err == nil {
				defer os.Remove(errFile)
				var token string
				var markup td.ReplyMarkup
				caption := "Broadcast delivery errors."
				if failed > 0 {
					caption = fmt.Sprintf("Broadcast delivery errors. %d failed IDs can be removed from DB.", failed)
					if tokenValue, tokenErr := newBroadcastReportToken(); tokenErr != nil {
						c.Logger.Warn("Could not create broadcast cleanup button", "error", tokenErr)
					} else {
						token = tokenValue
						markup = broadcastCleanupKeyboard(token, failed)
					}
				}

				reportMsg, errSendDoc := m.ReplyDocument(
					c,
					td.InputFileLocal{Path: errFile},
					&td.SendDocumentOpts{Caption: caption, ReplyMarkup: markup},
				)

				if errSendDoc != nil {
					c.Logger.Warn("Could not send broadcast error report", "error", errSendDoc)
				} else if token != "" && reportMsg != nil {
					broadcastErrorReports.Set(token, &broadcastErrorReport{chatID: reportMsg.ChatId, messageID: reportMsg.Id, groups: failedGroups, users: failedUsers})
				} else if token != "" {
					c.Logger.Warn("Broadcast error report returned no message; cleanup button is unavailable")
				}
			} else {
				c.Logger.Warn("Could not write broadcast error report", "error", err)
			}
		}
	}()

	return td.EndGroups
}
