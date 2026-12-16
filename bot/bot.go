// Пакет bot — второй Telegram-бот, через который вы общаетесь с агентом:
// получаете черновики с кнопками, правите их и подтверждаете публикацию.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"postagent/catalog"
	"postagent/domain"
	"postagent/ports"
	"postagent/telegram"
)

type Generator interface {
	Generate(ctx context.Context, courseID int64, idea string) (domain.Draft, error)
	GenerateChannelPost(ctx context.Context, idea string) (domain.Draft, error)
	Revise(ctx context.Context, draftID int64, instruction string) (domain.Draft, error)
	AnalyzeCourse(ctx context.Context, courseURL string) (domain.CourseAnalysis, error)
	SuggestCourseNames(ctx context.Context, description string, exclude []string) ([]string, error)
}

type Bot struct {
	API         *telegram.API
	Owner       int64 // единственный, кому бот отвечает
	DefaultChat int64
	Gen         Generator
	Drafts      ports.DraftRepo
	Courses     ports.CourseRepo
	Styles      ports.StyleRepo
	Topics      ports.TopicRepo
	Publisher   ports.Publisher
	Log         *slog.Logger
	CourseMode  bool // отдельный бот-публикатор для выкладки курсов

	Catalog    catalog.Options // витрина карточек: SOURCE_DOMAIN, BUTTON_URL, BUTTON_TEXT
	BindChatID int64           // чат форума, где работает /bind; 0 — любая группа, где бот админ

	pending      int64 // id черновика, для которого ждём инструкцию «что изменить»
	pricePending int64 // id курсового черновика, для которого ждём финальную цену
	topicPending int64 // id черновика, для которого ждём раздел форума
	topicSlug    string
	wizard       *courseWizard
}

const helpText = mainMenuText

func (b *Bot) logger() *slog.Logger {
	if b.Log != nil {
		return b.Log
	}
	return slog.Default()
}

// Run читает обновления (long polling) до отмены ctx.
func (b *Bot) Run(ctx context.Context) error {
	var offset int64
	for ctx.Err() == nil {
		updates, err := b.API.GetUpdates(ctx, offset, 25)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			b.logger().Error("getUpdates", "err", err)
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
			}
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			b.handle(ctx, u)
		}
	}
	return ctx.Err()
}

func (b *Bot) handle(ctx context.Context, u telegram.Update) {
	defer func() {
		if r := recover(); r != nil {
			b.logger().Error("panic в обработчике", "recover", r)
		}
	}()
	switch {
	case u.CallbackQuery != nil:
		b.onCallback(ctx, u.CallbackQuery)
	case u.Message != nil:
		b.onMessage(ctx, u.Message)
	}
}

// HandleUpdate передаёт боту-публикатору только личные сообщения и кнопки.
// Посты канала возвращаются обратно в ingest.
func (b *Bot) HandleUpdate(ctx context.Context, u telegram.Update) bool {
	if !b.CourseMode {
		return false
	}
	if u.Message != nil && strings.HasPrefix(u.Message.Text, "/bind") {
		if b.canBindTopics(u.Message) {
			b.bindTopic(ctx, u.Message)
			return true
		}
		var fromID int64
		if u.Message.From != nil {
			fromID = u.Message.From.ID
		}
		b.logger().Warn("команда /bind проигнорирована: нет прав", "from", fromID, "chat", u.Message.Chat.ID, "thread", u.Message.ThreadID)
		return true
	}
	if u.CallbackQuery != nil {
		if u.CallbackQuery.Message == nil || u.CallbackQuery.Message.Chat.Type != "private" {
			return false
		}
	} else if u.Message == nil || u.Message.Chat.Type != "private" {
		return false
	}
	b.handle(ctx, u)
	return true
}

// ---- сообщения и команды ----

