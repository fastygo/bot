package messenger

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
)

// SystemBot is a bot that runs inside the server (BotFather). It receives its updates synchronously and answers
// through the same Bot API as any other bot.
type SystemBot interface {
	HandleUpdate(ctx context.Context, api *BotSession, u botapi.Update)
}

// Service holds every messenger use case. One use case = one method; adapters only call them.
type Service struct {
	Store   Store
	Hub     *Hub
	Now     func() time.Time
	Rand    io.Reader
	HTTP    *http.Client
	Log     *slog.Logger
	systems map[int64]SystemBot

	// CallbackTimeout is how long a button press waits for answerCallbackQuery; InlineTimeout for answerInlineQuery.
	CallbackTimeout time.Duration
	InlineTimeout   time.Duration

	pushing sync.Map // bot id -> struct{}: a webhook pusher runs
}

// New returns a Service with the real clock, crypto/rand and an in-memory hub.
func New(store Store) *Service {
	return &Service{
		Store: store, Hub: NewHub(), Now: time.Now, Rand: rand.Reader,
		HTTP: &http.Client{Timeout: 15 * time.Second}, Log: slog.Default(),
		systems:         map[int64]SystemBot{},
		CallbackTimeout: 10 * time.Second, InlineTimeout: 25 * time.Second,
	}
}

// RegisterSystem installs an in-process bot.
func (s *Service) RegisterSystem(botID int64, b SystemBot) { s.systems[botID] = b }

func (s *Service) now() time.Time { return s.Now().UTC() }

