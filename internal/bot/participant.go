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
	"html"

	"github.com/AshokShau/gotdbot"
)

// handleParticipant tracks the bot in private chats and groups, and its assistants in groups.
func handleParticipant(c *gotdbot.Client, update *gotdbot.UpdateChatMember) error {
	if update == nil || update.OldChatMember == nil || update.NewChatMember == nil || update.NewChatMember.MemberId == nil {
		return gotdbot.EndGroups
	}

	chatID := update.ChatId
	memberID := SenderID(update.NewChatMember.MemberId)
	oldStatus := update.OldChatMember.Status
	newStatus := update.NewChatMember.Status
	if memberID == 0 || newStatus == nil {
		return gotdbot.EndGroups
	}

	wasActive := isActiveBotStatus(oldStatus)
	isActive := isActiveBotStatus(newStatus)
	botID := c.Me().Id

	// In private chats, the bot's member update reports block and unblock events.
	// The first private message (usually /start) is saved by the message handler.
	if chatID > 0 {
		if memberID != botID {
			return gotdbot.EndGroups
		}
		switch {
		case !isActive:
			if err := db.Instance.RemoveUser(chatID); err != nil {
				c.Logger.Error("Failed to remove blocked user", "user_id", chatID, "error", err)
			}
			if wasActive {
				sendLog(c, fmt.Sprintf("#USER_BLOCKED\n<b>User:</b> %s", actorMention(chatID)))
			}
		case isActive && !wasActive:
			if err := db.Instance.AddUser(chatID); err != nil {
				c.Logger.Error("Failed to save unblocked user", "user_id", chatID, "error", err)
			}
			sendLog(c, fmt.Sprintf("#USER_RETURNED\n<b>User:</b> %s", actorMention(chatID)))
		}
		return gotdbot.EndGroups
	}
	if chatID == 0 {
		return gotdbot.EndGroups
	}
	// This also replaces an administrator's rights when their status stays admin.
	cache.UpdateAdminCache(chatID, update.NewChatMember)
	if memberID != botID && !calls.Calls.IsAssistant(memberID) {
		return gotdbot.EndGroups
	}

	// A bot may lose access to the chat before GetChat can resolve it.
	if memberID == botID && !isActive {
		cache.ClearAdminCache(chatID)
		calls.Calls.UpdateMembership(chatID, memberID, newStatus)
		if cache.ChatCache.IsActive(chatID) {
			if err := calls.Calls.Stop(chatID, true); err != nil {
				c.Logger.Error("Failed to stop VC after bot removal", "chat_id", chatID, "error", err)
			}
		} else {
			cache.ChatCache.ClearChat(chatID)
		}
		if err := db.Instance.RemoveChat(chatID); err != nil {
			c.Logger.Error("Failed to remove departed bot chat", "chat_id", chatID, "error", err)
		}
		if wasActive {
			sendLog(c, fmt.Sprintf("#CHAT_REMOVED\n<b>Chat ID:</b> <code>%d</code>\n<b>Removed by:</b> %s", chatID, actorMention(update.ActorUserId)))
		}
		return gotdbot.EndGroups
	}

	// Member updates do not identify channels, so check the chat before saving it.
	chat, err := c.GetChat(chatID)
	if err != nil || chat == nil {
		c.Logger.Warn("Failed to check member update chat type", "chat_id", chatID, "error", err)
		return gotdbot.EndGroups
	}

	if kind, ok := chat.Type.(*gotdbot.ChatTypeSupergroup); ok && kind.IsChannel {
		if memberID == botID {
			if err = db.Instance.RemoveChat(chatID); err != nil {
				c.Logger.Warn("Failed to remove channel from chat DB", "chat_id", chatID, "error", err)
			}
		}
		return gotdbot.EndGroups
	}

	if memberID == botID {
		if isActive && !wasActive {
			if err := db.Instance.AddChat(chatID); err != nil {
				c.Logger.Error("Failed to save joined bot chat", "chat_id", chatID, "error", err)
			}
			sendLog(c, fmt.Sprintf("#NEW_CHAT\n<b>Chat:</b> %s (<code>%d</code>)\n<b>Added by:</b> %s", html.EscapeString(chat.Title), chatID, actorMention(update.ActorUserId)))
		}
		calls.Calls.UpdateMembership(chatID, memberID, newStatus)
		if admin, ok := newStatus.(*gotdbot.ChatMemberStatusAdministrator); !ok || admin.Rights == nil || !admin.Rights.CanDeleteMessages {
			if db.Instance.GetCmdDelete(chatID) {
				if err := db.Instance.SetCmdDelete(chatID, false); err != nil {
					c.Logger.Warn("Failed to disable cmd_delete after bot permission change", "chat_id", chatID, "error", err)
				}
			}
		}
		return gotdbot.EndGroups
	}

	if kind, ok := chat.Type.(*gotdbot.ChatTypeSupergroup); ok && isActive && !wasActive {
		group, err := c.GetSupergroup(kind.SupergroupId)
		if err != nil || group == nil {
			c.Logger.Warn("Failed to fetch assistant supergroup", "chat_id", chatID, "error", err)
		} else if group.IsDirectMessagesGroup {
			_ = c.LeaveChat(chatID)
			return gotdbot.EndGroups
		} else if group.Usernames != nil && group.Usernames.EditableUsername != "" {
			calls.Calls.UpdateInviteLink(chatID, "https://t.me/"+group.Usernames.EditableUsername)
		}
	}

	calls.Calls.UpdateMembership(chatID, memberID, newStatus)
	if !isActive {
		cache.ChatCache.ClearChat(chatID)
	}

	switch status := newStatus.(type) {
	case *gotdbot.ChatMemberStatusBanned:
		if _, alreadyBanned := oldStatus.(*gotdbot.ChatMemberStatusBanned); !alreadyBanned {
			text := fmt.Sprintf("🚫 My assistant <code>%d</code> was banned by %s.\n\nPlease unban this assistant to restore playback.", memberID, actorMention(update.ActorUserId))
			if _, err := c.SendMessage(chatID, text, &gotdbot.SendMessageOpts{ParseMode: gotdbot.ParseModeHTML}); err != nil {
				c.Logger.Warn("Failed to send assistant ban notice", "chat_id", chatID, "error", err)
			}
		}
	case *gotdbot.ChatMemberStatusRestricted:
		previous, alreadyRestricted := oldStatus.(*gotdbot.ChatMemberStatusRestricted)
		lostSendPermission := status.Permissions != nil && !status.Permissions.CanSendBasicMessages &&
			(!alreadyRestricted || previous == nil || previous.Permissions == nil || previous.Permissions.CanSendBasicMessages)
		if lostSendPermission {
			text := fmt.Sprintf("⚠️ My assistant <code>%d</code> was restricted by %s.\n\nPlease unrestrict this assistant to restore playback.", memberID, actorMention(update.ActorUserId))
			if _, err = c.SendMessage(chatID, text, &gotdbot.SendMessageOpts{ParseMode: gotdbot.ParseModeHTML}); err != nil {
				c.Logger.Warn("Failed to send assistant restriction notice", "chat_id", chatID, "error", err)
			}
		}
	}
	return gotdbot.EndGroups
}

func sendLog(c *gotdbot.Client, text string) {
	if config.LoggerId == 0 {
		return
	}
	if _, err := c.SendMessage(config.LoggerId, text, &gotdbot.SendMessageOpts{ParseMode: gotdbot.ParseModeHTML}); err != nil {
		c.Logger.Warn("Failed to send membership log", "error", err)
	}
}

func actorMention(userID int64) string {
	if userID <= 0 {
		return "unknown user"
	}
	return fmt.Sprintf("<a href=\"tg://user?id=%d\">user %d</a>", userID, userID)
}

func isActiveBotStatus(status gotdbot.ChatMemberStatus) bool {
	switch member := status.(type) {
	case *gotdbot.ChatMemberStatusCreator:
		return member.IsMember
	case *gotdbot.ChatMemberStatusAdministrator, *gotdbot.ChatMemberStatusMember:
		return true
	case *gotdbot.ChatMemberStatusRestricted:
		return member.IsMember
	default:
		return false
	}
}
