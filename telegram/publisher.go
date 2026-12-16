package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"postagent/domain"
)

const (
	maxTextLen    = 4096 // sendMessage
	maxCaptionLen = 1024 // sendPhoto / editMessageCaption
)

// Publisher публикует и редактирует посты в группе. Реализует ports.Publisher.
// Логика перенесена из Flask-приложения (/post и /edit_post).
type Publisher struct {
	api *API
}

func NewPublisher(token string) *Publisher {
	return &Publisher{api: NewAPI(token)}
}

// Publish отправляет пост: с обложкой (sendPhoto) или без (sendMessage).
func (p *Publisher) Publish(ctx context.Context, d domain.Draft) (int64, error) {
	if err := ValidateDraft(d); err != nil {
		return 0, err
	}

	if IsLocalCover(d.CoverURL) {
		var markup any
		if kb := postKeyboard(d); kb != nil {
			markup = kb
		}
		return p.api.SendPhotoWithThread(ctx, d.ChannelID, d.ThreadID, d.CoverURL, d.Text, "HTML", markup)
	}

	payload := map[string]any{
		"chat_id":    d.ChannelID,
		"parse_mode": "HTML",
	}
	if d.ThreadID > 1 { // 0 и 1 (General) — без message_thread_id
		payload["message_thread_id"] = d.ThreadID
	}
	if kb := postKeyboard(d); kb != nil {
		payload["reply_markup"] = kb
	}

	method := "sendMessage"
	if d.CoverURL != "" {
		method = "sendPhoto"
		payload["photo"] = d.CoverURL
		payload["caption"] = d.Text
	} else {
		payload["text"] = d.Text
	}

	res, err := p.api.Call(ctx, method, payload)
	if err != nil {
		return 0, err
	}
	return messageID(res)
}

// Edit редактирует текст (или подпись) и кнопку опубликованного поста.
// Саму картинку не меняет (для этого нужен editMessageMedia).
func (p *Publisher) Edit(ctx context.Context, d domain.Draft) error {
	if d.MessageID == 0 {
		return errors.New("edit: message_id is empty")
	}
	if err := ValidateDraft(d); err != nil {
		return err
	}

	payload := map[string]any{
		"chat_id":    d.ChannelID,
		"message_id": d.MessageID,
		"parse_mode": "HTML",
	}
	// Если reply_markup не передать, Telegram уберёт кнопку — поэтому всегда шлём актуальную.
	if kb := postKeyboard(d); kb != nil {
		payload["reply_markup"] = kb
	}

	method, field := "editMessageText", "text"
	if d.CoverURL != "" {
		method, field = "editMessageCaption", "caption"
	}
	payload[field] = d.Text

	_, err := p.api.Call(ctx, method, payload)

	// Пост был с картинкой, а мы этого не знали (например, опубликован вручную): пробуем подпись.
	var apiErr *APIError
	if errors.As(err, &apiErr) && method == "editMessageText" &&
		strings.Contains(apiErr.Description, "there is no text in the message to edit") {
		delete(payload, "text")
		payload["caption"] = d.Text
		_, err = p.api.Call(ctx, "editMessageCaption", payload)
	}

	// Ничего не изменилось — это не ошибка.
	if errors.As(err, &apiErr) && strings.Contains(apiErr.Description, "message is not modified") {
		return nil
	}
	return err
}

func postKeyboard(d domain.Draft) *InlineKeyboard {
	if d.ButtonText == "" || d.ButtonURL == "" {
		return nil
	}
	return &InlineKeyboard{Rows: [][]Button{{{Text: d.ButtonText, URL: d.ButtonURL}}}}
}

// ValidateDraft ловит очевидные ошибки до обращения к Telegram.
// Лимиты считаются грубо, по символам исходного текста с тегами.
func ValidateDraft(d domain.Draft) error {
	if d.ChannelID == 0 {
		return errors.New("chat_id is empty")
	}
	text := strings.TrimSpace(d.Text)
	if text == "" {
		return errors.New("text is empty")
	}
	limit := maxTextLen
	if d.CoverURL != "" {
		limit = maxCaptionLen
		if !strings.HasPrefix(d.CoverURL, "https://") && !IsLocalCover(d.CoverURL) {
			return errors.New("cover_url must be an https URL or file:/// path")
		}
	}
	if n := utf8.RuneCountInString(text); n > limit {
		return fmt.Errorf("text is too long: %d > %d", n, limit)
	}
	if (d.ButtonText == "") != (d.ButtonURL == "") {
		return errors.New("button needs both text and url")
	}
	if d.ButtonURL != "" && !strings.HasPrefix(d.ButtonURL, "http://") &&
		!strings.HasPrefix(d.ButtonURL, "https://") && !strings.HasPrefix(d.ButtonURL, "tg://") {
		return errors.New("button url must start with http(s):// or tg://")
	}
	return nil
}