func (b *Bot) onMessage(ctx context.Context, m *telegram.Message) {
	if m.From == nil || m.From.ID != b.Owner {
		return // чужим не отвечаем
	}
	text := strings.TrimSpace(m.Text)
	if strings.HasPrefix(text, "/") {
		b.onCommand(ctx, text)
		return
	}
	// Новый курс можно начать в любой момент просто ссылкой, без кнопки.
	// Отдельное сообщение с URL не путаем с инструкцией редактирования.
	if b.CourseMode && b.Catalog.IsProductURL(text) {
		b.pending = 0
		b.pricePending = 0
		b.topicPending = 0
		b.wizard = nil
		b.createCatalogDraft(ctx, text)
		return
	}
	if b.pricePending != 0 {
		id := b.pricePending
		price, err := normalizePriceInput(text)
		if err != nil {
			b.Notify(ctx, err.Error()+"\nНапример: 299 или 299 ₽. Для отмены: /cancel")
			return
		}
		b.pricePending = 0
		msgID, err := b.publishPricedDraft(ctx, id, price)
		if errors.Is(err, errTopicSelection) {
			return
		}
		if err != nil {
			b.Notify(ctx, "❌ Не опубликовано: "+short(err.Error(), 600))
			return
		}
		b.Notify(ctx, fmt.Sprintf("✅ Опубликовано с ценой %s (черновик #%d, message_id %d)\n\nСледующий курс можно начать просто прислав новую ссылку.", price, id, msgID))
		return
	}
	if b.pending != 0 {
		id := b.pending
		b.pending = 0
		b.revise(ctx, id, text)
		return
	}
	if b.wizard != nil && b.onWizardMedia(ctx, m) {
		return
	}
	if b.wizard != nil {
		b.onWizardMessage(ctx, text)
		return
	}
	if text == "" {
		return
	}
	b.sendMainMenu(ctx, "Выберите действие кнопкой ниже. Для добавления курса нажмите «Выложить курс» — я спрошу всё по шагам.")
}

func (b *Bot) onCommand(ctx context.Context, text string) {
	cmd, args := text, ""
	if i := strings.IndexAny(text, " \n"); i >= 0 {
		cmd, args = text[:i], strings.TrimSpace(text[i+1:])
	}
	if at := strings.Index(cmd, "@"); at >= 0 {
		cmd = cmd[:at]
	}

	switch strings.ToLower(cmd) {
	case "/start", "/help", "/menu":
		b.pending = 0
		b.pricePending = 0
		b.topicPending = 0
		b.wizard = nil
		b.sendMainMenu(ctx, helpText)
	case "/cancel":
		b.pending = 0
		b.pricePending = 0
		b.topicPending = 0
		b.wizard = nil
		b.sendMainMenu(ctx, "Отменено. Выберите следующее действие.")
	case "/courses":
		b.cmdCourses(ctx)
	case "/addcourse":
		b.cmdAddCourse(ctx, args)
	case "/style":
		b.cmdStyle(ctx, args)
	case "/post":
		b.generateChannelPost(ctx, args)
	case "/new":
		b.cmdNew(ctx, args)
	default:
		b.sendMainMenu(ctx, "Неизвестная команда. Лучше воспользуйтесь кнопками ниже.")
	}
}

func (b *Bot) cmdCourses(ctx context.Context) {
	courses, err := b.Courses.List(ctx)
	if err != nil {
		b.Notify(ctx, "Ошибка: "+short(err.Error(), 500))
		return
	}
	if len(courses) == 0 {
		b.sendMainMenu(ctx, "Курсов пока нет. Нажмите «Выложить курс» — я спрошу название, обложку, ссылку и описание по шагам.")
		return
	}
	var sb strings.Builder
	sb.WriteString("Выберите курс кнопкой, чтобы создать пост:\n\n")
	rows := make([][]telegram.Button, 0, len(courses)+1)
	for _, c := range courses {
		fmt.Fprintf(&sb, "#%d · %s", c.ID, c.Name)
		if c.ChatID != 0 {
			fmt.Fprintf(&sb, " · чат %d", c.ChatID)
		}
		if c.ThreadID > 1 {
			fmt.Fprintf(&sb, " · тема %d", c.ThreadID)
		}
		sb.WriteString("\n")
		rows = append(rows, []telegram.Button{{
			Text: "✍️ " + short(c.Name, 45), CallbackData: fmt.Sprintf("post:%d", c.ID),
		}})
	}
	rows = append(rows, []telegram.Button{{Text: "🏠 В главное меню", CallbackData: "menu"}})
	b.sendKeyboard(ctx, sb.String(), &telegram.InlineKeyboard{Rows: rows})
}

