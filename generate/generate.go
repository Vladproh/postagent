package generate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"postagent/domain"
	"postagent/ports"
)

const (
	maxTextLen       = 3800 // с запасом от лимита Telegram 4096
	maxCaptionLen    = 950  // с запасом от лимита подписи 1024
	maxButtonLen     = 30
	channelTargetLen = 700 // короткие посты с картинкой; 950 — только технический предел
)

type Service struct {
	Posts         ports.PostRepo
	Styles        ports.StyleRepo
	Drafts        ports.DraftRepo
	Courses       ports.CourseRepo
	LLM           ports.LLM
	DefaultChatID int64
}

const channelSystemPrompt = `Ты автор Telegram-канала. Твоя задача — поддерживать канал живым: писать полезные, интересные и самостоятельные посты для читателей.

Правила:
- Пиши строго в стиле, описанном в разделе «Стиль».
- Учитывай лучшие прошлые посты как образцы, но не копируй их.
- Раздел «Каталог курсов» — источник тем и фактов. Можешь выбрать любой курс и написать пост по мотивам его темы, но не копируй описание дословно.
- Если пишешь о конкретном курсе, используй только факты из его карточки: название, описание, категорию и цену, если она указана.
- Не выдумывай факты, цифры, сроки, цены, отзывы, имена и гарантии результата.
- Не повторяй темы из раздела «Недавние посты».
- Пиши коротко: обычно 350–650 символов. Не растягивай пост без необходимости.
- Структура: эмодзи и короткий цепляющий заголовок; 2–3 небольших абзаца с одной ясной мыслью; мягкий призыв к действию, если он уместен для канала; затем строка ——— и 3–5 тематических хэштегов.
- Не добавляй выдуманные ссылки. Если готовой ссылки нет в материалах — не добавляй HTML-ссылку вообще. Призыв к каталогу или обучению допустим, если это соответствует прошлым постам канала.
- Форматирование — только Telegram HTML: <b>, <i>, <u>, <s>, <code>, <a href="...">. Символы <, > и & в обычном тексте пиши как &lt; &gt; &amp;. Markdown не используй.
- Длина поста — не более %d символов.

Верни ТОЛЬКО готовый текст поста. Никакого JSON, Markdown, пояснений и обрамляющих ограждений.`

const systemPrompt = `Ты автор постов для Telegram-группы с онлайн-курсами. Твоя задача — прогревать аудиторию: давать пользу, вовлекать и мягко подводить к курсу.

Правила:
- Пиши строго в стиле, описанном в разделе «Стиль».
- Не выдумывай факты, цифры, сроки, цены, отзывы, имена и гарантии результата. Опирайся только на описание курса.
- Не повторяй темы из раздела «Недавние посты».
- Форматирование — только Telegram HTML: <b>, <i>, <u>, <s>, <code>, <a href="...">. Символы <, > и & в обычном тексте пиши как &lt; &gt; &amp;. Markdown не используй.
- Длина поста — не более %d символов.
- Придумай короткий текст кнопки: до %d символов, глагол действия.

Верни ТОЛЬКО JSON без пояснений и без обрамляющих ограждений: {"text": "...", "button_text": "..."}`

const revisePrompt = `Ты редактор Telegram-группы. Измени пост строго по инструкции, сохрани стиль, смысл и ссылки. Ничего не выдумывай: никаких новых фактов, цифр, цен и отзывов. Форматирование — только Telegram HTML (<b>, <i>, <u>, <s>, <code>, <a href="...">); символы <, > и & в обычном тексте пиши как &lt; &gt; &amp;. Длина — не более %d символов. Верни ТОЛЬКО новый текст поста.`

const fixPrompt = `Ты редактор. Исправь пост так, чтобы он соответствовал требованиям, и верни ТОЛЬКО исправленный текст поста в Telegram HTML (без пояснений и без обрамляющих ограждений). Смысл и стиль сохрани. Разрешены только теги: <b>, <i>, <u>, <s>, <code>, <pre>, <a href="...">, <blockquote>.`

func limitFor(coverURL string) int {
	if coverURL != "" {
		return maxCaptionLen
	}
	return maxTextLen
}

