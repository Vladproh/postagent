// Пакет history загружает существующую историю канала через MTProto.
// В отличие от Bot API, MTProto отдаёт старые сообщения и актуальные
// счётчики просмотров, реакций и репостов.
package history

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gotd/td/telegram/query"
	"github.com/gotd/td/telegram/query/dialogs"
	"github.com/gotd/td/telegram/query/messages"
	"github.com/gotd/td/tg"

	"postagent/domain"
)

const (
	batchSize        = 100
	botChannelPrefix = int64(1000000000000)
)

// Store сохраняет посты со всеми счётчиками, включая реакции.
type Store interface {
	Import(ctx context.Context, posts []domain.Post) error
}

type Importer struct {
	Store Store
	Log   *slog.Logger
}

type Stats struct {
	Seen     int // все полученные сообщения, включая служебные и без текста
	Imported int // сохранённые текстовые посты
}

func (i *Importer) logger() *slog.Logger {
	if i.Log != nil {
		return i.Log
	}
	return slog.Default()
}

var (
	errPeerFound = errors.New("peer found")
	errLimit     = errors.New("history limit reached")
)

// Import находит CHAT_ID среди диалогов авторизованного аккаунта и загружает
// его историю. limit == 0 означает всю доступную историю.
func (i *Importer) Import(ctx context.Context, api *tg.Client, botChatID int64, limit int) (Stats, error) {
	var stats Stats
	if i.Store == nil {
		return stats, errors.New("history: store is nil")
	}
	if limit < 0 {
		return stats, errors.New("history: limit must be >= 0")
	}

	peer, title, err := findPeer(ctx, api, botChatID)
	if err != nil {
		return stats, err
	}
	i.logger().Info("канал найден", "title", title, "chat_id", botChatID)

	batch := make([]domain.Post, 0, batchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := i.Store.Import(ctx, batch); err != nil {
			return fmt.Errorf("сохранение постов: %w", err)
		}
		batch = batch[:0]
		return nil
	}

	err = query.Messages(api).GetHistory(peer).BatchSize(batchSize).ForEach(ctx,
		func(ctx context.Context, elem messages.Elem) error {
			stats.Seen++
			msg, ok := elem.Msg.(*tg.Message)
			if ok {
				if post, ok := postFromMessage(msg, botChatID); ok {
					batch = append(batch, post)
					stats.Imported++
				}
			}

			if len(batch) >= batchSize {
				if err := flush(); err != nil {
					return err
				}
			}
			if stats.Seen%500 == 0 {
				i.logger().Info("загрузка истории", "seen", stats.Seen, "imported", stats.Imported)
			}
			if limit > 0 && stats.Seen >= limit {
				return errLimit
			}
			return nil
		})
	if err != nil && !errors.Is(err, errLimit) {
		return stats, fmt.Errorf("чтение истории: %w", err)
	}
	if err := flush(); err != nil {
		return stats, err
	}
	return stats, nil
}

// postFromMessage пропускает посты без текста: они не помогают обучению стилю.
func postFromMessage(msg *tg.Message, botChatID int64) (domain.Post, bool) {
	if strings.TrimSpace(msg.Message) == "" {
		return domain.Post{}, false
	}
	reactions := 0
	for _, r := range msg.Reactions.Results {
		reactions += r.Count
	}
	return domain.Post{
		ID:        int64(msg.ID),
		ChannelID: botChatID,
		Text:      msg.Message,
		PostedAt:  time.Unix(int64(msg.Date), 0),
		Views:     msg.Views,
		Reactions: reactions,
		Forwards:  msg.Forwards,
	}, true
}

type peerKind int

const (
	peerChat peerKind = iota
	peerChannel
)

// splitBotChatID преобразует ID из Bot API (-100... для канала/супергруппы,
// -... для обычной группы) в числовой ID из MTProto.
func splitBotChatID(id int64) (rawID int64, kind peerKind, err error) {
	switch {
	case id <= -botChannelPrefix:
		return -id - botChannelPrefix, peerChannel, nil
	case id < 0:
		return -id, peerChat, nil
	default:
		return 0, 0, fmt.Errorf("CHAT_ID должен быть отрицательным ID канала или группы, получено %d", id)
	}
}

func findPeer(ctx context.Context, api *tg.Client, botChatID int64) (tg.InputPeerClass, string, error) {
	rawID, kind, err := splitBotChatID(botChatID)
	if err != nil {
		return nil, "", err
	}

	var found tg.InputPeerClass
	var title string
	err = query.GetDialogs(api).BatchSize(batchSize).ForEach(ctx,
		func(ctx context.Context, elem dialogs.Elem) error {
			dialog, ok := elem.Dialog.(*tg.Dialog)
			if !ok {
				return nil
			}
			switch p := dialog.Peer.(type) {
			case *tg.PeerChannel:
				if kind != peerChannel || p.ChannelID != rawID {
					return nil
				}
				found = elem.Peer
				if channel, ok := elem.Entities.Channel(p.ChannelID); ok {
					title = channel.Title
				}
			case *tg.PeerChat:
				if kind != peerChat || p.ChatID != rawID {
					return nil
				}
				found = elem.Peer
				if chat, ok := elem.Entities.Chat(p.ChatID); ok {
					title = chat.Title
				}
			default:
				return nil
			}
			return errPeerFound
		})
	if err != nil && !errors.Is(err, errPeerFound) {
		return nil, "", fmt.Errorf("поиск канала в диалогах: %w", err)
	}
	if found == nil {
		return nil, "", fmt.Errorf("CHAT_ID %d не найден среди диалогов аккаунта: проверьте ID и что аккаунт состоит в канале", botChatID)
	}
	return found, title, nil
}
