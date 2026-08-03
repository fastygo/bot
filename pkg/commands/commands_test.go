package commands

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDefaultCatalog(t *testing.T) {
	got := DefaultCatalog()
	help := got.HelpText()
	if !strings.Contains(help, "/start") || !strings.Contains(help, "/help") {
		t.Fatalf("HelpText() = %q, want /start and /help", help)
	}
	if _, ok := got.Get("start"); !ok {
		t.Fatal("DefaultCatalog() does not register start")
	}
}

func TestRegistry(t *testing.T) {
	registry, err := NewRegistry(
		Command{Name: "help", Description: "Get help"},
		Command{Name: "start", Description: "Start the bot"},
	)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}

	command, ok := registry.Get("/start")
	if !ok || command.Description != "Start the bot" {
		t.Fatalf("Lookup(/start) = %#v, %t", command, ok)
	}

	want := []Command{
		{Name: "help", Description: "Get help"},
		{Name: "start", Description: "Start the bot"},
	}
	if got := registry.List(); !reflect.DeepEqual(got, want) {
		t.Fatalf("List() = %#v, want %#v", got, want)
	}
}

func TestRegistryZeroValue(t *testing.T) {
	var registry Registry
	if err := registry.Register(Command{Name: "status", Description: "Show bot status"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if _, ok := registry.Get("status"); !ok {
		t.Fatal("Get(status) did not find registered command")
	}
}

func TestRegistryRejectsInvalidCommands(t *testing.T) {
	tests := []struct {
		name    string
		entries []Command
		wantErr error
	}{
		{
			name:    "empty command",
			entries: []Command{{Description: "Missing name"}},
			wantErr: ErrEmptyCommand,
		},
		{
			name:    "empty description",
			entries: []Command{{Name: "start"}},
			wantErr: ErrEmptyDescription,
		},
		{
			name: "duplicate command",
			entries: []Command{
				{Name: "start", Description: "Start"},
				{Name: "/start", Description: "Start again"},
			},
			wantErr: ErrDuplicateCommand,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewRegistry(tt.entries...)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("NewRegistry() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
