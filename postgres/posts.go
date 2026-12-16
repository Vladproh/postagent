package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"postagent/domain"
)

type Posts struct{ db *DB }

const postCols = `id, channel_id, text, posted_at, views, reactions, forwards, cover_url`

func (r *Posts) Upsert(ctx context.Context, posts []domain.Post) error {
	return r.upsert(ctx, posts, false)
}

// Import сохраняет посты из MTProto-импорта истории и обновляет все счётчики.
// В отличие от Upsert реакции здесь тоже обновляются: MTProto присылает их
// актуальную сумму, а не ноль, как объект Message в Bot API.
func (r *Posts) Import(ctx context.Context, posts []domain.Post) error {
	return r.upsert(ctx, posts, true)
}

func (r *Posts) upsert(ctx context.Context, posts []domain.Post, importReactions bool) error {
	if len(posts) == 0 {
		return nil
	}
	conflict := `ON CONFLICT (channel_id, id) DO UPDATE SET
		text = EXCLUDED.text, views = EXCLUDED.views,
		forwards = EXCLUDED.forwards,
		cover_url = CASE WHEN EXCLUDED.cover_url <> '' THEN EXCLUDED.cover_url ELSE posts.cover_url END`
	if importReactions {
		conflict += `, reactions = EXCLUDED.reactions`
	}
	batch := &pgx.Batch{}
	for _, p := range posts {
		batch.Queue(`INSERT INTO posts (id, channel_id, text, posted_at, views, reactions, forwards, cover_url)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) `+conflict,
			p.ID, p.ChannelID, p.Text, p.PostedAt, p.Views, p.Reactions, p.Forwards, p.CoverURL)
	}
	br := r.db.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range posts {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

func (r *Posts) UpdateReactions(ctx context.Context, chatID, postID int64, reactions int) error {
	_, err := r.db.pool.Exec(ctx,
		`UPDATE posts SET reactions = $3 WHERE channel_id = $1 AND id = $2`,
		chatID, postID, reactions)
	return err
}

func (r *Posts) TopByEngagement(ctx context.Context, chatID int64, limit int) ([]domain.Post, error) {
	// Просмотры через Bot API известны только на момент публикации и быстро устаревают,
	// поэтому ранжируем по абсолютной вовлечённости, а не по доле от просмотров.
	return r.query(ctx,
		`SELECT `+postCols+` FROM posts
		 WHERE channel_id = $1
		 ORDER BY (reactions + 2 * forwards) DESC, posted_at DESC
		 LIMIT $2`, chatID, limit)
}

func (r *Posts) Recent(ctx context.Context, chatID int64, limit int) ([]domain.Post, error) {
	return r.query(ctx,
		`SELECT `+postCols+` FROM posts WHERE channel_id = $1 ORDER BY posted_at DESC LIMIT $2`, chatID, limit)
}

func (r *Posts) RandomCover(ctx context.Context, chatID int64) (string, error) {
	var cover string
	err := r.db.pool.QueryRow(ctx,
		`SELECT cover_url FROM posts
		 WHERE channel_id = $1 AND cover_url <> ''
		 ORDER BY random() LIMIT 1`, chatID).Scan(&cover)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return cover, err
}

func (r *Posts) query(ctx context.Context, sql string, args ...any) ([]domain.Post, error) {
	rows, err := r.db.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Post
	for rows.Next() {
		var p domain.Post
		if err := rows.Scan(&p.ID, &p.ChannelID, &p.Text, &p.PostedAt, &p.Views, &p.Reactions, &p.Forwards, &p.CoverURL); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