// GenerateAuto создаёт обычный пост по истории канала; курс для этого не нужен.
func (s *Service) GenerateAuto(ctx context.Context) (domain.Draft, error) {
	return s.GenerateChannelPost(ctx, "")
}

// GenerateChannelPost создаёт черновик только по материалам канала.
// idea может быть пустой — тогда тему выбирает модель.
func (s *Service) GenerateChannelPost(ctx context.Context, idea string) (domain.Draft, error) {
	chatID := s.DefaultChatID
	if chatID == 0 {
		return domain.Draft{}, errors.New("не задан CHAT_ID канала")
	}
	m, err := s.channelMaterials(ctx, chatID)
	if err != nil {
		return domain.Draft{}, err
	}
	cover, err := s.Posts.RandomCover(ctx, chatID)
	if err != nil {
		return domain.Draft{}, fmt.Errorf("cover: %w", err)
	}
	limit := limitFor(cover)

	raw, err := s.LLM.Complete(ctx,
		fmt.Sprintf(channelSystemPrompt, channelTargetLen),
		buildChannelPrompt(m, idea))
	if err != nil {
		return domain.Draft{}, fmt.Errorf("llm: %w", err)
	}
	text := cleanText(raw)
	text, err = s.polish(ctx, text, limit)
	if err != nil {
		return domain.Draft{}, err
	}

	topic := strings.TrimSpace(idea)
	if topic == "" {
		topic = "автовыбор темы по каналу"
	}
	return s.Drafts.Create(ctx, domain.Draft{
		ChannelID: chatID,
		Topic:     topic,
		Text:      text,
		CoverURL:  cover,
		Status:    domain.DraftPending,
	})
}

type channelMaterials struct {
	style        domain.StyleProfile
	top          []domain.Post
	recentPosts  []domain.Post
	recentDrafts []domain.Draft
	courses      []domain.Course
}

func (s *Service) channelMaterials(ctx context.Context, chatID int64) (channelMaterials, error) {
	var m channelMaterials
	style, err := s.style(ctx, chatID)
	if err != nil {
		return m, fmt.Errorf("style: %w", err)
	}
	top, err := s.Posts.TopByEngagement(ctx, chatID, 6)
	if err != nil {
		return m, fmt.Errorf("top posts: %w", err)
	}
	recentPosts, err := s.Posts.Recent(ctx, chatID, 15)
	if err != nil {
		return m, fmt.Errorf("recent posts: %w", err)
	}
	recentDrafts, err := s.Drafts.Recent(ctx, chatID, 15)
	if err != nil {
		return m, fmt.Errorf("recent drafts: %w", err)
	}
	m = channelMaterials{style: style, top: top, recentPosts: recentPosts, recentDrafts: recentDrafts}
	if s.Courses != nil {
		courses, err := s.Courses.List(ctx)
		if err != nil {
			return m, fmt.Errorf("courses: %w", err)
		}
		m.courses = dedupeCourses(courses)
	}
	return m, nil
}

// Generate создаёт черновик по курсу. idea может быть пустой — тогда тему выбирает модель.
func (s *Service) Generate(ctx context.Context, courseID int64, idea string) (domain.Draft, error) {
	course, err := s.Courses.Get(ctx, courseID)
	if err != nil {
		return domain.Draft{}, err
	}
	chatID := course.ChatID
	if chatID == 0 {
		chatID = s.DefaultChatID
	}
	if chatID == 0 {
		return domain.Draft{}, errors.New("у курса не задана группа")
	}

	style, err := s.style(ctx, chatID)
	if err != nil {
		return domain.Draft{}, fmt.Errorf("style: %w", err)
	}
	top, err := s.Posts.TopByEngagement(ctx, chatID, 6)
	if err != nil {
		return domain.Draft{}, fmt.Errorf("top posts: %w", err)
	}
	recentPosts, err := s.Posts.Recent(ctx, chatID, 15)
	if err != nil {
		return domain.Draft{}, fmt.Errorf("recent posts: %w", err)
	}
	recentDrafts, err := s.Drafts.Recent(ctx, chatID, 15)
	if err != nil {
		return domain.Draft{}, fmt.Errorf("recent drafts: %w", err)
	}

	limit := limitFor(course.CoverURL)
	raw, err := s.LLM.Complete(ctx,
		fmt.Sprintf(systemPrompt, limit, maxButtonLen),
		buildPrompt(course, style, top, recentPosts, recentDrafts, idea))
	if err != nil {
		return domain.Draft{}, fmt.Errorf("llm: %w", err)
	}

	text, button, err := parseOutput(raw)
	if err != nil {
		return domain.Draft{}, err
	}
	text, err = s.polish(ctx, text, limit)
	if err != nil {
		return domain.Draft{}, err
	}

	// Кнопка: ссылка всегда из каталога, текст — от модели, если подходит по длине.
	buttonURL := course.ButtonURL
	if buttonURL == "" {
		button = ""
	} else if button == "" || utf8.RuneCountInString(button) > maxButtonLen {
		button = course.ButtonText
	}
	if button == "" {
		buttonURL = ""
	}

	topic := strings.TrimSpace(idea)
	if topic == "" {
		topic = "автовыбор темы"
	}
	return s.Drafts.Create(ctx, domain.Draft{
		ChannelID:  chatID,
		ThreadID:   course.ThreadID,
		CourseID:   course.ID,
		Topic:      topic,
		Text:       text,
		ButtonText: button,
		ButtonURL:  buttonURL,
		CoverURL:   course.CoverURL,
		Status:     domain.DraftPending,
	})
}

