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
	"ashokshau/tgmusic/internal/db"
	"ashokshau/tgmusic/internal/utils"

	"fmt"
	"time"

	td "github.com/AshokShau/gotdbot"
)

func handleVoiceChatMessage(c *td.Client, update *td.UpdateNewMessage) error {
	m := update.Message
	chatID := m.ChatId

	if m.IsGroup() {
		text := fmt.Sprintf(
			"This chat (%d) is not a supergroup yet.\n"+
				"<b>⚠️ Please convert this chat to a supergroup and add me as admin.</b>\n\n"+
				"If you don't know how to convert, use this guide:\n"+
				"🔗 https://te.legra.ph/How-to-Convert-a-Group-to-a-Supergroup-01-02\n\n"+
				"If you have any questions, join our support group:",
			chatID,
		)

		if _, err := c.SendMessage(chatID, text, &td.SendMessageOpts{
			ReplyMarkup:           utils.AddMeMarkup(c.Me().Usernames.EditableUsername),
			DisableWebPagePreview: true,
			ParseMode:             "HTML",
		}); err != nil {
			c.Logger.Warnf("send group upgrade notice in chat %d: %v", chatID, err)
		}

		time.Sleep(time.Second)

		if err := c.LeaveChat(chatID); err != nil {
			c.Logger.Warnf("leave basic group %d: %v", chatID, err)
		}

		_ = db.Instance.RemoveChat(chatID)
		return nil
	}

	switch {
	case m.IsPrivate():
		added, err := db.Instance.AddUserIfNew(chatID)
		if err != nil {
			c.Logger.Warn("Failed to save private user", "user_id", chatID, "error", err)
		} else if added {
			sendLog(c, fmt.Sprintf("#NEW_USER\n<b>Started bot:</b> %s", actorMention(chatID)))
		}

	case m.IsChannel():
		// Don't save channels in the database.
		if err := db.Instance.RemoveChat(chatID); err != nil {
			c.Logger.Warn("Failed to remove channel from chat DB", "chat_id", chatID, "error", err)
		}

	case m.IsSupergroup():
		if err := db.Instance.AddChat(chatID); err != nil {
			c.Logger.Warn("Failed to save supergroup", "chat_id", chatID, "error", err)
		}
	}

	switch m.Content.(type) {
	case *td.MessageVideoChatStarted, *td.MessageVideoChatEnded:
		cache.ChatCache.ClearChat(chatID)
		return td.EndGroups
	default:
		return nil
	}
}
