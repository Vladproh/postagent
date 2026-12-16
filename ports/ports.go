package ports

import (
	"context"

	"postagent/domain"
)

type PostRepo interface {
	Upsert(ctx context.Context, posts []domain.Post) error
	// UpdateReactions обновляет сумму реакций поста (апдейты message_reaction_count).
	UpdateReactions(ctx context.Context, chatID, postID int64, reactions int) error
	TopByEngagement(ctx context.Context, chatID int64, limit int) ([]domain.Post, error)
	Recent(ctx context.Context, chatID int64, limit int) ([]domain.Post, error)
	// RandomCover возвращает локальную обложку одного из прошлых постов или "".
	RandomCover(ctx context.Context, chatID int64) (string, error)
}

type StyleRepo interface {
	// Get возвращает пустой профиль (Summary == ""), если стиль ещё не задан.
	Get(ctx context.Context, chatID int64) (domain.StyleProfile, error)
	Save(ctx context.Context, p domain.StyleProfile) error
}

type DraftRepo interface {
	Create(ctx context.Context, d domain.Draft) (domain.Draft, error)
	Get(ctx context.Context, id int64) (domain.Draft, error)
	SetStatus(ctx context.Context, id int64, s domain.DraftStatus) error
	SetPublished(ctx context.Context, id int64, messageID int64) error
	UpdateText(ctx context.Context, id int64, text string) error
	UpdateDestination(ctx context.Context, id, chatID, threadID int64) error
	// Recent — последние неотклонённые черновики группы (чтобы не повторять темы).
	Recent(ctx context.Context, chatID int64, limit int) ([]domain.Draft, error)
}

type CourseRepo interface {
	Get(ctx context.Context, id int64) (domain.Course, error)
	List(ctx context.Context) ([]domain.Course, error)
	Create(ctx context.Context, c domain.Course) (domain.Course, error)
}

type TopicRepo interface {
	Upsert(ctx context.Context, route domain.TopicRoute) error
	Get(ctx context.Context, slug string) (domain.TopicRoute, bool, error)
}

type LLM interface {
	Complete(ctx context.Context, system, user string) (string, error)
}

// Publisher публикует и редактирует посты в группе.
type Publisher interface {
	// Publish отправляет пост и возвращает message_id.
	Publish(ctx context.Context, d domain.Draft) (messageID int64, err error)
	// Edit редактирует уже опубликованный пост (d.MessageID обязателен).
	Edit(ctx context.Context, d domain.Draft) error
}