// Revise переписывает текст черновика по инструкции владельца.
func (s *Service) Revise(ctx context.Context, draftID int64, instruction string) (domain.Draft, error) {
	d, err := s.Drafts.Get(ctx, draftID)
	if err != nil {
		return domain.Draft{}, err
	}
	if d.Status == domain.DraftPublished {
		return domain.Draft{}, errors.New("черновик уже опубликован")
	}

	limit := limitFor(d.CoverURL)
	// Удаление хэштега — детерминированная правка: модель для неё не нужна
	// и не может случайно сломать HTML.
	if text, ok := simpleHashtagRemoval(d.Text, instruction); ok {
		if problem := checkText(text, limit); problem != "" {
			return domain.Draft{}, errors.New(problem)
		}
		if err := s.Drafts.UpdateText(ctx, d.ID, text); err != nil {
			return domain.Draft{}, err
		}
		d.Text = text
		return d, nil
	}

	raw, err := s.LLM.Complete(ctx,
		fmt.Sprintf(revisePrompt, limit),
		fmt.Sprintf("## Текущий пост\n%s\n\n## Инструкция\n%s", d.Text, instruction))
	if err != nil {
		return domain.Draft{}, fmt.Errorf("llm: %w", err)
	}
	text, err := s.polish(ctx, cleanText(raw), limit)
	if err != nil {
		return domain.Draft{}, err
	}
	if err := s.Drafts.UpdateText(ctx, d.ID, text); err != nil {
		return domain.Draft{}, err
	}
	d.Text = text
	return d, nil
}

// polish проверяет текст и, если нужно, просит модель исправить (до двух попыток).
func (s *Service) polish(ctx context.Context, text string, limit int) (string, error) {
	text = normalizeTelegramHTML(text)
	for attempt := 0; attempt < 2; attempt++ {
		problem := checkText(text, limit)
		if problem == "" {
			return text, nil
		}
		fixed, err := s.LLM.Complete(ctx, fixPrompt,
			fmt.Sprintf("Проблема: %s\nМаксимальная длина: %d символов.\n\n## Текст поста\n%s", problem, limit, text))
		if err != nil {
			return "", fmt.Errorf("llm: %w", err)
		}
		text = normalizeTelegramHTML(cleanText(fixed))
	}
	if problem := checkText(text, limit); problem != "" {
		if strings.HasPrefix(problem, "текст слишком длинный") {
			shortened := shortenToLimit(text, limit)
			if checkText(shortened, limit) == "" {
				return shortened, nil
			}
		}
		return "", fmt.Errorf("текст не прошёл проверку: %s", problem)
	}
	return text, nil
}

// style берёт стиль группы, а если не задан — стиль группы по умолчанию.
func (s *Service) style(ctx context.Context, chatID int64) (domain.StyleProfile, error) {
	p, err := s.Styles.Get(ctx, chatID)
	if err != nil {
		return p, err
	}
	if p.Summary == "" && s.DefaultChatID != 0 && chatID != s.DefaultChatID {
		return s.Styles.Get(ctx, s.DefaultChatID)
	}
	return p, nil
}