func (s *Service) randomID() string {
	b := make([]byte, 12)
	_, _ = io.ReadFull(s.Rand, b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ---- views ----------------------------------------------------------------------------------------------------

// UserView is a user as clients see it.
type UserView struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name,omitempty"`
	IsBot     bool   `json:"is_bot"`
}

// BotView is a bot in a chat: its commands for the "/" menu.
type BotView struct {
	UserView
	Commands []botapi.BotCommand `json:"commands"`
}

// MemberView is a chat member.
type MemberView struct {
	User UserView `json:"user"`
	Role string   `json:"role"`
}

// ChatView is a chat as a person sees it.
type ChatView struct {
	ID            int64           `json:"id"`
	Type          string          `json:"type"`
	Title         string          `json:"title"`
	Peer          *UserView       `json:"peer,omitempty"`
	Role          string          `json:"role"`
	MembersCount  int             `json:"members_count"`
	LastMessage   *botapi.Message `json:"last_message,omitempty"`
	ReplyKeyboard json.RawMessage `json:"reply_keyboard,omitempty"`
	Bots          []BotView       `json:"bots"`
	Members       []MemberView    `json:"members,omitempty"`
}

func viewUser(u User) UserView {
	return UserView{ID: u.ID, Username: u.Username, FirstName: u.FirstName, LastName: u.LastName, IsBot: u.IsBot}
}

func apiUser(u User) *botapi.User {
	return &botapi.User{ID: u.ID, IsBot: u.IsBot, FirstName: u.FirstName, LastName: u.LastName, Username: u.Username}
}

// users is a per-call cache of user lookups.
type users struct {
	s *Service
	m map[int64]User
}

func (s *Service) users() *users { return &users{s: s, m: map[int64]User{}} }

func (c *users) get(ctx context.Context, id int64) User {
	if u, ok := c.m[id]; ok {
		return u
	}
	u, ok, _ := c.s.Store.User(ctx, id)
	if !ok {
		u = User{ID: id, Username: "deleted", FirstName: "Deleted account"}
	}
	c.m[id] = u
	return u
}

// chatFor is the Chat object a viewer sees. For a bot in a private chat the chat id is the person's user id (as in
// Telegram); everywhere else it is the chat id.
func (s *Service) chatFor(ctx context.Context, c Chat, viewer User, us *users) botapi.Chat {
	out := botapi.Chat{ID: c.ID, Type: c.Type, Title: c.Title}
	if c.Type == ChatPrivate {
		out.Title = ""
		peer := s.peerOf(ctx, c, viewer.ID, us)
		if viewer.IsBot {
			out.ID = peer.ID
		}
		out.FirstName, out.LastName, out.Username = peer.FirstName, peer.LastName, peer.Username
	}
	return out
}

func (s *Service) peerOf(ctx context.Context, c Chat, me int64, us *users) User {
	ms, _ := s.Store.Members(ctx, c.ID)
	for _, m := range ms {
		if m.UserID != me {
			return us.get(ctx, m.UserID)
		}
	}
	return us.get(ctx, me)
}

// render turns a stored message into the Bot API Message the viewer sees.
func (s *Service) render(ctx context.Context, c Chat, m Message, viewer User, us *users, withReply bool) *botapi.Message {
	from := us.get(ctx, m.FromID)
	out := &botapi.Message{
		MessageID: m.ID, From: apiUser(from), Date: m.CreatedAt.Unix(), Chat: s.chatFor(ctx, c, viewer, us),
		Text: m.Text, Entities: m.Entities, ReplyMarkup: m.InlineMarkup,
	}
	if !m.EditedAt.IsZero() {
		out.EditDate = m.EditedAt.Unix()
	}
	if m.ViaBotID != 0 {
		out.ViaBot = apiUser(us.get(ctx, m.ViaBotID))
	}
	switch m.Service {
	case ServiceGroupCreated:
		out.GroupChatCreated = true
	case ServiceMemberAdded:
		out.NewChatMembers = []botapi.User{*apiUser(us.get(ctx, m.ServiceUser))}
	case ServiceMemberLeft:
		out.LeftChatMember = apiUser(us.get(ctx, m.ServiceUser))
	case ServiceTitleChanged:
		out.NewChatTitle = c.Title
	}
	if withReply && m.ReplyToID != 0 {
		if r, ok, _ := s.Store.Message(ctx, c.ID, m.ReplyToID); ok {
			out.ReplyToMessage = s.render(ctx, c, r, viewer, us, false)
		}
	}
	return out
}

func (s *Service) chatView(ctx context.Context, c Chat, me User, us *users, full bool) (ChatView, error) {
	ms, err := s.Store.Members(ctx, c.ID)
	if err != nil {
		return ChatView{}, err
	}
	v := ChatView{ID: c.ID, Type: c.Type, Title: c.Title, MembersCount: len(ms), Bots: []BotView{}}
	for _, m := range ms {
		u := us.get(ctx, m.UserID)
		if m.UserID == me.ID {
			v.Role = m.Role
		}
		if c.Type == ChatPrivate && m.UserID != me.ID {
			pv := viewUser(u)
			v.Peer = &pv
			v.Title = strings.TrimSpace(u.FirstName + " " + u.LastName)
		}
		if u.IsBot && m.UserID != me.ID {
			bv := BotView{UserView: viewUser(u), Commands: []botapi.BotCommand{}}
			if b, ok, _ := s.Store.Bot(ctx, u.ID); ok && b.Commands != nil {
				bv.Commands = b.Commands
			}
			v.Bots = append(v.Bots, bv)
		}
		if full {
			v.Members = append(v.Members, MemberView{User: viewUser(u), Role: m.Role})
		}
	}
	if c.LastMessageID != 0 {
		if m, ok, _ := s.Store.Message(ctx, c.ID, c.LastMessageID); ok {
			v.LastMessage = s.render(ctx, c, m, me, us, false)
		}
	}
	if c.ReplyKeyboard != "" {
		v.ReplyKeyboard = json.RawMessage(c.ReplyKeyboard)
	}
	return v, nil
}

// ---- people ---------------------------------------------------------------------------------------------------

func (s *Service) user(ctx context.Context, id int64) (User, error) {
	u, ok, err := s.Store.User(ctx, id)
	if err != nil {
		return User{}, err
	}
	if !ok {
		return User{}, errorf(ErrUnauthorized, "user not found")
	}
	return u, nil
}

// Me returns the acting user.
func (s *Service) Me(ctx context.Context, uid int64) (UserView, error) {
	u, err := s.user(ctx, uid)
	return viewUser(u), err
}

// Directory lists every person and bot (for "new chat" and "add member").
func (s *Service) Directory(ctx context.Context, uid int64) ([]UserView, error) {
	if _, err := s.user(ctx, uid); err != nil {
		return nil, err
	}
	all, err := s.Store.Users(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]UserView, 0, len(all))
	for _, u := range all {
		out = append(out, viewUser(u))
	}
	return out, nil
}

