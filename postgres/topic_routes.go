package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"postagent/domain"
)

type TopicRoutes struct{ db *DB }

func (r *TopicRoutes) Upsert(ctx context.Context, route domain.TopicRoute) error {
	_, err := r.db.pool.Exec(ctx,
		`INSERT INTO topic_routes (slug, title, chat_id, thread_id) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (slug) DO UPDATE SET title = EXCLUDED.title, chat_id = EXCLUDED.chat_id, thread_id = EXCLUDED.thread_id`,
		route.Slug, route.Title, route.ChatID, route.ThreadID)
	return err
}

func (r *TopicRoutes) Get(ctx context.Context, slug string) (domain.TopicRoute, bool, error) {
	var route domain.TopicRoute
	err := r.db.pool.QueryRow(ctx,
		`SELECT slug, title, chat_id, thread_id FROM topic_routes WHERE slug = $1`, slug).
		Scan(&route.Slug, &route.Title, &route.ChatID, &route.ThreadID)
	if errors.Is(err, pgx.ErrNoRows) {
		return route, false, nil
	}
	if err != nil {
		return route, false, err
	}
	return route, true, nil
}
