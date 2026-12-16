package bot

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"postagent/domain"
	"postagent/telegram"
)

const mainMenuText = `Создаю посты по истории и стилю вашего канала.

Нажмите «Создать пост» — я сам выберу свежую тему и пришлю черновик. В канал он попадёт только после кнопки «Опубликовать».

Чтобы задать свою тему: /post ваша тема
Чтобы настроить стиль: /style описание стиля`

// courseMenuText описывает сценарий выкладки карточек; домен витрины
// подставляется из SOURCE_DOMAIN, поэтому текст подходит любому проекту.
func (b *Bot) courseMenuText() string {
	return fmt.Sprintf("Выкладка карточек с сайта %s.\n\nМожно нажать «Выложить курс» или просто прислать ссылку на товар в любой момент — даже сразу после публикации предыдущего. Я сам возьму название, цену, описание, исходный сайт и обложку, затем покажу карточку перед публикацией.", b.Catalog.Domain())
}

type courseStep string

const (
	stepLink        courseStep = "link"
	stepName        courseStep = "name"
	stepCover       courseStep = "cover"
	stepDescription courseStep = "description" // запасной вариант, если страницу не удалось прочитать
)

type courseWizard struct {
	Step         courseStep
	Course       domain.Course
	Names        []string
	ExcludeNames []string
}

func (b *Bot) sendMainMenu(ctx context.Context, text string) {
	if b.CourseMode {
		if text == "" || text == mainMenuText {
			text = b.courseMenuText()
		}
		kb := &telegram.InlineKeyboard{Rows: [][]telegram.Button{
			{{Text: "📚 Выложить курс", CallbackData: "course:new"}},
			{{Text: "✍️ Пост о курсе", CallbackData: "courses:list"}},
		}}
		b.sendKeyboard(ctx, text, kb)
		return
	}
	if text == "" {
		text = mainMenuText
	}
	kb := &telegram.InlineKeyboard{Rows: [][]telegram.Button{
		{{Text: "✍️ Создать пост", CallbackData: "post:channel"}},
	}}
	b.sendKeyboard(ctx, text, kb)
}

func (b *Bot) sendKeyboard(ctx context.Context, text string, kb *telegram.InlineKeyboard) {
	if _, err := b.API.SendMessage(ctx, b.Owner, text, "", kb); err != nil {
		b.logger().Error("sendKeyboard", "err", err)
	}
}

func (b *Bot) wizardPrompt(ctx context.Context, text string, skipCover bool) {
	rows := make([][]telegram.Button, 0, 2)
	if skipCover {
		rows = append(rows, []telegram.Button{{Text: "Пропустить обложку", CallbackData: "course:skipcover"}})
	}
	rows = append(rows, []telegram.Button{{Text: "❌ Отмена", CallbackData: "course:cancel"}})
	b.sendKeyboard(ctx, text, &telegram.InlineKeyboard{Rows: rows})
}