// CreatePerson adds a person account (owner only).
func (s *Service) CreatePerson(ctx context.Context, uid int64, username, firstName string) (UserView, error) {
	if uid != OwnerID {
		return UserView{}, errorf(ErrForbidden, "only the owner can add people")
	}
	username, firstName = strings.TrimPrefix(strings.TrimSpace(username), "@"), strings.TrimSpace(firstName)
	if !ValidUsername(username) || strings.HasSuffix(strings.ToLower(username), "bot") {
		return UserView{}, errorf(ErrInvalid, "username must be 5-32 latin letters, digits or _, start with a letter and not end with bot")
	}
	if firstName == "" {
		firstName = username
	}
	if _, taken, err := s.Store.UserByUsername(ctx, username); err != nil || taken {
		if err != nil {
			return UserView{}, err
		}
		return UserView{}, errorf(ErrConflict, "this username is already taken")
	}
	u, err := s.Store.InsertUser(ctx, User{Username: username, FirstName: firstName, CreatedAt: s.now()})
	return viewUser(u), err
}

// Chats lists the user's chats, the most recent first.
func (s *Service) Chats(ctx context.Context, uid int64) ([]ChatView, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return nil, err
	}
	cs, err := s.Store.ChatsOf(ctx, uid)
	if err != nil {
		return nil, err
	}
	us := s.users()
	out := make([]ChatView, 0, len(cs))
	for _, c := range cs {
		v, err := s.chatView(ctx, c, me, us, false)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// memberChat loads a chat the user belongs to.
func (s *Service) memberChat(ctx context.Context, uid, chatID int64) (Chat, Member, error) {
	c, ok, err := s.Store.Chat(ctx, chatID)
	if err != nil {
		return Chat{}, Member{}, err
	}
	if !ok {
		return Chat{}, Member{}, errorf(ErrNotFound, "chat not found")
	}
	m, ok, err := s.Store.Member(ctx, chatID, uid)
	if err != nil {
		return Chat{}, Member{}, err
	}
	if !ok {
		return Chat{}, Member{}, errorf(ErrForbidden, "you are not a member of this chat")
	}
	return c, m, nil
}

// GetChat returns one chat with its members.
func (s *Service) GetChat(ctx context.Context, uid, chatID int64) (ChatView, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return ChatView{}, err
	}
	c, _, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return ChatView{}, err
	}
	return s.chatView(ctx, c, me, s.users(), true)
}

// OpenPrivate opens (or creates) the private chat with a person or a bot.
func (s *Service) OpenPrivate(ctx context.Context, uid int64, username string) (ChatView, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return ChatView{}, err
	}
	peer, ok, err := s.Store.UserByUsername(ctx, strings.TrimPrefix(strings.TrimSpace(username), "@"))
	if err != nil {
		return ChatView{}, err
	}
	if !ok {
		return ChatView{}, errorf(ErrNotFound, "no user with this username")
	}
	if peer.ID == uid {
		return ChatView{}, errorf(ErrInvalid, "you can't open a chat with yourself")
	}
	c, found, err := s.Store.PrivateChat(ctx, uid, peer.ID)
	if err != nil {
		return ChatView{}, err
	}
	if !found {
		now := s.now()
		c, err = s.Store.InsertChat(ctx, Chat{Type: ChatPrivate, CreatedBy: uid, CreatedAt: now}, []Member{
			{UserID: uid, Role: RoleMember, JoinedAt: now}, {UserID: peer.ID, Role: RoleMember, JoinedAt: now},
		})
		if err != nil {
			return ChatView{}, err
		}
	}
	return s.chatView(ctx, c, me, s.users(), true)
}

