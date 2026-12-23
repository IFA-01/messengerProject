package store

import (
	"context"
	"fmt"

	"github.com/IFA-01/messenger/internal/models"
	"github.com/IFA-01/messenger/internal/repository/queries"
)

func toChat(row queries.Chat) models.Chat {
	return models.Chat{
		ID:        row.ID,
		Name:      row.Name,
		IsGroup:   row.IsGroup,
		CreatedAt: row.CreatedAt.Time,
		UpdatedAt: row.UpdatedAt.Time,
	}
}

// orderedPair puts the smaller user ID first. direct_chats stores every pair
// in this order, which lets one UNIQUE constraint cover both directions.
func orderedPair(userA, userB int64) (low, high int64) {
	return min(userA, userB), max(userA, userB)
}

// GetDirectChat returns the one-on-one chat between two users, in either
// order, or models.ErrChatNotFound.
func (s *Store) GetDirectChat(ctx context.Context, userA, userB int64) (models.Chat, error) {
	low, high := orderedPair(userA, userB)
	row, err := s.q.GetDirectChat(ctx, queries.GetDirectChatParams{UserLow: low, UserHigh: high})
	if err != nil {
		return models.Chat{}, notFoundOr(models.ErrChatNotFound, "get direct chat", err)
	}
	return toChat(row), nil
}

// CreateDirectChat inserts the chat, both members and the pair record in one
// transaction, so a failure leaves nothing behind. It returns
// models.ErrChatExists when the pair already has a chat, including one
// created by a concurrent request.
func (s *Store) CreateDirectChat(ctx context.Context, name string, userA, userB int64) (models.Chat, error) {
	low, high := orderedPair(userA, userB)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return models.Chat{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.q.WithTx(tx)

	row, err := qtx.CreateChat(ctx, queries.CreateChatParams{Name: name, IsGroup: false})
	if err != nil {
		return models.Chat{}, fmt.Errorf("create chat: %w", err)
	}
	for _, userID := range []int64{low, high} {
		_, err := qtx.AddChatMember(ctx, queries.AddChatMemberParams{ChatID: row.ID, UserID: userID})
		if err != nil {
			return models.Chat{}, fmt.Errorf("add chat member: %w", err)
		}
	}
	err = qtx.CreateDirectChat(ctx, queries.CreateDirectChatParams{ChatID: row.ID, UserLow: low, UserHigh: high})
	if isUniqueViolation(err) {
		return models.Chat{}, models.ErrChatExists
	}
	if err != nil {
		return models.Chat{}, fmt.Errorf("register direct chat: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return models.Chat{}, fmt.Errorf("commit transaction: %w", err)
	}
	return toChat(row), nil
}

func (s *Store) GetChatByID(ctx context.Context, id int64) (models.Chat, error) {
	row, err := s.q.GetChatByID(ctx, id)
	if err != nil {
		return models.Chat{}, notFoundOr(models.ErrChatNotFound, "get chat by id", err)
	}
	return toChat(row), nil
}

// ListUserChats returns an empty, non-nil slice when the user has no chats.
func (s *Store) ListUserChats(ctx context.Context, userID int64) ([]models.Chat, error) {
	rows, err := s.q.ListUsersChats(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list user chats: %w", err)
	}
	chats := make([]models.Chat, 0, len(rows))
	for _, row := range rows {
		chats = append(chats, toChat(row))
	}
	return chats, nil
}

func (s *Store) IsChatMember(ctx context.Context, chatID, userID int64) (bool, error) {
	isMember, err := s.q.IsChatMember(ctx, queries.IsChatMemberParams{ChatID: chatID, UserID: userID})
	if err != nil {
		return false, fmt.Errorf("check chat membership: %w", err)
	}
	return isMember, nil
}
