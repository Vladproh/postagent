package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// API — минимальный клиент Bot API (только стандартная библиотека).
type API struct {
	base  string
	token string
	http  *http.Client
}

func NewAPI(token string) *API {
	return &API{
		base:  "https://api.telegram.org/bot" + token + "/",
		token: token,
		http:  &http.Client{Timeout: 50 * time.Second}, // больше, чем long-poll таймаут getUpdates
	}
}

// APIError — ошибка, которую вернул Telegram.
type APIError struct {
	Method      string
	Code        int
	Description string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram %s: %d %s", e.Method, e.Code, e.Description)
}

type apiResponse struct {
	OK          bool            `json:"ok"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// Call вызывает метод Bot API с JSON-телом.
func (a *API) Call(ctx context.Context, method string, payload map[string]any) (json.RawMessage, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+method, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := a.http.Do(req)
		if err != nil {
			// url.Error содержит полный URL вместе с токеном — не отдаём его в лог.
			var ue *url.Error
			if errors.As(err, &ue) {
				err = ue.Err
			}
			return nil, fmt.Errorf("telegram %s: %w", method, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var r apiResponse
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, fmt.Errorf("telegram %s: bad response (status %d)", method, resp.StatusCode)
		}
		if r.OK {
			return r.Result, nil
		}

		// Flood control: один раз ждём и повторяем.
		if resp.StatusCode == http.StatusTooManyRequests && attempt == 0 &&
			r.Parameters.RetryAfter > 0 && r.Parameters.RetryAfter <= 30 {
			select {
			case <-time.After(time.Duration(r.Parameters.RetryAfter) * time.Second):
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return nil, &APIError{Method: method, Code: resp.StatusCode, Description: r.Description}
	}
	return nil, fmt.Errorf("telegram %s: retries exhausted", method)
}

// ---- типы ----

type User struct {
	ID int64 `json:"id"`
}

type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"` // private, group, supergroup, channel
}

type PhotoSize struct {
	FileID   string `json:"file_id"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	FileSize int64  `json:"file_size"`
}

type Document struct {
	FileID   string `json:"file_id"`
	FileName string `json:"file_name"`
	MimeType string `json:"mime_type"`
	FileSize int64  `json:"file_size"`
}

type Message struct {
	MessageID  int64       `json:"message_id"`
	ThreadID   int64       `json:"message_thread_id"`
	From       *User       `json:"from"`
	Chat       Chat        `json:"chat"`
	SenderChat *Chat       `json:"sender_chat"`
	Text       string      `json:"text"`
	Caption    string      `json:"caption"` // подпись к фото/файлу — для постов с картинкой это и есть текст
	Date       int64       `json:"date"`
	Views      int         `json:"views"`
	Forwards   int         `json:"forwards"`
	Photo      []PhotoSize `json:"photo"`
	Document   *Document   `json:"document"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

// ReactionCount — счётчик реакций одного типа (сам тип нам не важен).
type ReactionCount struct {
	TotalCount int `json:"total_count"`
}

// MessageReactionCountUpdated — апдейт message_reaction_count:
// новая сумма реакций на посте (приходит на каждое изменение).
type MessageReactionCountUpdated struct {
	Chat      Chat            `json:"chat"`
	MessageID int64           `json:"message_id"`
	Date      int64           `json:"date"`
	Reactions []ReactionCount `json:"reactions"`
}

type Update struct {
	UpdateID             int64                        `json:"update_id"`
	Message              *Message                     `json:"message"`
	EditedMessage        *Message                     `json:"edited_message"`
	ChannelPost          *Message                     `json:"channel_post"`
	EditedChannelPost    *Message                     `json:"edited_channel_post"`
	MessageReactionCount *MessageReactionCountUpdated `json:"message_reaction_count"`
	CallbackQuery        *CallbackQuery               `json:"callback_query"`
}

// Post возвращает сообщение-пост из любого подходящего поля апдейта (или nil).
func (u Update) Post() *Message {
	switch {
	case u.Message != nil:
		return u.Message
	case u.EditedMessage != nil:
		return u.EditedMessage
	case u.ChannelPost != nil:
		return u.ChannelPost
	default:
		return u.EditedChannelPost
	}
}

type Button struct {
	Text         string `json:"text"`
	URL          string `json:"url,omitempty"`
	CallbackData string `json:"callback_data,omitempty"`
}

type InlineKeyboard struct {
	Rows [][]Button `json:"inline_keyboard"`
}

// ---- методы ----

// GetUpdates — апдейты для бота согласования (сообщения и колбэки).
func (a *API) GetUpdates(ctx context.Context, offset int64, timeoutSec int) ([]Update, error) {
	return a.GetUpdatesFor(ctx, offset, timeoutSec, []string{"message", "callback_query"})
}

// GetUpdatesFor — то же, но с явным списком типов апдейтов (для ingest-поллера).
func (a *API) GetUpdatesFor(ctx context.Context, offset int64, timeoutSec int, allowed []string) ([]Update, error) {
	res, err := a.Call(ctx, "getUpdates", map[string]any{
		"offset":          offset,
		"timeout":         timeoutSec,
		"allowed_updates": allowed,
	})
	if err != nil {
		return nil, err
	}
	var updates []Update
	if err := json.Unmarshal(res, &updates); err != nil {
		return nil, fmt.Errorf("getUpdates: parse: %w", err)
	}
	return updates, nil
}

// SendMessage: markup — *InlineKeyboard или nil (передавайте именно литерал nil).
func (a *API) SendMessage(ctx context.Context, chatID int64, text, parseMode string, markup any) (int64, error) {
	p := map[string]any{"chat_id": chatID, "text": text}
	if parseMode != "" {
		p["parse_mode"] = parseMode
	}
	if markup != nil {
		p["reply_markup"] = markup
	}
	res, err := a.Call(ctx, "sendMessage", p)
	if err != nil {
		return 0, err
	}
	return messageID(res)
}

func (a *API) SendPhoto(ctx context.Context, chatID int64, photoURL, caption, parseMode string, markup any) (int64, error) {
	return a.SendPhotoWithThread(ctx, chatID, 0, photoURL, caption, parseMode, markup)
}

// SendPhotoWithThread отправляет фото по URL или локальному file:/// пути.
func (a *API) SendPhotoWithThread(ctx context.Context, chatID, threadID int64, photoURL, caption, parseMode string, markup any) (int64, error) {
	if IsLocalCover(photoURL) {
		return a.sendPhotoFile(ctx, chatID, threadID, photoURL, caption, parseMode, markup)
	}
	p := map[string]any{"chat_id": chatID, "photo": photoURL, "caption": caption}
	if threadID > 1 {
		p["message_thread_id"] = threadID
	}
	if parseMode != "" {
		p["parse_mode"] = parseMode
	}
	if markup != nil {
		p["reply_markup"] = markup
	}
	res, err := a.Call(ctx, "sendPhoto", p)
	if err != nil {
		return 0, err
	}
	return messageID(res)
}

func (a *API) AnswerCallback(ctx context.Context, callbackID, text string) error {
	p := map[string]any{"callback_query_id": callbackID}
	if text != "" {
		p["text"] = text
	}
	_, err := a.Call(ctx, "answerCallbackQuery", p)
	return err
}

func messageID(res json.RawMessage) (int64, error) {
	var m struct {
		MessageID int64 `json:"message_id"`
	}
	if err := json.Unmarshal(res, &m); err != nil {
		return 0, fmt.Errorf("parse result: %w", err)
	}
	return m.MessageID, nil
}
