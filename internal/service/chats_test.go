package service

import (
	"context"
	"errors"
	"testing"

	"github.com/IFA-01/messenger/internal/models"
)

func TestOpenDirectChatCreatesAChatOnce(t *testing.T) {
	store := newFakeStore()
	alice, bob := store.addUser("alice"), store.addUser("bob")
	service := NewChatService(store)

	chat, created, err := service.OpenDirectChat(context.Background(), alice.ID, "bob", "alice-bob")
	if err != nil {
		t.Fatalf("OpenDirectChat returned error: %v", err)
	}
	if !created {
		t.Error("created is false for a new chat")
	}
	if chat.Name != "alice-bob" {
		t.Errorf("got chat name %q, want alice-bob", chat.Name)
	}
	if members := store.members[chat.ID]; len(members) != 2 {
		t.Errorf("chat has members %v, want alice and bob", members)
	}

	tests := []struct {
		name         string
		userID       int64
		peerUsername string
	}{
		{"same user asks again", alice.ID, "bob"},
		{"the peer asks", bob.ID, "alice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			again, created, err := service.OpenDirectChat(context.Background(), tt.userID, tt.peerUsername, "another name")

			if err != nil {
				t.Fatalf("OpenDirectChat returned error: %v", err)
			}
			if created {
				t.Error("created is true for an existing chat")
			}
			if again.ID != chat.ID || again.Name != "alice-bob" {
				t.Errorf("got chat %+v, want the existing chat %d", again, chat.ID)
			}
		})
	}
	if store.createDirectChatCalls != 1 {
		t.Errorf("CreateDirectChat was called %d times, want 1", store.createDirectChatCalls)
	}
}

func TestOpenDirectChatReturnsTheWinnersChatAfterLosingARace(t *testing.T) {
	store := newFakeStore()
	alice := store.addUser("alice")
	store.addUser("bob")
	store.loseCreateRace = true

	chat, created, err := NewChatService(store).OpenDirectChat(context.Background(), alice.ID, "bob", "alice-bob")

	if err != nil {
		t.Fatalf("OpenDirectChat returned error: %v", err)
	}
	if created {
		t.Error("created is true, although the other request created the chat")
	}
	if chat.Name != "created by the other request" {
		t.Errorf("got chat %+v, want the chat created by the other request", chat)
	}
	if len(store.chats) != 1 {
		t.Errorf("store has %d chats, want 1", len(store.chats))
	}
}

func TestOpenDirectChatRejectsInvalidPeers(t *testing.T) {
	tests := []struct {
		name         string
		peerUsername string
		want         error
	}{
		{"unknown user", "nobody", models.ErrUserNotFound},
		{"yourself", "alice", models.ErrChatWithYourself},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			alice := store.addUser("alice")

			_, created, err := NewChatService(store).OpenDirectChat(context.Background(), alice.ID, tt.peerUsername, "name")

			if !errors.Is(err, tt.want) {
				t.Errorf("got error %v, want %v", err, tt.want)
			}
			if created || len(store.chats) != 0 {
				t.Errorf("created=%v with %d chats stored, want nothing created", created, len(store.chats))
			}
		})
	}
}

func TestOpenDirectChatReturnsStoreFailures(t *testing.T) {
	store := newFakeStore()
	store.failure = errStoreDown

	_, _, err := NewChatService(store).OpenDirectChat(context.Background(), 1, "bob", "name")

	if !errors.Is(err, errStoreDown) {
		t.Errorf("got error %v, want the store failure", err)
	}
}

func TestListForUserReturnsOnlyTheUsersChats(t *testing.T) {
	store := newFakeStore()
	alice, bob, carol := store.addUser("alice"), store.addUser("bob"), store.addUser("carol")
	service := NewChatService(store)
	for _, pair := range [][2]int64{{alice.ID, bob.ID}, {bob.ID, carol.ID}} {
		if _, err := store.CreateDirectChat(context.Background(), "chat", pair[0], pair[1]); err != nil {
			t.Fatalf("create chat: %v", err)
		}
	}

	tests := []struct {
		name   string
		userID int64
		want   int
	}{
		{"alice", alice.ID, 1},
		{"bob", bob.ID, 2},
		{"user without chats", carol.ID + 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chats, err := service.ListForUser(context.Background(), tt.userID)

			if err != nil {
				t.Fatalf("ListForUser returned error: %v", err)
			}
			if len(chats) != tt.want {
				t.Errorf("got %d chats, want %d", len(chats), tt.want)
			}
		})
	}
}
