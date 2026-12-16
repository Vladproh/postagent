package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"postagent/domain"
)

type Drafts struct{ db *DB }

const draftCols = `id, channel_id, thread_id, course_id, topic, text, button_text, button_url, cover_url, message_id, status, created_at`

func scanDraft(row pgx.Row) (domain.Draft, error) {
	var d domain.Draft
	var courseID, messageID *int64
	var status string
	err := row.Scan(&d.ID, &d.ChannelID, &d.ThreadID, &courseID, &d.Topic, &d.Text,
		&d.ButtonText, &d.ButtonURL, &d.CoverURL, &messageID, &status, &d.CreatedAt)
	if err != nil {
		return d, err
	}
	if courseID != nil {
		d.CourseID = *courseID
	}
	if messageID != nil {
		d.MessageID = *messageID
	}
	d.Status = domain.DraftStatus(status)
	return d, nil
}

func (r *Drafts) Create(ctx context.Context, d domain.Draft) (domain.Draft, error) {
	status := string(d.Status)
	if status == "" {
		status = string(domain.DraftPending)
	}
	return scanDraft(r.db.pool.QueryRow(ctx,
		`INSERT INTO drafts (channel_id, thread_id, course_id, topic, text, button_text, button_url, cover_url, status)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		 RETURNING `+draftCols,
		d.ChannelID, d.ThreadID, nullZero(d.CourseID), d.Topic, d.Text,
		d.ButtonText, d.ButtonURL, d.CoverURL, status))
}

func (r *Drafts) Get(ctx context.Context, id int64) (domain.Draft, error) {
	d, err := scanDraft(r.db.pool.QueryRow(ctx, `SELECT `+draftCols+` FROM drafts WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return d, fmt.Errorf("черновик #%d не найден", id)
	}
	return d, err
}

func (r *Drafts) exec(ctx context.Context, id int64, sql string, args ...any) error {
	tag, err := r.db.pool.Exec(ctx, sql, append([]any{id}, args...)...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("черновик #%d не найден", id)
	}
	return nil
}

func (r *Drafts) SetStatus(ctx context.Context, id int64, s domain.DraftStatus) error {
	return r.exec(ctx, id, `UPDATE drafts SET status = $2 WHERE id = $1`, string(s))
}

func (r *Drafts) SetPublished(ctx context.Context, id int64, messageID int64) error {
	return r.exec(ctx, id, `UPDATE drafts SET status = 'published', message_id = $2 WHERE id = $1`, messageID)
}

func (r *Drafts) UpdateText(ctx context.Context, id int64, text string) error {
	return r.exec(ctx, id, `UPDATE drafts SET text = $2 WHERE id = $1`, text)
}

func (r *Drafts) UpdateDestination(ctx context.Context, id, chatID, threadID int64) error {
	return r.exec(ctx, id, `UPDATE drafts SET channel_id = $2, thread_id = $3 WHERE id = $1`, chatID, threadID)
}

func (r *Drafts) Recent(ctx context.Context, chatID int64, limit int) ([]domain.Draft, error) {
	rows, err := r.db.pool.Query(ctx,
		`SELECT `+draftCols+` FROM drafts
		 WHERE channel_id = $1 AND status <> 'rejected'
		 ORDER BY id DESC LIMIT $2`, chatID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Draft
	for rows.Next() {
		d, err := scanDraft(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
