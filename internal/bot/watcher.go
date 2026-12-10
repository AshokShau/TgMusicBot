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
			"This chat (%d) is not a supergroup yet.\n<b>⚠️ Please convert this chat to a supergroup and add me as admin.</b>\n\nIf you don't know how to convert, use this guide:\n🔗 https://te.legra.ph/How-to-Convert-a-Group-to-a-Supergroup-01-02\n\nIf you have any questions, join our support group:",
			chatID,
		)

		if _, err := c.SendMessage(chatID, text, &td.SendMessageOpts{
			ReplyMarkup:           utils.AddMeMarkup(c.Me().Usernames.EditableUsername),
			DisableWebPagePreview: true,
			ParseMode:             "HTML",
		}); err != nil {
			c.Logger.Warnf("send group upgrade notice in chat %d: %v", chatID, err)
		}

		time.Sleep(1 * time.Second)
		if err := c.LeaveChat(chatID); err != nil {
			c.Logger.Warnf("leave basic group %d: %v", chatID, err)
		}
		return nil
	}

	if chatID > 0 {
		go storeUserToDB(chatID)
	}

	if m.Content == nil {
		return nil
	}
	var message string
	switch m.Content.(type) {
	case *td.MessageVideoChatStarted:
		cache.ChatCache.ClearChat(chatID)
		message = "🎙️ Video chat started!\nUse /play <song name> to play music."
	case *td.MessageVideoChatEnded:
		cache.ChatCache.ClearChat(chatID)
		message = "🎧 Video chat ended!\nAll queues cleared."
	default:
		return nil
	}

	_, _ = c.SendMessage(chatID, message, nil)
	return td.EndGroups
}