// onMenuCallback обрабатывает кнопки меню и мастера. false означает,
// что это одна из старых кнопок черновика и её надо обработать в bot.go.
func (b *Bot) onMenuCallback(ctx context.Context, cq *telegram.CallbackQuery) bool {
	switch cq.Data {
	case "menu":
		b.answer(ctx, cq.ID, "")
		b.pending = 0
		b.pricePending = 0
		b.topicPending = 0
		b.wizard = nil
		b.sendMainMenu(ctx, mainMenuText)
		return true
	case "course:new":
		b.answer(ctx, cq.ID, "")
		b.pending = 0
		b.wizard = &courseWizard{}
		b.askCourseLink(ctx)
		return true
	case "course:cancel":
		b.answer(ctx, cq.ID, "Отменено")
		b.pricePending = 0
		b.topicPending = 0
		b.wizard = nil
		b.sendMainMenu(ctx, "Добавление курса отменено. Что делаем дальше?")
		return true
	case "course:skipcover":
		if b.wizard == nil || b.wizard.Step != stepCover {
			b.answer(ctx, cq.ID, "Сейчас другой шаг")
			return true
		}
		b.answer(ctx, cq.ID, "")
		b.wizard.Course.CoverURL = ""
		b.saveCourse(ctx)
		return true
	case "course:suggest":
		if b.wizard == nil || b.wizard.Step != stepName {
			b.answer(ctx, cq.ID, "Сейчас другой шаг")
			return true
		}
		b.answer(ctx, cq.ID, "")
		if len(b.wizard.Names) == 5 {
			b.sendNameSuggestions(ctx)
		} else {
			b.generateCourseNames(ctx)
		}
		return true
	case "course:more":
		if b.wizard == nil || b.wizard.Step != stepName {
			b.answer(ctx, cq.ID, "Сейчас другой шаг")
			return true
		}
		b.answer(ctx, cq.ID, "")
		b.generateCourseNames(ctx)
		return true
	case "post:new", "post:channel":
		b.answer(ctx, cq.ID, "")
		b.pending = 0
		b.pricePending = 0
		b.topicPending = 0
		b.wizard = nil
		b.generateChannelPost(ctx, "")
		return true
	case "courses:list":
		b.answer(ctx, cq.ID, "")
		b.pending = 0
		b.pricePending = 0
		b.topicPending = 0
		b.wizard = nil
		b.cmdCourses(ctx)
		return true
	}

	if index, ok := strings.CutPrefix(cq.Data, "course:name:"); ok {
		b.answer(ctx, cq.ID, "")
		if b.wizard == nil || b.wizard.Step != stepName {
			b.Notify(ctx, "Сейчас другой шаг. Начните добавление заново.")
			return true
		}
		i, err := strconv.Atoi(index)
		if err != nil || i < 0 || i >= len(b.wizard.Names) {
			b.Notify(ctx, "Этот вариант устарел. Нажмите «Придумать ещё названия».")
			return true
		}
		b.wizard.Course.Name = b.wizard.Names[i]
		b.askCourseCover(ctx)
		return true
	}

	if courseID, ok := strings.CutPrefix(cq.Data, "post:"); ok {
		id, err := strconv.ParseInt(courseID, 10, 64)
		if err != nil {
			b.answer(ctx, cq.ID, "Неверный курс")
			return true
		}
		b.answer(ctx, cq.ID, "")
		b.pending = 0
		b.pricePending = 0
		b.topicPending = 0
		b.wizard = nil
		b.generateForCourse(ctx, id, "")
		return true
	}
	return false
}

func (b *Bot) onWizardMessage(ctx context.Context, text string) {
	w := b.wizard
	if w == nil {
		return
	}
	text = strings.TrimSpace(text)

	switch w.Step {
	case stepLink:
		if b.Catalog.IsProductURL(text) {
			b.createCatalogDraft(ctx, text)
			return
		}
		if !validWebURL(text, false) {
			b.wizardPrompt(ctx, "Пришлите полную ссылку на курс, начинающуюся с https:// или http://", false)
			return
		}
		w.Course.ButtonURL = text
		b.Notify(ctx, "🔍 Анализирую страницу курса…")
		analysis, err := b.Gen.AnalyzeCourse(ctx, text)
		if err != nil {
			w.Step = stepDescription
			b.wizardPrompt(ctx, "Не удалось автоматически прочитать страницу. Напишите описание курса одним сообщением: для кого он, чему учит и что входит.\n\nПричина: "+short(err.Error(), 300), false)
			return
		}
		w.Course.Description = analysis.Description
		w.Names = analysis.Names
		w.ExcludeNames = append([]string(nil), analysis.Names...)
		b.askCourseName(ctx)

	case stepName:
		if text == "" {
			b.askCourseName(ctx)
			return
		}
		if len([]rune(text)) > 120 {
			b.wizardPrompt(ctx, "Название слишком длинное. Пришлите до 120 символов.", false)
			return
		}
		w.Course.Name = text
		b.askCourseCover(ctx)

	case stepCover:
		if !validWebURL(text, true) {
			b.askCourseCover(ctx)
			return
		}
		w.Course.CoverURL = text
		b.saveCourse(ctx)

	case stepDescription:
		if len([]rune(text)) < 10 {
			b.wizardPrompt(ctx, "Добавьте немного деталей, чтобы ИИ понимал, о чём писать. Например: «Курс для новичков, 20 уроков и практические задания».", false)
			return
		}
		w.Course.Description = text
		b.askCourseName(ctx)
	}
}

