package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"postagent/domain"
)

type Styles struct{ db *DB }

func (r *Styles) Get(ctx context.Context, chatID int64) (domain.StyleProfile, error) {
	p := domain.StyleProfile{ChannelID: chatID}
	err := r.db.pool.QueryRow(ctx,
		`SELECT summary, updated_at FROM style_profiles WHERE channel_id = $1`, chatID).Scan(&p.Summary, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, nil // стиль ещё не задан
	}
	return p, err
}

func (r *Styles) Save(ctx context.Context, p domain.StyleProfile) error {
	_, err := r.db.pool.Exec(ctx,
		`INSERT INTO style_profiles (channel_id, summary, updated_at) VALUES ($1, $2, now())
		 ON CONFLICT (channel_id) DO UPDATE SET summary = EXCLUDED.summary, updated_at = now()`,
		p.ChannelID, p.Summary)
	return err
}
