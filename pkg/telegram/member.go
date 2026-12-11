package telegram

import (
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/go-telegram/bot/models"
)

func mapChatMemberUpdated(u *models.ChatMemberUpdated) *botapi.ChatMemberUpdated {
	if u == nil {
		return nil
	}
	return &botapi.ChatMemberUpdated{
		Chat:          mapChat(u.Chat),
		From:          mapUser(u.From),
		Date:          int64(u.Date),
		OldChatMember: mapChatMember(u.OldChatMember),
		NewChatMember: mapChatMember(u.NewChatMember),
	}
}

func mapChatMember(m models.ChatMember) botapi.ChatMember {
	cm := botapi.ChatMember{Status: string(m.Type)}
	if user := chatMemberUser(m); user != nil {
		cm.User = *user
	}
	return cm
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