func (b *Bot) cmdAddCourse(ctx context.Context, args string) {
	parts := strings.Split(args, "|")
	if len(parts) < 4 {
		b.Notify(ctx, "Формат:\n/addcourse Название | https://обложка | https://ссылка кнопки | Текст кнопки | chat_id | thread_id | Описание")
		return
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	c := domain.Course{Name: parts[0], CoverURL: parts[1], ButtonURL: parts[2], ButtonText: parts[3]}
	if c.Name == "" {
		b.Notify(ctx, "Название не может быть пустым.")
		return
	}
	if c.CoverURL != "" && !strings.HasPrefix(c.CoverURL, "https://") {
		b.Notify(ctx, "Ссылка на обложку должна начинаться с https://")
		return
	}
	if c.ButtonURL != "" && !strings.HasPrefix(c.ButtonURL, "http://") && !strings.HasPrefix(c.ButtonURL, "https://") {
		b.Notify(ctx, "Ссылка кнопки должна начинаться с http:// или https://")
		return
	}
	var err error
	if len(parts) > 4 && parts[4] != "" {
		if c.ChatID, err = strconv.ParseInt(parts[4], 10, 64); err != nil {
			b.Notify(ctx, "chat_id должен быть числом (например -1001234567890)")
			return
		}
	}
	if len(parts) > 5 && parts[5] != "" {
		if c.ThreadID, err = strconv.ParseInt(parts[5], 10, 64); err != nil {
			b.Notify(ctx, "thread_id должен быть числом")
			return
		}
	}
	if len(parts) > 6 {
		c.Description = strings.Join(parts[6:], "|")
	}

	created, err := b.Courses.Create(ctx, c)
	if err != nil {
		b.Notify(ctx, "Не удалось сохранить: "+short(err.Error(), 500))
		return
	}
	b.Notify(ctx, fmt.Sprintf("Курс #%d «%s» добавлен. Пробуйте: /new %d", created.ID, created.Name, created.ID))
}

func (b *Bot) cmdStyle(ctx context.Context, args string) {
	if args == "" {
		p, err := b.Styles.Get(ctx, b.DefaultChat)
		if err != nil {
			b.Notify(ctx, "Ошибка: "+short(err.Error(), 500))
			return
		}
		if p.Summary == "" {
			b.Notify(ctx, "Стиль не задан. Задайте: /style <описание тона, длины, приёмов>")
			return
		}
		b.Notify(ctx, "Текущий стиль:\n"+short(p.Summary, 3500))
		return
	}
	if err := b.Styles.Save(ctx, domain.StyleProfile{ChannelID: b.DefaultChat, Summary: args}); err != nil {
		b.Notify(ctx, "Не удалось сохранить: "+short(err.Error(), 500))
		return
	}
	b.Notify(ctx, "Стиль сохранён.")
}

func (b *Bot) cmdNew(ctx context.Context, args string) {
	idStr, idea, _ := strings.Cut(args, " ")
	courseID, err := strconv.ParseInt(strings.TrimSpace(idStr), 10, 64)
	if err != nil {
		b.Notify(ctx, "Формат: /new <id курса> [идея]\nСписок курсов: /courses")
		return
	}
	b.generateForCourse(ctx, courseID, idea)
}

func (b *Bot) generateChannelPost(ctx context.Context, idea string) {
	b.Notify(ctx, "⏳ Генерирую пост по истории и стилю канала…")
	d, err := b.Gen.GenerateChannelPost(ctx, strings.TrimSpace(idea))
	if err != nil {
		b.Notify(ctx, "Не получилось: "+short(err.Error(), 600))
		return
	}
	if err := b.SendDraft(ctx, d); err != nil {
		b.Notify(ctx, "Черновик #"+strconv.FormatInt(d.ID, 10)+" создан, но не отправился: "+short(err.Error(), 600))
	}
}

func (b *Bot) generateForCourse(ctx context.Context, courseID int64, idea string) {
	b.Notify(ctx, "⏳ Генерирую…")
	d, err := b.Gen.Generate(ctx, courseID, strings.TrimSpace(idea))
	if err != nil {
		b.Notify(ctx, "Не получилось: "+short(err.Error(), 600))
		return
	}
	if err := b.SendDraft(ctx, d); err != nil {
		b.Notify(ctx, "Черновик #"+strconv.FormatInt(d.ID, 10)+" создан, но не отправился: "+short(err.Error(), 600))
	}
}

func (b *Bot) revise(ctx context.Context, draftID int64, instruction string) {
	b.Notify(ctx, "⏳ Переписываю…")
	d, err := b.Gen.Revise(ctx, draftID, instruction)
	if err != nil {
		b.Notify(ctx, "Не получилось: "+short(err.Error(), 600))
		return
	}
	if err := b.SendDraft(ctx, d); err != nil {
		b.Notify(ctx, "Черновик обновлён, но не отправился: "+short(err.Error(), 600))
	}
}

// ---- кнопки ----

func (b *Bot) onCallback(ctx context.Context, cq *telegram.CallbackQuery) {
	if cq.From.ID != b.Owner {
		return
	}
	if b.onTopicCallback(ctx, cq) {
		return
	}
	if b.onMenuCallback(ctx, cq) {
		return
	}
	action, idStr, ok := strings.Cut(cq.Data, ":")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if !ok || err != nil {
		return
	}

	switch action {
	case "pub":
		if b.CourseMode {
			d, getErr := b.Drafts.Get(ctx, id)
			if getErr == nil && d.CourseID != 0 && d.Status != domain.DraftPublished && d.Status != domain.DraftRejected {
				b.pending = 0
				b.topicPending = 0
				b.wizard = nil
				b.pricePending = id
				b.answer(ctx, cq.ID, "")
				b.Notify(ctx, "Какую цену выставить за курс или материал? Напишите число, например: 299 или 299 ₽. Для отмены: /cancel")
				return
			}
		}
		b.answer(ctx, cq.ID, "Публикую…")
		msgID, err := b.Publish(ctx, id)
		if err != nil {
			b.Notify(ctx, "❌ Не опубликовано: "+short(err.Error(), 600))
			return
		}
		b.Notify(ctx, fmt.Sprintf("✅ Опубликовано (черновик #%d, message_id %d)", id, msgID))

	case "rew":
		b.answer(ctx, cq.ID, "")
		b.pricePending = 0
		b.topicPending = 0
		b.wizard = nil
		b.pending = id
		b.Notify(ctx, fmt.Sprintf("✏️ Что изменить в черновике #%d? Напишите инструкцию одним сообщением (или /cancel).", id))

	case "rej":
		b.pricePending = 0
		b.topicPending = 0
		d, err := b.Drafts.Get(ctx, id)
		if err != nil {
			b.answer(ctx, cq.ID, "Не найден")
			return
		}
		if d.Status == domain.DraftPublished {
			b.answer(ctx, cq.ID, "Уже опубликован")
			return
		}
		if err := b.Drafts.SetStatus(ctx, id, domain.DraftRejected); err != nil {
			b.answer(ctx, cq.ID, "Ошибка")
			return
		}
		b.answer(ctx, cq.ID, "Отклонён")
	}
}

func (b *Bot) answer(ctx context.Context, callbackID, text string) {
	if err := b.API.AnswerCallback(ctx, callbackID, text); err != nil {
		b.logger().Warn("answerCallback", "err", err)
	}
}

// Publish публикует черновик в группу и помечает его опубликованным.
func (b *Bot) Publish(ctx context.Context, draftID int64) (int64, error) {
	d, err := b.Drafts.Get(ctx, draftID)
	if err != nil {
		return 0, err
	}
	switch d.Status {
	case domain.DraftPublished:
		return d.MessageID, errors.New("этот черновик уже опубликован")
	case domain.DraftRejected:
		return 0, errors.New("этот черновик был отклонён")
	}
	msgID, err := b.Publisher.Publish(ctx, d)
	if err != nil {
		return 0, err
	}
	if err := b.Drafts.SetPublished(ctx, d.ID, msgID); err != nil {
		return msgID, fmt.Errorf("пост вышел (message_id %d), но статус в БД не обновился: %w", msgID, err)
	}
	return msgID, nil
}

// SendDraft присылает владельцу предпросмотр черновика с кнопками.
func (b *Bot) SendDraft(ctx context.Context, d domain.Draft) error {
	meta := fmt.Sprintf("📝 Черновик #%d · курс %d · чат %d", d.ID, d.CourseID, d.ChannelID)
	if d.ThreadID > 1 {
		meta += fmt.Sprintf(" · тема %d", d.ThreadID)
	}
	b.Notify(ctx, meta)

	rows := [][]telegram.Button{{
		{Text: "✅ Опубликовать", CallbackData: fmt.Sprintf("pub:%d", d.ID)},
		{Text: "✏️ Переписать", CallbackData: fmt.Sprintf("rew:%d", d.ID)},
		{Text: "🗑 Отклонить", CallbackData: fmt.Sprintf("rej:%d", d.ID)},
	}}
	if d.ButtonText != "" && d.ButtonURL != "" { // как будет выглядеть кнопка поста
		rows = append(rows, []telegram.Button{{Text: d.ButtonText, URL: d.ButtonURL}})
	}
	kb := &telegram.InlineKeyboard{Rows: rows}

	var err error
	if d.CoverURL != "" {
		_, err = b.API.SendPhoto(ctx, b.Owner, d.CoverURL, d.Text, "HTML", kb)
	} else {
		_, err = b.API.SendMessage(ctx, b.Owner, d.Text, "HTML", kb)
	}
	return err
}

// Notify отправляет владельцу короткое служебное сообщение (без разметки).
func (b *Bot) Notify(ctx context.Context, text string) {
	if _, err := b.API.SendMessage(ctx, b.Owner, text, "", nil); err != nil {
		b.logger().Error("notify", "err", err)
	}
}

func short(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
