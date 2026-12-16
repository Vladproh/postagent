package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"postagent/catalog"
	"postagent/domain"
	"postagent/telegram"
)

var (
	errTopicSelection = errors.New("нужно выбрать тему публикации")
	errTopicUnbound   = errors.New("тема ещё не привязана")
)

const anonymousAdminBotID int64 = 1087968824 // официальный GroupAnonymousBot Telegram

// canBindTopics разрешает команду /bind в группах и супергруппах.
// Если задан BindChatID, команда работает только в этом чате;
// 0 — в любой группе, где бот является админом (права проверяются ниже).
func (b *Bot) canBindTopics(m *telegram.Message) bool {
	if m.Chat.Type != "supergroup" && m.Chat.Type != "group" {
		return false
	}
	if b.BindChatID != 0 && m.Chat.ID != b.BindChatID {
		return false
	}
	// Админ может писать от имени самого канала (sender_chat) или через
	// GroupAnonymousBot. Обычный подписчик при этом не получает прав на /bind.
	if m.SenderChat != nil && m.SenderChat.ID == m.Chat.ID {
		return true
	}
	if m.From == nil {
		return true // анонимный администратор без открытого from
	}
	return m.From.ID == b.Owner || m.From.ID == anonymousAdminBotID
}

func (b *Bot) publishCourseToTopic(ctx context.Context, d domain.Draft) (int64, error) {
	course, err := b.Courses.Get(ctx, d.CourseID)
	if err != nil {
		return 0, err
	}
	slug := catalog.DetectTopic(course)
	if slug != "" {
		messageID, err := b.publishToSlug(ctx, d.ID, slug)
		if err == nil {
			return messageID, nil
		}
		if !errors.Is(err, errTopicUnbound) {
			return 0, err
		}
	}

	b.topicPending = d.ID
	b.topicSlug = slug
	b.sendTopicChoices(ctx, slug)
	return 0, errTopicSelection
}

func (b *Bot) publishToSlug(ctx context.Context, draftID int64, slug string) (int64, error) {
	def, ok := catalog.TopicDefinitionBySlug(slug)
	if !ok {
		return 0, fmt.Errorf("неизвестный раздел %q", slug)
	}
	if b.Topics == nil {
		return 0, errors.New("репозиторий тем не настроен")
	}
	route, found, err := b.Topics.Get(ctx, slug)
	if err != nil {
		return 0, err
	}
	if !found {
		// Заранее известный номер темы есть только в seed.sql клиента;
		// без привязки просим владельца сделать /bind в нужной теме.
		if def.ThreadID == 0 || b.BindChatID == 0 {
			return 0, errTopicUnbound
		}
		route = domain.TopicRoute{ChatID: b.BindChatID, ThreadID: def.ThreadID, Slug: def.Slug, Title: def.Title}
	}
	if route.ThreadID <= 1 {
		return 0, errTopicUnbound
	}
	if err := b.Drafts.UpdateDestination(ctx, draftID, route.ChatID, route.ThreadID); err != nil {
		return 0, err
	}
	return b.Publish(ctx, draftID)
}

func topicChoiceText(recommended string) string {
	text := "Цена сохранена, но черновик ещё НЕ опубликован.\n\n"
	if def, ok := catalog.TopicDefinitionBySlug(recommended); ok && def.ThreadID == 0 {
		return text + fmt.Sprintf("Откройте тему «%s» и отправьте в ней команду:\n/bind %s\n\nПосле этого курс опубликуется автоматически. Если нужен другой раздел, выберите его кнопкой ниже.", def.Title, def.Slug)
	}
	return text + "Выберите раздел форума для публикации. Если тема ещё не привязана, отправьте в ней команду /bind <код> — после этого я опубликую автоматически."
}

