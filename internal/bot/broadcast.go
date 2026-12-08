/*
 * TgMusicBot - Telegram Music Bot
 *  Copyright (c) 2025-2026 Ashok Shau
 *
 *  Licensed under GNU GPL v3
 *  See https://github.com/AshokShau/TgMusicBot
 */

package bot

import (
	"ashokshau/tgmusic/internal/db"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	td "github.com/AshokShau/gotdbot"
)

// 0 = idle, 1 = sending, 2 = stopping.
var broadcastState atomic.Int32

func getFloodWait(err error) int {
	var tdErr *td.Error
	if errors.As(err, &tdErr) {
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
		count, ucount, failed := 0, 0, 0
		stopped := false

		for _, chatID := range targets {
			if broadcastState.Load() == 2 {
				stopped = true
				break
			}

			var errSend error
			if groupsMap[chatID] {
				_, errSend = c.GetChat(chatID)
			}
			if broadcastState.Load() == 2 {
				stopped = true
				break
			}
			if errSend == nil {
				floodDeadline := time.Now().Add(2 * time.Minute)
				for {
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
					retryAt := time.Now().Add(time.Duration(wait+1) * time.Second)
					if retryAt.After(floodDeadline) {
						break
					}
					c.Logger.Warn("Broadcast flood wait", "chat_id", chatID, "retry_after_seconds", wait)
					for time.Now().Before(retryAt) && broadcastState.Load() != 2 {
						pause := min(time.Until(retryAt), time.Second)
						time.Sleep(pause)
					}
					if broadcastState.Load() == 2 {
						stopped = true
						break
					}
				}
			}
			if stopped {
				break
			}

			if errSend == nil {
				if groupsMap[chatID] {
					count++
				} else {
					ucount++
				}
			} else {
				failed++
				c.Logger.Warn("Broadcast delivery failed", "chat_id", chatID, "error", errSend)
				failedBuilder.WriteString(fmt.Sprintf("%d - %v\n", chatID, errSend))
			}
			time.Sleep(200 * time.Millisecond)
		}

		status := "ended"
		if stopped {
			status = "stopped"
		}
		text := fmt.Sprintf("Broadcast %s.\nGroups: %d\nUsers: %d\nFailed: %d\nProcessed: %d/%d", status, count, ucount, failed, count+ucount+failed, len(targets))
		failedStr := failedBuilder.String()
		if _, err := sentMsg.EditText(c, text, nil); err != nil {
			c.Logger.Warn("Could not update broadcast status", "error", err)
		}

		if failedStr != "" {
			errFile := filepath.Join(
				os.TempDir(),
				fmt.Sprintf("errors_%d.txt", time.Now().UnixNano()),
			)

			if err := os.WriteFile(errFile, []byte(failedStr), 0600); err == nil {
				defer os.Remove(errFile)

				_, errSendDoc := m.ReplyDocument(
					c,
					td.InputFileLocal{Path: errFile},
					&td.SendDocumentOpts{Caption: "Broadcast delivery errors"},
				)

				if errSendDoc != nil {
					c.Logger.Warn("Could not send broadcast error report", "error", errSendDoc)
				}
			} else {
				c.Logger.Warn("Could not write broadcast error report", "error", err)
			}
		}
	}()

	return td.EndGroups
}
