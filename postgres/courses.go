package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"postagent/domain"
)

type Courses struct{ db *DB }

const courseCols = `id, name, description, cover_url, button_url, button_text, chat_id, thread_id, price, category, source_url`

func scanCourse(row pgx.Row) (domain.Course, error) {
	var c domain.Course
	var chatID, threadID *int64
	err := row.Scan(&c.ID, &c.Name, &c.Description, &c.CoverURL, &c.ButtonURL, &c.ButtonText, &chatID, &threadID, &c.Price, &c.Category, &c.SourceURL)
	if err != nil {
		return c, err
	}
	if chatID != nil {
		c.ChatID = *chatID
	}
	if threadID != nil {
		c.ThreadID = *threadID
	}
	return c, nil
}

func (r *Courses) Get(ctx context.Context, id int64) (domain.Course, error) {
	c, err := scanCourse(r.db.pool.QueryRow(ctx, `SELECT `+courseCols+` FROM courses WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, fmt.Errorf("курс #%d не найден (список: /courses)", id)
	}
	return c, err
}

func (r *Courses) List(ctx context.Context) ([]domain.Course, error) {
	rows, err := r.db.pool.Query(ctx, `SELECT `+courseCols+` FROM courses ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Course
	for rows.Next() {
		c, err := scanCourse(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *Courses) Create(ctx context.Context, c domain.Course) (domain.Course, error) {
	return scanCourse(r.db.pool.QueryRow(ctx,
		`INSERT INTO courses (name, description, cover_url, button_url, button_text, chat_id, thread_id, price, category, source_url)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		 RETURNING `+courseCols,
		c.Name, c.Description, c.CoverURL, c.ButtonURL, c.ButtonText, nullZero(c.ChatID), nullZero(c.ThreadID), c.Price, c.Category, c.SourceURL))
}