func (b *Bot) sendTopicChoices(ctx context.Context, recommended string) {
	rows := make([][]telegram.Button, 0, len(catalog.TopicDefinitions)/2+1)
	row := make([]telegram.Button, 0, 2)
	for _, def := range catalog.TopicDefinitions {
		title := def.Title
		if def.Slug == recommended {
			title = "• " + title
		}
		row = append(row, telegram.Button{Text: title, CallbackData: "topic:" + def.Slug})
		if len(row) == 2 {
			rows = append(rows, row)
			row = make([]telegram.Button, 0, 2)
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	text := topicChoiceText(recommended)
	b.sendKeyboard(ctx, text, &telegram.InlineKeyboard{Rows: rows})
}

func (b *Bot) onTopicCallback(ctx context.Context, cq *telegram.CallbackQuery) bool {
	slug, ok := strings.CutPrefix(cq.Data, "topic:")
	if !ok {
		return false
	}
	def, ok := catalog.TopicDefinitionBySlug(slug)
	if !ok {
		b.answer(ctx, cq.ID, "Неизвестный раздел")
		return true
	}
	if b.topicPending == 0 {
		b.answer(ctx, cq.ID, "Сначала введите цену курса")
		return true
	}
	b.topicSlug = slug
	messageID, err := b.publishToSlug(ctx, b.topicPending, slug)
	if errors.Is(err, errTopicUnbound) {
		b.answer(ctx, cq.ID, "Сначала привяжите тему")
		b.Notify(ctx, fmt.Sprintf("Отправьте в теме «%s» команду:\n/bind %s\n\nПосле этого черновик #%d опубликуется автоматически.", def.Title, def.Slug, b.topicPending))
		return true
	}
	if err != nil {
		b.answer(ctx, cq.ID, "Ошибка публикации")
		b.Notify(ctx, "❌ Не опубликовано: "+short(err.Error(), 500))
		return true
	}
	draftID := b.topicPending
	b.topicPending = 0
	b.topicSlug = ""
	b.answer(ctx, cq.ID, "Опубликовано")
	b.Notify(ctx, fmt.Sprintf("✅ Опубликовано в раздел «%s» (черновик #%d, message_id %d)\n\nСледующий курс можно начать просто прислав новую ссылку.", def.Title, draftID, messageID))
	return true
}

// bindTopic привязывает тему форума по команде владельца в ней.
func (b *Bot) bindTopic(ctx context.Context, m *telegram.Message) {
	slug := strings.TrimSpace(strings.TrimPrefix(m.Text, "/bind"))
	def, ok := catalog.TopicDefinitionBySlug(slug)
	if !ok {
		b.Notify(ctx, "Неизвестный код раздела: "+slug)
		return
	}
	if m.ThreadID <= 1 {
		b.Notify(ctx, "Эту команду нужно отправить внутри темы форума, а не в General.")
		return
	}
	route := domain.TopicRoute{ChatID: m.Chat.ID, ThreadID: m.ThreadID, Slug: def.Slug, Title: def.Title}
	if b.Topics == nil {
		b.Notify(ctx, "Репозиторий тем не настроен")
		return
	}
	if err := b.Topics.Upsert(ctx, route); err != nil {
		b.Notify(ctx, "Не удалось сохранить тему: "+short(err.Error(), 400))
		return
	}
	if b.topicPending == 0 || b.topicSlug != slug {
		b.Notify(ctx, fmt.Sprintf("✅ Раздел «%s» привязан. Новые курсы этой категории будут публиковаться сюда.", def.Title))
		return
	}

	draftID := b.topicPending
	messageID, err := b.publishToSlug(ctx, draftID, slug)
	if err != nil {
		b.Notify(ctx, "Тема привязана, но публикация не удалась: "+short(err.Error(), 500))
		return
	}
	b.topicPending = 0
	b.topicSlug = ""
	b.Notify(ctx, fmt.Sprintf("✅ Тема привязана, курс опубликован в «%s» (черновик #%d, message_id %d)\n\nСледующий курс можно начать просто прислав новую ссылку.", def.Title, draftID, messageID))
}
