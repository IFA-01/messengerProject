package service

import (
	"context"
	"errors"

	"github.com/IFA-01/messenger/internal/models"
)

type ChatStore interface {
	GetUserByUsername(ctx context.Context, username string) (models.User, error)
	GetDirectChat(ctx context.Context, userA, userB int64) (models.Chat, error)
	CreateDirectChat(ctx context.Context, name string, userA, userB int64) (models.Chat, error)
	ListUserChats(ctx context.Context, userID int64) ([]models.Chat, error)
}

type ChatService struct {
	store ChatStore
}

func NewChatService(store ChatStore) *ChatService {
	return &ChatService{store: store}
}

// OpenDirectChat returns the one-on-one chat between the user and the peer,
// creating it if needed. created reports whether this call created it.
func (s *ChatService) OpenDirectChat(ctx context.Context, userID int64, peerUsername, name string) (chat models.Chat, created bool, err error) {
	peer, err := s.store.GetUserByUsername(ctx, peerUsername)
	if err != nil {
		return models.Chat{}, false, err
	}
	if peer.ID == userID {
		return models.Chat{}, false, models.ErrChatWithYourself
	}

	chat, err = s.store.GetDirectChat(ctx, userID, peer.ID)
	if err == nil {
		return chat, false, nil
	}
	if !errors.Is(err, models.ErrChatNotFound) {
		return models.Chat{}, false, err
	}

	chat, err = s.store.CreateDirectChat(ctx, name, userID, peer.ID)
	if errors.Is(err, models.ErrChatExists) {
		// A concurrent request created the chat between our check and our insert.
		chat, err = s.store.GetDirectChat(ctx, userID, peer.ID)
		if err != nil {
			return models.Chat{}, false, err
		}
		return chat, false, nil
	}
	if err != nil {
		return models.Chat{}, false, err
	}
	return chat, true, nil
}

func (s *ChatService) ListForUser(ctx context.Context, userID int64) ([]models.Chat, error) {
	return s.store.ListUserChats(ctx, userID)
}