func (b *Bot) askCourseLink(ctx context.Context) {
	b.wizard.Step = stepLink
	b.wizardPrompt(ctx, "Шаг 1 из 3. Пришлите полную ссылку на ваш курс. Сначала я проанализирую страницу, затем помогу с названием.", false)
}

func (b *Bot) askCourseName(ctx context.Context) {
	b.wizard.Step = stepName
	kb := &telegram.InlineKeyboard{Rows: [][]telegram.Button{
		{{Text: "💡 Предложить названия курса", CallbackData: "course:suggest"}},
		{{Text: "❌ Отмена", CallbackData: "course:cancel"}},
	}}
	b.sendKeyboard(ctx, "Шаг 2 из 3. Напишите название курса текстом или нажмите «Предложить названия курса».", kb)
}

func (b *Bot) askCourseCover(ctx context.Context) {
	b.wizard.Step = stepCover
	b.wizardPrompt(ctx, "Шаг 3 из 3. Пришлите JPG-фото обложки файлом или HTTPS-ссылку на неё. Можно нажать «Пропустить обложку».", true)
}

func (b *Bot) generateCourseNames(ctx context.Context) {
	w := b.wizard
	if w == nil {
		return
	}
	b.Notify(ctx, "⏳ Придумываю названия…")
	names, err := b.Gen.SuggestCourseNames(ctx, w.Course.Description, w.ExcludeNames)
	if err != nil {
		b.Notify(ctx, "Не получилось: "+short(err.Error(), 500))
		if len(w.Names) > 0 {
			b.sendNameSuggestions(ctx)
		} else {
			b.askCourseName(ctx)
		}
		return
	}
	w.Names = names
	w.ExcludeNames = append(w.ExcludeNames, names...)
	b.sendNameSuggestions(ctx)
}

func (b *Bot) sendNameSuggestions(ctx context.Context) {
	w := b.wizard
	rows := make([][]telegram.Button, 0, len(w.Names)+1)
	for i, name := range w.Names {
		rows = append(rows, []telegram.Button{{
			Text: short(name, 60), CallbackData: fmt.Sprintf("course:name:%d", i),
		}})
	}
	rows = append(rows, []telegram.Button{
		{Text: "🔁 Придумать ещё названия", CallbackData: "course:more"},
		{Text: "❌ Отмена", CallbackData: "course:cancel"},
	})
	b.sendKeyboard(ctx, "Выберите название кнопкой или напишите своё текстом.", &telegram.InlineKeyboard{Rows: rows})
}

func (b *Bot) saveCourse(ctx context.Context) {
	w := b.wizard
	w.Course.ButtonText = "Открыть курс"
	created, err := b.Courses.Create(ctx, w.Course)
	if err != nil {
		b.wizard = nil
		b.sendMainMenu(ctx, "Не удалось сохранить курс: "+short(err.Error(), 500))
		return
	}
	b.wizard = nil
	kb := &telegram.InlineKeyboard{Rows: [][]telegram.Button{
		{{Text: "✍️ Создать пост об этом курсе", CallbackData: fmt.Sprintf("post:%d", created.ID)}},
		{{Text: "🏠 В главное меню", CallbackData: "menu"}},
	}}
	b.sendKeyboard(ctx, fmt.Sprintf("✅ Курс «%s» сохранён!\n\nТеперь можно создать пост. Публикация в канал будет только после вашей проверки.", created.Name), kb)
}

func validWebURL(raw string, httpsOnly bool) bool {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host == "" {
		return false
	}
	if httpsOnly {
		return u.Scheme == "https"
	}
	return u.Scheme == "https" || u.Scheme == "http"
}
