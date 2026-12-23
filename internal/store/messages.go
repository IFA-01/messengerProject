package store

import (
	"context"
	"fmt"

	"github.com/IFA-01/messenger/internal/models"
	"github.com/IFA-01/messenger/internal/repository/queries"
)

func toMessage(row queries.Message) models.Message {
	return models.Message{
		ID:        row.ID,
		ChatID:    row.ChatID,
		SenderID:  row.SenderID,
		Content:   row.Content,
		CreatedAt: row.CreatedAt.Time,
	}
}

func (s *Store) CreateMessage(ctx context.Context, chatID, senderID int64, content string) (models.Message, error) {
	row, err := s.q.CreateMessage(ctx, queries.CreateMessageParams{
		ChatID:   chatID,
		SenderID: senderID,
		Content:  content,
	})
	if err != nil {
		return models.Message{}, fmt.Errorf("create message: %w", err)
	}
	return toMessage(row), nil
}

// ListChatMessages returns an empty, non-nil slice when the chat has no messages.
func (s *Store) ListChatMessages(ctx context.Context, chatID int64) ([]models.Message, error) {
	rows, err := s.q.ListChatMessages(ctx, chatID)
	if err != nil {
		return nil, fmt.Errorf("list chat messages: %w", err)
	}
	messages := make([]models.Message, 0, len(rows))
	for _, row := range rows {
		messages = append(messages, toMessage(row))
	}
	return messages, nil
}
