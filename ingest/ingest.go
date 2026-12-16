// Пакет ingest собирает посты групп/каналов, где публикующий бот — админ:
// текст и время из channel_post/message, счётчики реакций — из message_reaction_count.
// Собранное ложится в таблицу posts и потом идёт в промпт генерации
// (образцы стиля и «не повторяться»).
//
// Ограничение Bot API: историю канала задним числом получить нельзя,
// поэтому сбор идёт «с момента запуска». Бот при этом не должен иметь webhook.
package ingest

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"postagent/domain"
	"postagent/ports"
	"postagent/telegram"
)

// allowedUpdates — типы обновлений, которые запрашиваем у Bot API.
var allowedUpdates = []string{
	"channel_post", "edited_channel_post",
	"message", "edited_message", // посты в супергруппе приходят как message
	"message_reaction_count", "callback_query",
}

type UpdateHandler interface {
	HandleUpdate(ctx context.Context, u telegram.Update) bool
}

type Poller struct {
	API     *telegram.API
	Posts   ports.PostRepo
	Handler UpdateHandler // личные команды боту выкладки курсов
	Log     *slog.Logger
}

func (p *Poller) logger() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.Default()
}

// Run опрашивает getUpdates, пока не отменён ctx.
func (p *Poller) Run(ctx context.Context) error {
	var offset int64
	for ctx.Err() == nil {
		updates, err := p.API.GetUpdatesFor(ctx, offset, 25, allowedUpdates)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			p.logger().Error("ingest: getUpdates", "err", err)
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
			}
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			p.handle(ctx, u)
		}
	}
	return ctx.Err()
}

func (p *Poller) handle(ctx context.Context, u telegram.Update) {
	defer func() {
		if r := recover(); r != nil {
			p.logger().Error("ingest: panic", "recover", r)
		}
	}()
	if p.Handler != nil && p.Handler.HandleUpdate(ctx, u) {
		return
	}

	// Счётчики реакций приходят отдельным апдейтом.
	if rc := u.MessageReactionCount; rc != nil {
		total := 0
		for _, r := range rc.Reactions {
			total += r.TotalCount
		}
		if err := p.Posts.UpdateReactions(ctx, rc.Chat.ID, rc.MessageID, total); err != nil {
			p.logger().Error("ingest: reactions", "err", err, "post", rc.MessageID)
		}
		return
	}

	m := u.Post()
	if m == nil {
		return
	}
	switch m.Chat.Type {
	case "group", "supergroup", "channel":
	default:
		return // личку и прочее не считаем постами
	}
	text := m.Text
	if text == "" {
		text = m.Caption
	}
	if strings.TrimSpace(text) == "" {
		return // сервисные сообщения и посты без текста бесполезны для анализа стиля
	}

	err := p.Posts.Upsert(ctx, []domain.Post{{
		ID:        m.MessageID,
		ChannelID: m.Chat.ID,
		Text:      text,
		PostedAt:  time.Unix(m.Date, 0),
		Views:     m.Views,
		Forwards:  m.Forwards,
	}})
	if err != nil {
		p.logger().Error("ingest: upsert", "err", err, "post", m.MessageID)
	}
}
