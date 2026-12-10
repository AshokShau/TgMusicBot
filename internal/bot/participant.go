/*
 * TgMusicBot - Telegram Music Bot
 *  Copyright (c) 2025-2026 Ashok Shau
 *
 *  Licensed under GNU GPL v3
 */

package bot

import (
	"ashokshau/tgmusic/internal/cache"
	"ashokshau/tgmusic/internal/calls"
	"ashokshau/tgmusic/internal/config"
	"ashokshau/tgmusic/internal/db"
	"fmt"
	"strconv"
	"strings"

	"github.com/AshokShau/gotdbot"
	"github.com/AshokShau/gotdbot/logger"
)

var log = logger.New()

func handleParticipant(client *gotdbot.Client, update *gotdbot.UpdateChatMember) error {
	chatID := update.ChatId
	if chatID >= 0 {
		return gotdbot.EndGroups
	}

	userID := SenderID(update.NewChatMember.MemberId)
	oldStatus := update.OldChatMember.Status
	newStatus := update.NewChatMember.Status
	if isAdmin(oldStatus) || isAdmin(newStatus) {
		cache.UpdateAdminCache(chatID, update.NewChatMember)
	}
	if userID == client.Me().Id {
		if isInactiveBotStatus(newStatus) {
			if err := db.Instance.RemoveChat(chatID); err != nil {
				client.Logger.Error("Failed to remove departed bot chat from DB", "chat_id", chatID, "error", err)
			}
			cache.ChatCache.ClearChat(chatID)
			calls.Calls.UpdateMembership(chatID, userID, newStatus)
			if err := calls.Calls.Stop(chatID, true); err != nil {
				client.Logger.Error("Failed to stop VC after bot removal", "chat_id", chatID, "error", err)
			}
			return gotdbot.EndGroups
		}
		if isActiveBotStatus(newStatus) && !isActiveBotStatus(oldStatus) {
			if err := db.Instance.AddChat(chatID); err != nil {
				client.Logger.Error("Failed to add joined bot chat to DB", "chat_id", chatID, "error", err)
			} else {
				sendJoinLog(client, chatID, nil)
			}
		}
		calls.Calls.UpdateMembership(chatID, userID, newStatus)
		if admin, ok := newStatus.(*gotdbot.ChatMemberStatusAdministrator); !ok || admin.Rights == nil || !admin.Rights.CanDeleteMessages {
			if db.Instance.GetCmdDelete(chatID) {
				if err := db.Instance.SetCmdDelete(chatID, false); err != nil {
					client.Logger.Warn("Failed to disable cmd_delete after bot permission change", "chat_id", chatID, "error", err)
				}
			}
		}
		return gotdbot.EndGroups
	}

	assistant, _, err := calls.Calls.GetAccount(chatID)
	if err != nil {
		client.Logger.Error("Failed to get assistant for chat", "chat_id", chatID, "error", err)
		return gotdbot.EndGroups
	}

	assistantID := assistant.App.Me().ID
	if userID != assistantID {
		return gotdbot.EndGroups
	}

	chat, err := getSupergroup(client, chatID)
	if err != nil || chat == nil {
		return gotdbot.EndGroups
	}

	if chat.Usernames != nil && chat.Usernames.EditableUsername != "" {
		calls.Calls.UpdateInviteLink(chatID, "https://t.me/"+chat.Usernames.EditableUsername)
	}

	client.Logger.Debug("Member status changed",
		"user_id", userID,
		"old_status", oldStatus,
		"new_status", newStatus,
		"chat_id", chatID,
	)

	return dispatchStatusChange(client, chatID, userID, assistantID, update.ActorUserId, oldStatus, newStatus, chat)
}

func actorMention(actorID int64) string {
	if actorID <= 0 {
		return "an unknown user"
	}
	return fmt.Sprintf("<a href=\"tg://user?id=%d\">user %d</a>", actorID, actorID)
}