// CreateGroup creates a group with the given members (usernames); the creator is its creator-admin.
func (s *Service) CreateGroup(ctx context.Context, uid int64, title string, usernames []string) (ChatView, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return ChatView{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 128 {
		return ChatView{}, errorf(ErrInvalid, "group title must be 1-128 characters")
	}
	now := s.now()
	members := []Member{{UserID: uid, Role: RoleCreator, JoinedAt: now}}
	seen := map[int64]bool{uid: true}
	var added []User
	for _, name := range usernames {
		u, ok, err := s.Store.UserByUsername(ctx, strings.TrimPrefix(strings.TrimSpace(name), "@"))
		if err != nil {
			return ChatView{}, err
		}
		if !ok {
			return ChatView{}, errorf(ErrNotFound, "no user @"+strings.TrimPrefix(name, "@"))
		}
		if seen[u.ID] {
			continue
		}
		seen[u.ID] = true
		members = append(members, Member{UserID: u.ID, Role: RoleMember, JoinedAt: now})
		added = append(added, u)
	}
	c, err := s.Store.InsertChat(ctx, Chat{Type: ChatGroup, Title: title, CreatedBy: uid, CreatedAt: now}, members)
	if err != nil {
		return ChatView{}, err
	}
	if _, err := s.post(ctx, c, Message{FromID: uid, Service: ServiceGroupCreated}); err != nil {
		return ChatView{}, err
	}
	for _, u := range added {
		if u.IsBot {
			s.myChatMember(ctx, c, me, u, botapi.ChatMemberStatusLeft, botapi.ChatMemberStatusMember)
		}
	}
	return s.chatView(ctx, c, me, s.users(), true)
}

func isAdmin(m Member) bool { return m.Role == RoleCreator || m.Role == RoleAdmin }

// AddMember adds a person or bot to a group (admins only).
func (s *Service) AddMember(ctx context.Context, uid, chatID int64, username string) (ChatView, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return ChatView{}, err
	}
	c, m, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return ChatView{}, err
	}
	if c.Type != ChatGroup {
		return ChatView{}, errorf(ErrInvalid, "members can be added only to groups")
	}
	if !isAdmin(m) {
		return ChatView{}, errorf(ErrForbidden, "only group admins can add members")
	}
	u, ok, err := s.Store.UserByUsername(ctx, strings.TrimPrefix(strings.TrimSpace(username), "@"))
	if err != nil {
		return ChatView{}, err
	}
	if !ok {
		return ChatView{}, errorf(ErrNotFound, "no user with this username")
	}
	if _, already, _ := s.Store.Member(ctx, chatID, u.ID); !already {
		if err := s.Store.UpsertMember(ctx, Member{ChatID: chatID, UserID: u.ID, Role: RoleMember, JoinedAt: s.now()}); err != nil {
			return ChatView{}, err
		}
		if _, err := s.post(ctx, c, Message{FromID: uid, Service: ServiceMemberAdded, ServiceUser: u.ID}); err != nil {
			return ChatView{}, err
		}
		if u.IsBot {
			s.myChatMember(ctx, c, me, u, botapi.ChatMemberStatusLeft, botapi.ChatMemberStatusMember)
		}
	}
	return s.chatView(ctx, c, me, s.users(), true)
}

