package service

import (
	"context"
	"errors"
	"testing"

	"github.com/IFA-01/messenger/internal/models"
)

// chatFixture is a store with a chat between alice and bob, and carol outside it.
type chatFixture struct {
	store             *fakeStore
	alice, bob, carol models.User
	chat              models.Chat
}

func newChatFixture(t *testing.T) chatFixture {
	t.Helper()
	store := newFakeStore()
	fixture := chatFixture{
		store: store,
		alice: store.addUser("alice"),
		bob:   store.addUser("bob"),
		carol: store.addUser("carol"),
	}
	chat, err := store.CreateDirectChat(context.Background(), "alice-bob", fixture.alice.ID, fixture.bob.ID)
	if err != nil {
		t.Fatalf("create chat: %v", err)
	}
	fixture.chat = chat
	return fixture
}

func TestSendStoresAMessageFromAMember(t *testing.T) {
	fixture := newChatFixture(t)

	message, err := NewMessageService(fixture.store).Send(context.Background(), fixture.bob.ID, fixture.chat.ID, "hello")

	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if message.ChatID != fixture.chat.ID || message.SenderID != fixture.bob.ID || message.Content != "hello" {
		t.Errorf("got message %+v", message)
	}
	if len(fixture.store.messages) != 1 {
		t.Errorf("stored %d messages, want 1", len(fixture.store.messages))
	}
}

func TestSendRejectsInvalidMessages(t *testing.T) {
	fixture := newChatFixture(t)
	tests := []struct {
		name    string
		userID  int64
		chatID  int64
		content string
		want    error
	}{
		{"empty content", fixture.alice.ID, fixture.chat.ID, "", models.ErrEmptyMessage},
		{"unknown chat", fixture.alice.ID, fixture.chat.ID + 100, "hello", models.ErrChatNotFound},
		{"not a member", fixture.carol.ID, fixture.chat.ID, "hello", models.ErrNotChatMember},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewMessageService(fixture.store).Send(context.Background(), tt.userID, tt.chatID, tt.content)

			if !errors.Is(err, tt.want) {
				t.Errorf("got error %v, want %v", err, tt.want)
			}
			if len(fixture.store.messages) != 0 {
				t.Errorf("stored %d messages, want 0", len(fixture.store.messages))
			}
		})
	}
}

func TestListReturnsMessagesOnlyToMembers(t *testing.T) {
	fixture := newChatFixture(t)
	service := NewMessageService(fixture.store)
	for _, content := range []string{"first", "second"} {
		if _, err := service.Send(context.Background(), fixture.alice.ID, fixture.chat.ID, content); err != nil {
			t.Fatalf("send: %v", err)
		}
	}

	messages, err := service.List(context.Background(), fixture.bob.ID, fixture.chat.ID)
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if len(messages) != 2 || messages[0].Content != "first" || messages[1].Content != "second" {
		t.Errorf("got messages %+v, want first then second", messages)
	}

	messages, err = service.List(context.Background(), fixture.carol.ID, fixture.chat.ID)
	if !errors.Is(err, models.ErrNotChatMember) {
		t.Errorf("got error %v for an outsider, want ErrNotChatMember", err)
	}
	if len(messages) != 0 {
		t.Errorf("an outsider received %d messages", len(messages))
	}
}

func TestMessageServiceReturnsStoreFailures(t *testing.T) {
	fixture := newChatFixture(t)
	fixture.store.failure = errStoreDown
	service := NewMessageService(fixture.store)

	if _, err := service.Send(context.Background(), fixture.alice.ID, fixture.chat.ID, "hello"); !errors.Is(err, errStoreDown) {
		t.Errorf("Send got error %v, want the store failure", err)
	}
	if _, err := service.List(context.Background(), fixture.alice.ID, fixture.chat.ID); !errors.Is(err, errStoreDown) {
		t.Errorf("List got error %v, want the store failure", err)
	}
}