func dispatchStatusChange(client *gotdbot.Client, chatID, userID, assistantID, actorID int64, oldStatus, newStatus gotdbot.ChatMemberStatus, chat *gotdbot.Supergroup) error {
	wasLeft := isStatus[*gotdbot.ChatMemberStatusLeft](oldStatus)
	nowLeft := isStatus[*gotdbot.ChatMemberStatusLeft](newStatus)
	wasMember := isStatus[*gotdbot.ChatMemberStatusMember](oldStatus)
	nowMember := isStatus[*gotdbot.ChatMemberStatusMember](newStatus)
	wasAdmin := isStatus[*gotdbot.ChatMemberStatusAdministrator](oldStatus)
	nowAdmin := isStatus[*gotdbot.ChatMemberStatusAdministrator](newStatus)
	nowBanned := isStatus[*gotdbot.ChatMemberStatusBanned](newStatus)
	wasBanned := isStatus[*gotdbot.ChatMemberStatusBanned](oldStatus)
	wasRestricted := isStatus[*gotdbot.ChatMemberStatusRestricted](oldStatus)
	nowRestricted := isStatus[*gotdbot.ChatMemberStatusRestricted](newStatus)

	switch {
	case wasLeft && (nowMember || nowAdmin):
		return onJoin(client, chatID, userID, assistantID, chat)

	case wasLeft && nowRestricted:
		return onRestriction(client, chatID, userID, assistantID, actorID, oldStatus, newStatus)

	case (wasMember || wasAdmin || wasRestricted) && nowLeft:
		return onLeave(client, chatID, userID, assistantID)

	case nowBanned:
		return onBan(client, chatID, userID, assistantID, actorID)

	case wasBanned && nowLeft:
		client.Logger.Infof("user %d unbanned from chat %d", userID, chatID)
		calls.Calls.UpdateMembership(chatID, userID, &gotdbot.ChatMemberStatusLeft{})
		return nil

	case nowRestricted || wasRestricted:
		return onRestriction(client, chatID, userID, assistantID, actorID, oldStatus, newStatus)

	default:
		return onPromotionOrDemotion(client, chatID, userID, wasAdmin, nowAdmin, chat)
	}
}

func onRestriction(client *gotdbot.Client, chatID, userID, assistantID, actorID int64, oldStatus, newStatus gotdbot.ChatMemberStatus) error {
	_, wasRestricted := oldStatus.(*gotdbot.ChatMemberStatusRestricted)
	newRestricted, nowRestricted := newStatus.(*gotdbot.ChatMemberStatusRestricted)

	switch {
	case wasRestricted && !nowRestricted:
		client.Logger.Info("User restriction lifted", "user_id", userID, "chat_id", chatID)
		calls.Calls.UpdateMembership(chatID, userID, newStatus)

	case !wasRestricted && nowRestricted:
		client.Logger.Info("User restricted in chat", "user_id", userID, "chat_id", chatID)
		calls.Calls.UpdateMembership(chatID, userID, newStatus)

		if userID == assistantID {
			msg := fmt.Sprintf(
				"⚠️ My assistant <code>%d</code> has been restricted in this chat by %s.\n\n"+
					"Please unrestrict this assistant to restore playback.",
				assistantID, actorMention(actorID),
			)
			if _, err := client.SendMessage(chatID, msg, &gotdbot.SendMessageOpts{
				ParseMode: "HTML",
			}); err != nil {
				client.Logger.Warnf("send assistant restriction notice in chat %d: %v", chatID, err)
				return err
			}
		}

	default:
		client.Logger.Info("User permissions updated while restricted",
			"user_id", userID,
			"chat_id", chatID,
			"can_send_basic_messages", newRestricted.Permissions.CanSendBasicMessages,
		)
		calls.Calls.UpdateMembership(chatID, userID, newStatus)
	}

	return nil
}

func onJoin(client *gotdbot.Client, chatID, userID, assistantID int64, chat *gotdbot.Supergroup) error {
	client.Logger.Info("User joined chat", "user_id", userID, "chat_id", chatID)
	calls.Calls.UpdateMembership(chatID, userID, &gotdbot.ChatMemberStatusMember{})
	return nil
}

func onLeave(client *gotdbot.Client, chatID, userID, assistantID int64) error {
	client.Logger.Info("User left chat", "user_id", userID, "chat_id", chatID)
	if userID == assistantID {
		cache.ChatCache.ClearChat(chatID)
	}

	calls.Calls.UpdateMembership(chatID, userID, &gotdbot.ChatMemberStatusLeft{})
	return nil
}

