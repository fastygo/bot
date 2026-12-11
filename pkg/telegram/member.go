package telegram

import (
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/go-telegram/bot/models"
)

func mapChatMemberUpdated(u *models.ChatMemberUpdated) *botapi.ChatMemberUpdated {
	if u == nil {
		return nil
	}
	out := &botapi.ChatMemberUpdated{
		Chat:      mapChat(u.Chat),
		From:      mapUser(u.From),
		Date:      time.Unix(int64(u.Date), 0),
		OldStatus: string(u.OldChatMember.Type),
		NewStatus: string(u.NewChatMember.Type),
	}
	if user := chatMemberUser(u.NewChatMember); user != nil {
		out.User = user
	}
	return out
}

func chatMemberUser(m models.ChatMember) *botapi.User {
	switch m.Type {
	case models.ChatMemberTypeOwner:
		if m.Owner != nil {
			return mapUserPtr(m.Owner.User)
		}
	case models.ChatMemberTypeAdministrator:
		if m.Administrator != nil {
			u := mapUser(m.Administrator.User)
			return &u
		}
	case models.ChatMemberTypeMember:
		if m.Member != nil {
			return mapUserPtr(m.Member.User)
		}
	case models.ChatMemberTypeRestricted:
		if m.Restricted != nil {
			return mapUserPtr(m.Restricted.User)
		}
	case models.ChatMemberTypeLeft:
		if m.Left != nil {
			return mapUserPtr(m.Left.User)
		}
	case models.ChatMemberTypeBanned:
		if m.Banned != nil {
			return mapUserPtr(m.Banned.User)
		}
	}
	return nil
}

func inactiveStatus(status string) bool {
	switch status {
	case string(models.ChatMemberTypeLeft), string(models.ChatMemberTypeBanned):
		return true
	default:
		return false
	}
}