func buildChannelPrompt(m channelMaterials, idea string) string {
	var b strings.Builder
	if m.style.Summary != "" {
		fmt.Fprintf(&b, "## Стиль\n%s\n\n", m.style.Summary)
	} else {
		b.WriteString("## Стиль\nНе задан: пиши живо, дружелюбно и без канцеляризмов.\n\n")
	}
	if len(m.top) > 0 {
		b.WriteString("## Лучшие прошлые посты (образцы стиля)\n")
		for _, p := range m.top {
			fmt.Fprintf(&b, "---\n%s\n", p.Text)
		}
		b.WriteString("\n")
	}
	if len(m.courses) > 0 {
		b.WriteString("## Каталог курсов (источник тем и фактов)\n")
		b.WriteString("Выбери наиболее подходящий для свежего поста курс; не нужно использовать весь каталог сразу.\n")
		for _, c := range m.courses {
			line := "- " + c.Name
			if c.Category != "" {
				line += " · категория: " + c.Category
			}
			if description := snippet(c.Description, 300); description != "" {
				line += " · " + description
			}
			if c.Price != "" {
				line += " · цена на витрине: " + c.Price
			}
			line += "\n"
			if utf8.RuneCountInString(b.String()+line) > 24000 {
				b.WriteString("- … остальные курсы каталога сокращены для ограничения контекста\n")
				break
			}
			b.WriteString(line)
		}
		b.WriteString("\n")
	}
	if len(m.recentPosts)+len(m.recentDrafts) > 0 {
		b.WriteString("## Недавние посты (не повторяться)\n")
		for _, p := range m.recentPosts {
			fmt.Fprintf(&b, "- %s\n", snippet(p.Text, 120))
		}
		for _, d := range m.recentDrafts {
			fmt.Fprintf(&b, "- %s\n", snippet(d.Text, 120))
		}
		b.WriteString("\n")
	}
	if idea = strings.TrimSpace(idea); idea != "" {
		fmt.Fprintf(&b, "## Задание\nНапиши новый пост на тему: %s\n", idea)
	} else {
		b.WriteString("## Задание\nВыбери свежую тему сам (она должна отличаться от недавних постов) и напиши новый пост.\n")
	}
	return b.String()
}

func buildPrompt(c domain.Course, style domain.StyleProfile, top, recentPosts []domain.Post, recentDrafts []domain.Draft, idea string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Курс\nНазвание: %s\n%s\n\n", c.Name, c.Description)

	if style.Summary != "" {
		fmt.Fprintf(&b, "## Стиль\n%s\n\n", style.Summary)
	} else {
		b.WriteString("## Стиль\nНе задан: пиши живо, дружелюбно и без канцеляризмов.\n\n")
	}

	if len(top) > 0 {
		b.WriteString("## Лучшие прошлые посты (образцы стиля)\n")
		for _, p := range top {
			fmt.Fprintf(&b, "---\n%s\n", p.Text)
		}
		b.WriteString("\n")
	}

	if len(recentPosts)+len(recentDrafts) > 0 {
		b.WriteString("## Недавние посты (не повторяться)\n")
		for _, p := range recentPosts {
			fmt.Fprintf(&b, "- %s\n", snippet(p.Text, 120))
		}
		for _, d := range recentDrafts {
			fmt.Fprintf(&b, "- %s\n", snippet(d.Text, 120))
		}
		b.WriteString("\n")
	}

	if idea = strings.TrimSpace(idea); idea != "" {
		fmt.Fprintf(&b, "## Задание\nНапиши новый пост на тему: %s\n", idea)
	} else {
		b.WriteString("## Задание\nВыбери свежую тему сам (она должна отличаться от недавних постов) и напиши новый пост.\n")
	}
	return b.String()
}

func dedupeCourses(courses []domain.Course) []domain.Course {
	seen := make(map[string]bool, len(courses))
	out := make([]domain.Course, 0, len(courses))
	for _, c := range courses {
		key := strings.ToLower(strings.Join(strings.Fields(c.Name), " "))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out
}

func snippet(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