// RemoveMember removes a member from a group: admins remove others, anyone may leave.
func (s *Service) RemoveMember(ctx context.Context, uid, chatID, userID int64) error {
	me, err := s.user(ctx, uid)
	if err != nil {
		return err
	}
	c, m, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return err
	}
	if c.Type != ChatGroup {
		return errorf(ErrInvalid, "you can leave only groups")
	}
	if userID != uid && !isAdmin(m) {
		return errorf(ErrForbidden, "only group admins can remove members")
	}
	target, ok, err := s.Store.Member(ctx, chatID, userID)
	if err != nil || !ok {
		if err != nil {
			return err
		}
		return errorf(ErrNotFound, "not a member")
	}
	if target.Role == RoleCreator && userID != uid {
		return errorf(ErrForbidden, "the group creator can't be removed")
	}
	if _, err := s.post(ctx, c, Message{FromID: uid, Service: ServiceMemberLeft, ServiceUser: userID}); err != nil {
		return err
	}
	if err := s.Store.DeleteMember(ctx, chatID, userID); err != nil {
		return err
	}
	if u := s.users().get(ctx, userID); u.IsBot {
		s.myChatMember(ctx, c, me, u, botapi.ChatMemberStatusMember, botapi.ChatMemberStatusLeft)
	}
	s.Hub.Publish([]int64{userID}, Event{Type: "chat_removed", Data: map[string]int64{"chat_id": chatID}})
	return nil
}

// SetRole makes a member an administrator or a plain member (creator only).
func (s *Service) SetRole(ctx context.Context, uid, chatID, userID int64, role string) error {
	c, m, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return err
	}
	if c.Type != ChatGroup || m.Role != RoleCreator {
		return errorf(ErrForbidden, "only the group creator can change admins")
	}
	if role != RoleAdmin && role != RoleMember {
		return errorf(ErrInvalid, "role must be administrator or member")
	}
	target, ok, err := s.Store.Member(ctx, chatID, userID)
	if err != nil || !ok || target.Role == RoleCreator {
		if err != nil {
			return err
		}
		return errorf(ErrInvalid, "not a member, or the creator")
	}
	target.Role = role
	if err := s.Store.UpsertMember(ctx, target); err != nil {
		return err
	}
	s.publishChat(ctx, c)
	return nil
}

// History returns messages of a chat, oldest first; before=0 is the newest page.
func (s *Service) History(ctx context.Context, uid, chatID, before int64, limit int) ([]*botapi.Message, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return nil, err
	}
	c, _, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	ms, err := s.Store.Messages(ctx, chatID, before, limit)
	if err != nil {
		return nil, err
	}
	us := s.users()
	out := make([]*botapi.Message, 0, len(ms))
	for _, m := range ms {
		out = append(out, s.render(ctx, c, m, me, us, true))
	}
	return out, nil
}

func checkText(text string) (string, error) {
	text = strings.TrimRight(text, " \n\t")
	if strings.TrimSpace(text) == "" {
		return "", errorf(ErrInvalid, "message text is empty")
	}
	if len([]rune(text)) > MaxTextLength {
		return "", errorf(ErrInvalid, "message is too long")
	}
	return text, nil
}

// Send posts a message from a person.
func (s *Service) Send(ctx context.Context, uid, chatID int64, text string, replyTo int64) (*botapi.Message, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return nil, err
	}
	c, _, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return nil, err
	}
	if text, err = checkText(text); err != nil {
		return nil, err
	}
	if replyTo != 0 {
		if _, ok, _ := s.Store.Message(ctx, chatID, replyTo); !ok {
			replyTo = 0
		}
	}
	m, err := s.post(ctx, c, Message{FromID: uid, Text: text, Entities: ParseEntities(text), ReplyToID: replyTo})
	if err != nil {
		return nil, err
	}
	return s.render(ctx, c, m, me, s.users(), true), nil
}

// Edit changes the text of the user's own message.
func (s *Service) Edit(ctx context.Context, uid, chatID, msgID int64, text string) (*botapi.Message, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return nil, err
	}
	c, _, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return nil, err
	}
	m, ok, err := s.Store.Message(ctx, chatID, msgID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errorf(ErrNotFound, "message not found")
	}
	if m.FromID != uid || m.Service != "" {
		return nil, errorf(ErrForbidden, "you can edit only your own messages")
	}
	if text, err = checkText(text); err != nil {
		return nil, err
	}
	m.Text, m.Entities, m.EditedAt = text, ParseEntities(text), s.now()
	if err := s.Store.UpdateMessage(ctx, m); err != nil {
		return nil, err
	}
	s.afterEdit(ctx, c, m, true)
	return s.render(ctx, c, m, me, s.users(), true), nil
}

