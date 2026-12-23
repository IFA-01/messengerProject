package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/IFA-01/messenger/internal/middleware"
	"github.com/IFA-01/messenger/internal/repository/queries"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func HandleCreateChat(pool *pgxpool.Pool, q *queries.Queries) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {

		userID, ok := middleware.UserIDFromContext(r.Context())
		if !ok {
			respondWithError(w, http.StatusUnauthorized, "Unauthorized")
			return
		}

		type parameters struct {
			Username string `json:"username"`
			Name     string `json:"name"`
		}

		params := parameters{}

		if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			respondWithError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		member, err := q.GetUserByUsername(r.Context(), params.Username)
		if errors.Is(err, pgx.ErrNoRows) {
			respondWithError(w, http.StatusNotFound, "user not found")
			return
		}
		if err != nil {
			respondWithInternalError(w, err)
			return
		}

		if member.ID == userID {
			respondWithError(w, http.StatusBadRequest, "cannot create chat with yourself")
			return
		}

		pair := queries.GetDirectChatParams{
			UserLow:  min(userID, member.ID),
			UserHigh: max(userID, member.ID),
		}

		chat, err := q.GetDirectChat(r.Context(), pair)
		if err == nil {
			respondWithJSON(w, http.StatusOK, chat)
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			respondWithInternalError(w, err)
			return
		}

		chat, err = createDirectChat(r.Context(), pool, q, params.Name, pair)
		if isUniqueViolation(err) {
			// A concurrent request created the chat for this pair first; return that one.
			chat, err = q.GetDirectChat(r.Context(), pair)
			if err != nil {
				respondWithInternalError(w, err)
				return
			}
			respondWithJSON(w, http.StatusOK, chat)
			return
		}
		if err != nil {
			respondWithInternalError(w, err)
			return
		}

		respondWithJSON(w, http.StatusCreated, chat)
	}
}

// createDirectChat inserts the chat, both members and the pair record in one
// transaction, so a failure leaves nothing behind. The UNIQUE constraint on
// direct_chats makes a second chat for the same pair fail with a unique violation.
func createDirectChat(ctx context.Context, pool *pgxpool.Pool, q *queries.Queries, name string, pair queries.GetDirectChatParams) (queries.Chat, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return queries.Chat{}, err
	}
	defer tx.Rollback(ctx)

	qtx := q.WithTx(tx)

	chat, err := qtx.CreateChat(ctx, queries.CreateChatParams{Name: name, IsGroup: false})
	if err != nil {
		return queries.Chat{}, err
	}
	for _, userID := range []int64{pair.UserLow, pair.UserHigh} {
		_, err := qtx.AddChatMember(ctx, queries.AddChatMemberParams{ChatID: chat.ID, UserID: userID})
		if err != nil {
			return queries.Chat{}, err
		}
	}
	err = qtx.CreateDirectChat(ctx, queries.CreateDirectChatParams{
		ChatID:   chat.ID,
		UserLow:  pair.UserLow,
		UserHigh: pair.UserHigh,
	})
	if err != nil {
		return queries.Chat{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return queries.Chat{}, err
	}
	return chat, nil
}

func HandleListChats(q *queries.Queries) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := middleware.UserIDFromContext(r.Context())
		if !ok {
			respondWithError(w, http.StatusUnauthorized, "Unauthorized")
			return
		}

		chats, err := q.ListUsersChats(r.Context(), userID)
		if err != nil {
			respondWithInternalError(w, err)
			return
		}

		if chats == nil {
			chats = []queries.Chat{}
		}
		respondWithJSON(w, http.StatusOK, map[string]interface{}{"chats": chats})
	}
}
