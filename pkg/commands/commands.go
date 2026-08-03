// Package commands defines portable bot command metadata.
package commands

import (
	"errors"
	"sort"
	"strings"
)

var (
	ErrEmptyCommand     = errors.New("commands: command is empty")
	ErrEmptyDescription = errors.New("commands: description is empty")
	ErrDuplicateCommand = errors.New("commands: command already registered")
)

// Command describes a user-visible slash command without binding it to a transport.
// Command names do not include the leading slash.
type Command struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// Registry stores command metadata by its canonical command name.
type Registry struct {
	commands map[string]Command
}

// NewRegistry creates a registry and registers commands in order.
func NewRegistry(commands ...Command) (*Registry, error) {
	r := &Registry{commands: make(map[string]Command, len(commands))}
	for _, command := range commands {
		if err := r.Register(command); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Register adds a command when its name and description are valid and unique.
func (r *Registry) Register(command Command) error {
	name := canonicalName(command.Name)
	if name == "" {
		return ErrEmptyCommand
	}
	if strings.TrimSpace(command.Description) == "" {
		return ErrEmptyDescription
	}
	if r.commands == nil {
		r.commands = make(map[string]Command)
	}
	if _, exists := r.commands[name]; exists {
		return ErrDuplicateCommand
	}

	command.Name = name
	command.Description = strings.TrimSpace(command.Description)
	command.Capabilities = append([]string(nil), command.Capabilities...)
	r.commands[name] = command
	return nil
}

// Get returns the command named by name. A leading slash is accepted for input.
func (r *Registry) Get(name string) (Command, bool) {
	command, ok := r.commands[canonicalName(name)]
	return command, ok
}

// List returns a stable, sorted snapshot of registered commands.
func (r *Registry) List() []Command {
	out := make([]Command, 0, len(r.commands))
	for _, command := range r.commands {
		out = append(out, command)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

// HelpText formats the catalog as a user-facing command list.
func (r *Registry) HelpText() string {
	var lines []string
	for _, command := range r.List() {
		lines = append(lines, "/"+command.Name+" — "+command.Description)
	}
	return strings.Join(lines, "\n")
}

// DefaultCatalog creates the core command registry supplied by every bot instance.
func DefaultCatalog() *Registry {
	registry, err := NewRegistry(
		Command{Name: "start", Description: "Start the bot / show welcome", Capabilities: []string{"text", "keyboards", "syncgate"}},
		Command{Name: "help", Description: "List available commands and capabilities", Capabilities: []string{"text", "callbacks", "keyboards", "cursor", "syncgate"}},
		Command{Name: "miniapp", Description: "Open the Mini App surface (same window, no agent tools)", Capabilities: []string{"miniapp"}},
	)
	if err != nil {
		panic(err)
	}
	return registry
}

// DefaultRegistry creates a registry populated with the default catalog.
func DefaultRegistry() *Registry {
	return DefaultCatalog()
}

// Lookup is retained as a compatibility alias for Get.
func (r *Registry) Lookup(name string) (Command, bool) { return r.Get(name) }

// Commands is retained as a compatibility alias for List.
func (r *Registry) Commands() []Command { return r.List() }

func canonicalName(name string) string {
	return strings.TrimPrefix(strings.TrimSpace(name), "/")
}