// Delete deletes a message: your own, or any message in a group you administer.
func (s *Service) Delete(ctx context.Context, uid, chatID, msgID int64) error {
	c, mem, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return err
	}
	m, ok, err := s.Store.Message(ctx, chatID, msgID)
	if err != nil {
		return err
	}
	if !ok {
		return errorf(ErrNotFound, "message not found")
	}
	if m.FromID != uid && !(c.Type == ChatGroup && isAdmin(mem)) {
		return errorf(ErrForbidden, "you can delete only your own messages")
	}
	return s.remove(ctx, c, m)
}

func (s *Service) remove(ctx context.Context, c Chat, m Message) error {
	if _, err := s.Store.DeleteMessage(ctx, c.ID, m.ID); err != nil {
		return err
	}
	s.Hub.Publish(s.memberIDs(ctx, c.ID), Event{Type: "message_deleted", Data: map[string]int64{"chat_id": c.ID, "message_id": m.ID}})
	return nil
}

// CallbackAnswer is what the bot answered to a button press.
type CallbackAnswer struct {
	Answered  bool   `json:"answered"`
	Text      string `json:"text,omitempty"`
	ShowAlert bool   `json:"show_alert,omitempty"`
	URL       string `json:"url,omitempty"`
}

// PressButton presses an inline callback button: the bot that sent (or relayed) the message gets a callback_query,
// and the call waits briefly for answerCallbackQuery.
func (s *Service) PressButton(ctx context.Context, uid, chatID, msgID int64, data string) (CallbackAnswer, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return CallbackAnswer{}, err
	}
	c, _, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return CallbackAnswer{}, err
	}
	m, ok, err := s.Store.Message(ctx, chatID, msgID)
	if err != nil {
		return CallbackAnswer{}, err
	}
	if !ok {
		return CallbackAnswer{}, errorf(ErrNotFound, "message not found")
	}
	if !hasCallback(m.InlineMarkup, data) {
		return CallbackAnswer{}, errorf(ErrInvalid, "this message has no such button")
	}
	botID := m.FromID
	if m.ViaBotID != 0 {
		botID = m.ViaBotID
	}
	us := s.users()
	bot := us.get(ctx, botID)
	if !bot.IsBot {
		return CallbackAnswer{}, errorf(ErrInvalid, "buttons belong to bots")
	}
	id := s.randomID()
	wait := s.Hub.Expect(id)
	q := &botapi.CallbackQuery{ID: id, From: *apiUser(me), Message: s.render(ctx, c, m, bot, us, false), ChatInstance: chatInstance(c.ID), Data: data}
	s.deliver(ctx, bot.ID, botapi.Update{CallbackQuery: q})
	raw, ok := s.Hub.Await(ctx, id, wait, s.CallbackTimeout)
	if !ok {
		return CallbackAnswer{}, nil
	}
	var a botapi.AnswerCallbackQuery
	_ = json.Unmarshal(raw, &a)
	return CallbackAnswer{Answered: true, Text: a.Text, ShowAlert: a.ShowAlert, URL: a.URL}, nil
}

func chatInstance(chatID int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("c", 1) + jsonInt(chatID)))
}

func jsonInt(n int64) string { b, _ := json.Marshal(n); return string(b) }

func hasCallback(mk *botapi.InlineKeyboardMarkup, data string) bool {
	if mk == nil {
		return false
	}
	for _, row := range mk.InlineKeyboard {
		for _, b := range row {
			if b.CallbackData != "" && b.CallbackData == data {
				return true
			}
		}
	}
	return false
}

// InlineResults is the answer to an inline query ("@bot query").
type InlineResults struct {
	QueryID  string          `json:"query_id"`
	Bot      UserView        `json:"bot"`
	Answered bool            `json:"answered"`
	Results  json.RawMessage `json:"results"`
}

