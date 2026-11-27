package assistant

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/httpx"
)

// Conversation is a list item of GET /assistant/conversations.
type Conversation struct {
	ID         uuid.UUID `json:"id"`
	Title      string    `json:"title"`
	ProviderID string    `json:"providerId"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// ToolActivity is one tool call shown in the UI.
type ToolActivity struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Status  string `json:"status"` // done | error
}

// Message is one stored message.
type Message struct {
	Role      string         `json:"role"`
	Text      string         `json:"text"`
	Tools     []ToolActivity `json:"tools"`
	CreatedAt time.Time      `json:"createdAt"`
}

// ConversationDetail is GET /assistant/conversations/{id}.
type ConversationDetail struct {
	ID         uuid.UUID `json:"id"`
	Title      string    `json:"title"`
	ProviderID string    `json:"providerId"`
	Messages   []Message `json:"messages"`
}

// repo holds the SQL. Every statement filters tenant_id and, for user
// requests, the owning user explicitly (in addition to RLS).
type repo struct{}

func (repo) createConversation(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, title, provider string, now time.Time) (Conversation, error) {
	c := Conversation{Title: title, ProviderID: provider, CreatedAt: now, UpdatedAt: now}
	err := tx.QueryRow(ctx, `INSERT INTO assistant_conversations (tenant_id, user_id, title, provider_id, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$5) RETURNING id`, tenant, user, title, provider, now).Scan(&c.ID)
	return c, err
}

// ownConversation locks and returns a conversation of the user (404 otherwise).
func (repo) ownConversation(ctx context.Context, tx pgx.Tx, tenant, user, id uuid.UUID, lock bool) (Conversation, error) {
	q := `SELECT id, title, provider_id, created_at, updated_at FROM assistant_conversations
		WHERE tenant_id = $1 AND user_id = $2 AND id = $3`
	if lock {
		q += ` FOR UPDATE`
	}
	var c Conversation
	err := tx.QueryRow(ctx, q, tenant, user, id).Scan(&c.ID, &c.Title, &c.ProviderID, &c.CreatedAt, &c.UpdatedAt)
	if err == pgx.ErrNoRows {
		return c, httpx.NotFound("conversation")
	}
	return c, err
}

func (repo) touchConversation(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, provider string, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE assistant_conversations SET updated_at = $3, provider_id = $4 WHERE tenant_id = $1 AND id = $2`,
		tenant, id, now, provider)
	return err
}

func (repo) addMessage(ctx context.Context, tx pgx.Tx, tenant, conv uuid.UUID, role, text string, tools []ToolActivity, now time.Time) error {
	if tools == nil {
		tools = []ToolActivity{}
	}
	b, err := json.Marshal(tools)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO assistant_messages (tenant_id, conversation_id, role, content, tools, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)`, tenant, conv, role, text, b, now)
	return err
}

// messages returns the newest `limit` messages in chronological order.
func (repo) messages(ctx context.Context, tx pgx.Tx, tenant, conv uuid.UUID, limit int) ([]Message, error) {
	rows, err := tx.Query(ctx, `SELECT role, content, tools, created_at FROM (
			SELECT id, role, content, tools, created_at FROM assistant_messages
			WHERE tenant_id = $1 AND conversation_id = $2 ORDER BY id DESC LIMIT $3) m ORDER BY id`, tenant, conv, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		var tools []byte
		if err := rows.Scan(&m.Role, &m.Text, &tools, &m.CreatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tools, &m.Tools); err != nil || m.Tools == nil {
			m.Tools = []ToolActivity{}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (repo) listConversations(ctx context.Context, tx pgx.Tx, tenant, user uuid.UUID, p httpx.Page) ([]Conversation, error) {
	rows, err := tx.Query(ctx, `SELECT id, title, provider_id, created_at, updated_at FROM assistant_conversations
		WHERE tenant_id = $1 AND user_id = $2 ORDER BY updated_at DESC, id LIMIT $3 OFFSET $4`, tenant, user, p.Limit+1, p.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.ID, &c.Title, &c.ProviderID, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (repo) deleteConversation(ctx context.Context, tx pgx.Tx, tenant, user, id uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM assistant_conversations WHERE tenant_id = $1 AND user_id = $2 AND id = $3`, tenant, user, id)
	return tag.RowsAffected() > 0, err
}

// purge deletes conversations idle since before cutoff (system scope; the
// messages cascade).
func (repo) purge(ctx context.Context, tx pgx.Tx, cutoff time.Time) (int64, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM assistant_conversations WHERE updated_at < $1`, cutoff)
	return tag.RowsAffected(), err
}
