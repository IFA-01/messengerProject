package service

import (
	"context"

	"github.com/IFA-01/messenger/internal/models"
)

type MessageStore interface {
	GetChatByID(ctx context.Context, id int64) (models.Chat, error)
	IsChatMember(ctx context.Context, chatID, userID int64) (bool, error)
	CreateMessage(ctx context.Context, chatID, senderID int64, content string) (models.Message, error)
	ListChatMessages(ctx context.Context, chatID int64) ([]models.Message, error)
}

type MessageService struct {
	store MessageStore
}

func NewMessageService(store MessageStore) *MessageService {
	return &MessageService{store: store}
}

// Send stores a message from the user. Only members of the chat may post to it.
func (s *MessageService) Send(ctx context.Context, userID, chatID int64, content string) (models.Message, error) {
	if content == "" {
		return models.Message{}, models.ErrEmptyMessage
	}
	if _, err := s.store.GetChatByID(ctx, chatID); err != nil {
		return models.Message{}, err
	}
	if err := s.requireMember(ctx, chatID, userID); err != nil {
		return models.Message{}, err
	}
	return s.store.CreateMessage(ctx, chatID, userID, content)
}

// List returns the chat's messages. Only members of the chat may read them.
func (s *MessageService) List(ctx context.Context, userID, chatID int64) ([]models.Message, error) {
	if err := s.requireMember(ctx, chatID, userID); err != nil {
		return nil, err
	}
	return s.store.ListChatMessages(ctx, chatID)
}

func (s *MessageService) requireMember(ctx context.Context, chatID, userID int64) error {
	isMember, err := s.store.IsChatMember(ctx, chatID, userID)
	if err != nil {
		return err
	}
	if !isMember {
		return models.ErrNotChatMember
	}
	return nil
}