// InlineQuery asks a bot for inline results in a chat and waits for answerInlineQuery.
func (s *Service) InlineQuery(ctx context.Context, uid, chatID int64, botUsername, query string) (InlineResults, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return InlineResults{}, err
	}
	c, _, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return InlineResults{}, err
	}
	bot, ok, err := s.Store.UserByUsername(ctx, strings.TrimPrefix(strings.TrimSpace(botUsername), "@"))
	if err != nil {
		return InlineResults{}, err
	}
	if !ok || !bot.IsBot || bot.ID == BotFatherID {
		return InlineResults{}, errorf(ErrNotFound, "no inline bot with this username")
	}
	if len([]rune(query)) > 256 {
		return InlineResults{}, errorf(ErrInvalid, "inline query is too long")
	}
	id := s.randomID()
	wait := s.Hub.Expect(id)
	chatType := "sender"
	if c.Type == ChatGroup {
		chatType = "group"
	} else if peer := s.peerOf(ctx, c, uid, s.users()); peer.ID != bot.ID {
		chatType = "private"
	}
	s.deliver(ctx, bot.ID, botapi.Update{InlineQuery: &botapi.InlineQuery{ID: id, From: *apiUser(me), Query: query, ChatType: chatType}})
	out := InlineResults{QueryID: id, Bot: viewUser(bot), Results: json.RawMessage("[]")}
	raw, ok := s.Hub.Await(ctx, id, wait, s.InlineTimeout)
	if !ok {
		return out, nil
	}
	var a struct {
		Results json.RawMessage `json:"results"`
	}
	_ = json.Unmarshal(raw, &a)
	if len(a.Results) > 0 {
		out.Results = a.Results
	}
	out.Answered = true
	s.Hub.KeepInline(id, inlineEntry{BotID: bot.ID, UserID: uid, Results: out.Results, Expires: s.Now().Add(10 * time.Minute)})
	return out, nil
}

// ChooseInline sends the chosen inline result into the chat as the user's message "via @bot".
func (s *Service) ChooseInline(ctx context.Context, uid, chatID int64, queryID, resultID string) (*botapi.Message, error) {
	me, err := s.user(ctx, uid)
	if err != nil {
		return nil, err
	}
	c, _, err := s.memberChat(ctx, uid, chatID)
	if err != nil {
		return nil, err
	}
	e, ok := s.Hub.inlineResults(queryID)
	if !ok || e.UserID != uid {
		return nil, errorf(ErrNotFound, "inline query expired, type it again")
	}
	var results []struct {
		ID                  string                         `json:"id"`
		InputMessageContent botapi.InputTextMessageContent `json:"input_message_content"`
		ReplyMarkup         *botapi.InlineKeyboardMarkup   `json:"reply_markup"`
	}
	_ = json.Unmarshal(e.Results, &results)
	for _, r := range results {
		if r.ID != resultID {
			continue
		}
		text, err := checkText(r.InputMessageContent.MessageText)
		if err != nil {
			return nil, err
		}
		m, err := s.post(ctx, c, Message{FromID: uid, Text: text, Entities: ParseEntities(text), ViaBotID: e.BotID, InlineMarkup: r.ReplyMarkup})
		if err != nil {
			return nil, err
		}
		return s.render(ctx, c, m, me, s.users(), true), nil
	}
	return nil, errorf(ErrNotFound, "no such inline result")
}

// ---- posting and fan-out --------------------------------------------------------------------------------------

func (s *Service) memberIDs(ctx context.Context, chatID int64) []int64 {
	ms, _ := s.Store.Members(ctx, chatID)
	ids := make([]int64, 0, len(ms))
	for _, m := range ms {
		ids = append(ids, m.UserID)
	}
	return ids
}

