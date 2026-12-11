package botapi

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ChatID is a Bot API chat_id: a numeric identifier or an @username.
type ChatID struct {
	id       int64
	username string
}

// NewChatID returns a numeric chat_id.
func NewChatID(id int64) ChatID {
	return ChatID{id: id}
}

// UsernameChatID returns a @username chat_id (with or without the leading @).
func UsernameChatID(username string) ChatID {
	username = strings.TrimSpace(username)
	if username != "" && !strings.HasPrefix(username, "@") {
		username = "@" + username
	}
	return ChatID{username: username}
}

// Int64 returns the numeric id, or 0 when this value is a username.
func (c ChatID) Int64() int64 { return c.id }

// Username returns the @username, or empty when this value is numeric.
func (c ChatID) Username() string { return c.username }

// IsZero reports whether no id or username is set.
func (c ChatID) IsZero() bool { return c.id == 0 && c.username == "" }

// IsUsername reports whether this chat_id is an @username.
func (c ChatID) IsUsername() bool { return c.username != "" }

// String returns the numeric id or the @username.
func (c ChatID) String() string {
	if c.username != "" {
		return c.username
	}
	return strconv.FormatInt(c.id, 10)
}

// MarshalJSON encodes a number or a string, as the Bot API accepts both.
func (c ChatID) MarshalJSON() ([]byte, error) {
	if c.username != "" {
		return json.Marshal(c.username)
	}
	return json.Marshal(c.id)
}

// UnmarshalJSON accepts a JSON number or string.
func (c *ChatID) UnmarshalJSON(data []byte) error {
	if c == nil {
		return fmt.Errorf("botapi: ChatID UnmarshalJSON on nil pointer")
	}
	*c = ChatID{}
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil
		}
		if strings.HasPrefix(s, "@") {
			c.username = s
			return nil
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			c.username = s
			return nil
		}
		c.id = n
		return nil
	}
	return json.Unmarshal(data, &c.id)
}
