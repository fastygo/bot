package messenger

import (
	"context"
	"regexp"
	"strings"

	"github.com/fastygo/bot/pkg/botapi"
)

// BotInfo is a bot as its owner sees it (never with the token).
type BotInfo struct {
	ID          int64               `json:"id"`
	Username    string              `json:"username"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	About       string              `json:"about"`
	Commands    []botapi.BotCommand `json:"commands"`
	WebhookURL  string              `json:"webhook_url,omitempty"`
	Pending     int                 `json:"pending_updates"`
}

// NewBot is a freshly created (or re-tokened) bot with its token, shown once.
type NewBot struct {
	Bot   BotInfo `json:"bot"`
	Token string  `json:"token"`
}

func (s *Service) botInfo(ctx context.Context, b Bot) BotInfo {
	u := s.users().get(ctx, b.UserID)
	n, _ := s.Store.CountUpdates(ctx, b.UserID)
	cmds := b.Commands
	if cmds == nil {
		cmds = []botapi.BotCommand{}
	}
	return BotInfo{ID: b.UserID, Username: u.Username, Name: u.FirstName, Description: b.Description, About: b.About, Commands: cmds, WebhookURL: b.WebhookURL, Pending: n}
}

// CreateBot creates a bot owned by ownerID and returns its token (only its hash is stored).
func (s *Service) CreateBot(ctx context.Context, ownerID int64, name, username string) (NewBot, error) {
	owner, err := s.user(ctx, ownerID)
	if err != nil || owner.IsBot {
		return NewBot{}, errorf(ErrForbidden, "only people can own bots")
	}
	name, username = strings.TrimSpace(name), strings.TrimPrefix(strings.TrimSpace(username), "@")
	if name == "" || len([]rune(name)) > 64 {
		return NewBot{}, errorf(ErrInvalid, "the bot name must be 1-64 characters")
	}
	if !ValidBotUsername(username) {
		return NewBot{}, errorf(ErrInvalid, "the username must end in 'bot' (e.g. tetris_bot or TetrisBot), be 5-32 characters long and use latin letters, digits and underscores")
	}
	if _, taken, err := s.Store.UserByUsername(ctx, username); err != nil || taken {
		if err != nil {
			return NewBot{}, err
		}
		return NewBot{}, errorf(ErrConflict, "sorry, this username is already taken")
	}
	var out NewBot
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		u, err := s.Store.InsertUser(ctx, User{Username: username, FirstName: name, IsBot: true, CreatedAt: s.now()})
		if err != nil {
			return err
		}
		tok, err := NewToken(u.ID, s.Rand)
		if err != nil {
			return err
		}
		b := Bot{UserID: u.ID, OwnerID: ownerID, TokenHash: HashToken(tok), CreatedAt: s.now()}
		if err := s.Store.InsertBot(ctx, b); err != nil {
			return err
		}
		out = NewBot{Bot: s.botInfo(ctx, b), Token: tok}
		return nil
	})
	return out, err
}

// MyBots lists the bots of an owner.
func (s *Service) MyBots(ctx context.Context, ownerID int64) ([]BotInfo, error) {
	bs, err := s.Store.BotsOf(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	out := make([]BotInfo, 0, len(bs))
	for _, b := range bs {
		out = append(out, s.botInfo(ctx, b))
	}
	return out, nil
}

// OwnedBot finds a bot of the owner by username.
func (s *Service) OwnedBot(ctx context.Context, ownerID int64, username string) (Bot, error) {
	u, ok, err := s.Store.UserByUsername(ctx, strings.TrimPrefix(strings.TrimSpace(username), "@"))
	if err != nil {
		return Bot{}, err
	}
	if ok && u.IsBot {
		if b, found, err := s.Store.Bot(ctx, u.ID); err != nil || (found && b.OwnerID == ownerID && !b.System) {
			return b, err
		}
	}
	return Bot{}, errorf(ErrNotFound, "you have no bot with this username")
}

// BotInfoOf returns one owned bot.
func (s *Service) BotInfoOf(ctx context.Context, ownerID int64, username string) (BotInfo, error) {
	b, err := s.OwnedBot(ctx, ownerID, username)
	if err != nil {
		return BotInfo{}, err
	}
	return s.botInfo(ctx, b), nil
}

// RegenerateToken revokes the bot's token and issues a new one (the old one stops working at once).
func (s *Service) RegenerateToken(ctx context.Context, ownerID int64, username string) (NewBot, error) {
	b, err := s.OwnedBot(ctx, ownerID, username)
	if err != nil {
		return NewBot{}, err
	}
	tok, err := NewToken(b.UserID, s.Rand)
	if err != nil {
		return NewBot{}, err
	}
	b.TokenHash = HashToken(tok)
	if err := s.Store.UpdateBot(ctx, b); err != nil {
		return NewBot{}, err
	}
	return NewBot{Bot: s.botInfo(ctx, b), Token: tok}, nil
}

// BotEdit is a partial profile change; nil fields stay.
type BotEdit struct {
	Name        *string              `json:"name,omitempty"`
	Description *string              `json:"description,omitempty"`
	About       *string              `json:"about,omitempty"`
	Commands    *[]botapi.BotCommand `json:"commands,omitempty"`
}

// EditBot changes the bot's name, description, about text or commands.
func (s *Service) EditBot(ctx context.Context, ownerID int64, username string, e BotEdit) (BotInfo, error) {
	b, err := s.OwnedBot(ctx, ownerID, username)
	if err != nil {
		return BotInfo{}, err
	}
	if e.Name != nil {
		n := strings.TrimSpace(*e.Name)
		if n == "" || len([]rune(n)) > 64 {
			return BotInfo{}, errorf(ErrInvalid, "the bot name must be 1-64 characters")
		}
		if err := s.Store.RenameUser(ctx, b.UserID, n); err != nil {
			return BotInfo{}, err
		}
	}
	if e.Description != nil {
		if len([]rune(*e.Description)) > 512 {
			return BotInfo{}, errorf(ErrInvalid, "description must be at most 512 characters")
		}
		b.Description = strings.TrimSpace(*e.Description)
	}
	if e.About != nil {
		if len([]rune(*e.About)) > 120 {
			return BotInfo{}, errorf(ErrInvalid, "about text must be at most 120 characters")
		}
		b.About = strings.TrimSpace(*e.About)
	}
	if e.Commands != nil {
		cmds, err := CheckCommands(*e.Commands)
		if err != nil {
			return BotInfo{}, err
		}
		b.Commands = cmds
	}
	if err := s.Store.UpdateBot(ctx, b); err != nil {
		return BotInfo{}, err
	}
	return s.botInfo(ctx, b), nil
}

var commandRe = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// CheckCommands validates a command list (Telegram rules: 1-32 chars a-z0-9_, description 1-256, at most 100).
func CheckCommands(cmds []botapi.BotCommand) ([]botapi.BotCommand, error) {
	if len(cmds) > 100 {
		return nil, errorf(ErrInvalid, "too many commands")
	}
	out := make([]botapi.BotCommand, 0, len(cmds))
	for _, c := range cmds {
		c.Command = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c.Command), "/"))
		c.Description = strings.TrimSpace(c.Description)
		if !commandRe.MatchString(c.Command) {
			return nil, errorf(ErrInvalid, "command must be 1-32 characters: a-z, 0-9 and _")
		}
		if c.Description == "" || len([]rune(c.Description)) > 256 {
			return nil, errorf(ErrInvalid, "command description must be 1-256 characters")
		}
		out = append(out, c)
	}
	return out, nil
}

// ParseCommandList parses BotFather's "command - description" lines.
func ParseCommandList(text string) ([]botapi.BotCommand, error) {
	var cmds []botapi.BotCommand
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var name, desc string
		ok := false
		for _, sep := range []string{" - ", " — ", " – "} { // clients autocorrect the hyphen into dashes
			if name, desc, ok = strings.Cut(line, sep); ok {
				break
			}
		}
		if !ok {
			return nil, errorf(ErrInvalid, "use the format: command - description (one per line)")
		}
		cmds = append(cmds, botapi.BotCommand{Command: strings.TrimPrefix(strings.TrimSpace(name), "/"), Description: strings.TrimSpace(desc)})
	}
	return CheckCommands(cmds)
}

// SetCommands replaces a bot's command list (setMyCommands).
func (s *Service) SetCommands(ctx context.Context, botID int64, cmds []botapi.BotCommand) error {
	b, ok, err := s.Store.Bot(ctx, botID)
	if err != nil || !ok {
		if err != nil {
			return err
		}
		return errorf(ErrNotFound, "bot not found")
	}
	if cmds, err = CheckCommands(cmds); err != nil {
		return err
	}
	b.Commands = cmds
	return s.Store.UpdateBot(ctx, b)
}

// DeleteBot deletes a bot, its token, queued updates and memberships. Its old messages stay as "Deleted account".
func (s *Service) DeleteBot(ctx context.Context, ownerID int64, username string) error {
	b, err := s.OwnedBot(ctx, ownerID, username)
	if err != nil {
		return err
	}
	return s.Store.DeleteUser(ctx, b.UserID)
}