// post stores a message, sends it to every member's clients and routes it to the bots that should see it.
func (s *Service) post(ctx context.Context, c Chat, m Message) (Message, error) {
	m.ChatID, m.CreatedAt = c.ID, s.now()
	m, err := s.Store.InsertMessage(ctx, m)
	if err != nil {
		return Message{}, err
	}
	c.LastMessageID = m.ID
	us := s.users()
	ms, _ := s.Store.Members(ctx, c.ID)
	var people []int64
	for _, mem := range ms {
		u := us.get(ctx, mem.UserID)
		if !u.IsBot {
			people = append(people, u.ID)
		}
	}
	for _, id := range people {
		viewer := us.get(ctx, id)
		s.Hub.Publish([]int64{id}, Event{Type: "message", Data: revealed(s.render(ctx, c, m, viewer, us, true), m)})
	}
	from := us.get(ctx, m.FromID)
	var replyFrom int64
	if m.ReplyToID != 0 {
		if r, ok, _ := s.Store.Message(ctx, c.ID, m.ReplyToID); ok {
			replyFrom = r.FromID
		}
	}
	for _, mem := range ms {
		bot := us.get(ctx, mem.UserID)
		if !bot.IsBot || bot.ID == m.FromID || from.IsBot {
			continue // bots never see other bots' messages (as in Telegram)
		}
		if c.Type == ChatGroup && !BotSeesGroupMessage(bot.Username, bot.ID, m, replyFrom) {
			continue
		}
		s.deliver(ctx, bot.ID, botapi.Update{Message: s.render(ctx, c, m, bot, us, true)})
	}
	return m, nil
}

// BotSeesGroupMessage is the group privacy mode of Telegram bots: a bot sees commands, messages that mention it,
// replies to its messages and service messages about members.
func BotSeesGroupMessage(username string, botID int64, m Message, replyToFrom int64) bool {
	if m.Service == ServiceMemberAdded || m.Service == ServiceMemberLeft {
		return true
	}
	if replyToFrom == botID {
		return true
	}
	if name, target, ok := Command(m.Text, m.Entities); ok && name != "" {
		return target == "" || target == strings.ToLower(username)
	}
	for _, mention := range Mentions(m.Text, m.Entities) {
		if mention == strings.ToLower(username) {
			return true
		}
	}
	return false
}

func (s *Service) afterEdit(ctx context.Context, c Chat, m Message, routeToBots bool) {
	us := s.users()
	ms, _ := s.Store.Members(ctx, c.ID)
	from := us.get(ctx, m.FromID)
	for _, mem := range ms {
		u := us.get(ctx, mem.UserID)
		if !u.IsBot {
			s.Hub.Publish([]int64{u.ID}, Event{Type: "message_edited", Data: revealed(s.render(ctx, c, m, u, us, true), m)})
			continue
		}
		if routeToBots && !from.IsBot && u.ID != m.FromID && (c.Type == ChatPrivate || BotSeesGroupMessage(u.Username, u.ID, m, 0)) {
			s.deliver(ctx, u.ID, botapi.Update{EditedMessage: s.render(ctx, c, m, u, us, true)})
		}
	}
}

func (s *Service) publishChat(ctx context.Context, c Chat) {
	us := s.users()
	for _, id := range s.memberIDs(ctx, c.ID) {
		u := us.get(ctx, id)
		if u.IsBot {
			continue
		}
		if v, err := s.chatView(ctx, c, u, us, true); err == nil {
			s.Hub.Publish([]int64{id}, Event{Type: "chat_updated", Data: v})
		}
	}
}

func (s *Service) myChatMember(ctx context.Context, c Chat, by User, bot User, oldStatus, newStatus string) {
	us := s.users()
	upd := &botapi.ChatMemberUpdated{
		Chat: s.chatFor(ctx, c, bot, us), From: *apiUser(by), Date: s.now().Unix(),
		OldChatMember: botapi.ChatMember{Status: oldStatus, User: *apiUser(bot)},
		NewChatMember: botapi.ChatMember{Status: newStatus, User: *apiUser(bot)},
	}
	s.deliver(ctx, bot.ID, botapi.Update{MyChatMember: upd})
}

// revealed puts a sealed message's full text into the live copy people get (see BotSession.sealSecrets).
func revealed(out *botapi.Message, m Message) *botapi.Message {
	if m.Reveal != "" && out != nil {
		out.Text, out.Entities = m.Reveal, ParseEntities(m.Reveal)
	}
	return out
}