func onBan(client *gotdbot.Client, chatID, userID, assistantID, actorID int64) error {
	client.Logger.Debug("User banned from chat", "user_id", userID, "chat_id", chatID)
	calls.Calls.UpdateMembership(chatID, userID, &gotdbot.ChatMemberStatusBanned{})

	if userID == assistantID {
		cache.ChatCache.ClearChat(chatID)
		msg := fmt.Sprintf(
			"🚫 My assistant <code>%d</code> has been banned from this chat by %s.\n\n"+
				"Please unban this assistant to restore playback.",
			assistantID, actorMention(actorID),
		)
		if _, err := client.SendMessage(chatID, msg, &gotdbot.SendMessageOpts{
			ParseMode: "HTML",
		}); err != nil {
			client.Logger.Warnf("send assistant ban notice in chat %d: %v", chatID, err)
			return err
		}
	}

	return nil
}

func onPromotionOrDemotion(
	client *gotdbot.Client,
	chatID, userID int64,
	wasAdmin, nowAdmin bool,
	chat *gotdbot.Supergroup,
) error {
	switch {
	case !wasAdmin && nowAdmin:
		client.Logger.Info("User promoted in chat", "user_id", userID, "chat_id", chatID)
		calls.Calls.UpdateMembership(chatID, userID, &gotdbot.ChatMemberStatusAdministrator{})

	case wasAdmin && !nowAdmin:
		client.Logger.Info("User demoted in chat", "user_id", userID, "chat_id", chatID)
		calls.Calls.UpdateMembership(chatID, userID, &gotdbot.ChatMemberStatusMember{})

	default:
		client.Logger.Info("onPromotionOrDemotion", "user_id", userID, "chat_id", chatID)
	}

	return nil
}

func getSupergroup(client *gotdbot.Client, chatID int64) (*gotdbot.Supergroup, error) {
	s := strings.TrimPrefix(strconv.FormatInt(chatID, 10), "-100")
	id, _ := strconv.ParseInt(s, 10, 64)

	chat, err := client.GetSupergroup(id)
	if err != nil {
		if strings.Contains(err.Error(), "Invalid supergroup identifier") {
			_ = client.LeaveChat(chatID)
			return nil, nil
		}

		client.Logger.Error("Failed to fetch supergroup", "chat_id", chatID, "error", err)
		return nil, err
	}

	if chat.IsDirectMessagesGroup {
		_ = client.LeaveChat(chatID)
		return nil, nil
	}

	return chat, nil
}

func sendJoinLog(client *gotdbot.Client, chatID int64, _ *gotdbot.Supergroup) {
	text := fmt.Sprintf("<b>🤖 Bot Joined a New Chat</b>\n📌 <b>Chat ID:</b> <code>%d</code>", chatID)
	if _, err := client.SendMessage(config.LoggerId, text, &gotdbot.SendMessageOpts{
		ParseMode: "HTML",
	}); err != nil {
		client.Logger.Warn("Failed to send join log", "error", err)
	}
}

func storeUserToDB(userID int64) {
	if err := db.Instance.AddUser(userID); err != nil {
		log.Errorf("store user reference %d: %v", userID, err)
	}
}

func isActiveBotStatus(status gotdbot.ChatMemberStatus) bool {
	switch s := status.(type) {
	case *gotdbot.ChatMemberStatusCreator, *gotdbot.ChatMemberStatusAdministrator, *gotdbot.ChatMemberStatusMember:
		return true
	case *gotdbot.ChatMemberStatusRestricted:
		return s.IsMember
	default:
		return false
	}
}

func isInactiveBotStatus(status gotdbot.ChatMemberStatus) bool {
	switch s := status.(type) {
	case *gotdbot.ChatMemberStatusLeft, *gotdbot.ChatMemberStatusBanned:
		return true
	case *gotdbot.ChatMemberStatusRestricted:
		return !s.IsMember
	default:
		return false
	}
}

func isAdmin(status gotdbot.ChatMemberStatus) bool {
	switch status.(type) {
	case *gotdbot.ChatMemberStatusAdministrator, *gotdbot.ChatMemberStatusCreator:
		return true
	default:
		return false
	}
}

func isStatus[T gotdbot.ChatMemberStatus](status gotdbot.ChatMemberStatus) bool {
	_, ok := status.(T)
	return ok
}
