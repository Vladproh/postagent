package generate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"

	"postagent/domain"
)

const (
	maxPageBytes = 2 << 20 // 2 МБ достаточно для текста лендинга
	maxPageRunes = 14000
)

type analysisOutput struct {
	Description string   `json:"description"`
	Names       []string `json:"names"`
}

// AnalyzeCourse читает публичную страницу курса и создаёт фактическое описание
// и первый набор названий. Ссылку в ответ не отдаём модели: она остаётся в Course.ButtonURL.
func (s *Service) AnalyzeCourse(ctx context.Context, courseURL string) (domain.CourseAnalysis, error) {
	text, err := fetchCoursePage(ctx, courseURL)
	if err != nil {
		return domain.CourseAnalysis{}, err
	}
	if utf8.RuneCountInString(text) < 100 {
		return domain.CourseAnalysis{}, errors.New("на странице слишком мало текста: возможно, она требует входа или строится через JavaScript")
	}

	system := `Ты помогаешь завести карточку онлайн-курса. Проанализируй только текст страницы, ничего не выдумывай.
Верни ТОЛЬКО JSON без пояснений и ограждений:
{"description":"фактическое описание курса на русском: для кого, чему учит, что входит, до 1000 символов","names":["5 коротких и понятных вариантов названия курса на русском"]}
Не добавляй цены, скидки, гарантии, отзывы и другие факты, которых нет на странице.`
	raw, err := s.LLM.Complete(ctx, system, fmt.Sprintf("Ссылка: %s\n\nТекст страницы:\n%s", courseURL, text))
	if err != nil {
		return domain.CourseAnalysis{}, fmt.Errorf("анализ курса: %w", err)
	}
	var out analysisOutput
	if err := decodeModelJSON(raw, &out); err != nil {
		return domain.CourseAnalysis{}, fmt.Errorf("анализ курса: %w", err)
	}
	out.Description = strings.TrimSpace(out.Description)
	if utf8.RuneCountInString(out.Description) < 10 {
		// Небольшие модели иногда возвращают только названия. Текст страницы —
		// надёжный запасной вариант: он по крайней мере не содержит выдуманных фактов.
		out.Description = text
	}
	return domain.CourseAnalysis{
		Description: truncateRunes(out.Description, 1500),
		Names:       normalizeNames(out.Names, nil),
	}, nil
}

// SuggestCourseNames предлагает пять новых названий по уже готовому описанию.
func (s *Service) SuggestCourseNames(ctx context.Context, description string, exclude []string) ([]string, error) {
	system := `Ты придумываешь названия онлайн-курсов на русском языке. Опирайся только на описание, не выдумывай факты.
Верни ТОЛЬКО JSON без пояснений и ограждений: {"names":["ровно 5 коротких и понятных вариантов"]}
Названия должны различаться по формулировке и не повторять исключённые варианты.`
	user := "Описание курса:\n" + description
	if len(exclude) > 0 {
		user += "\n\nНе предлагай эти названия:\n- " + strings.Join(exclude, "\n- ")
	}
	raw, err := s.LLM.Complete(ctx, system, user)
	if err != nil {
		return nil, fmt.Errorf("предложение названий: %w", err)
	}
	var out analysisOutput
	if err := decodeModelJSON(raw, &out); err != nil {
		return nil, fmt.Errorf("предложение названий: %w", err)
	}
	names := normalizeNames(out.Names, exclude)
	if len(names) == 0 {
		return nil, errors.New("модель не предложила новые названия, попробуйте ещё раз")
	}
	return names, nil
}

func fetchCoursePage(ctx context.Context, rawURL string) (string, error) {
	client := &http.Client{
		Timeout: 25 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("слишком много перенаправлений")
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; CourseAssistant/1.0)")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("открытие страницы: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("страница курса ответила HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxPageBytes {
		return "", errors.New("страница курса слишком большая")
	}
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return "", fmt.Errorf("чтение HTML: %w", err)
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "svg", "template":
				return
			}
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	return truncateRunes(strings.Join(strings.Fields(b.String()), " "), maxPageRunes), nil
}

func decodeModelJSON(raw string, out any) error {
	raw = cleanText(raw)
	i, j := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	if i < 0 || j <= i {
		return errors.New("модель вернула не JSON")
	}
	if err := json.Unmarshal([]byte(raw[i:j+1]), out); err != nil {
		return fmt.Errorf("некорректный JSON: %w", err)
	}
	return nil
}

func normalizeNames(names, exclude []string) []string {
	excluded := make(map[string]bool, len(exclude))
	for _, name := range exclude {
		excluded[strings.ToLower(strings.TrimSpace(name))] = true
	}
	seen := make(map[string]bool)
	out := make([]string, 0, 5)
	for _, name := range names {
		name = strings.TrimSpace(strings.Trim(name, "\"«»"))
		if name == "" {
			continue
		}
		name = truncateRunes(name, 80)
		key := strings.ToLower(name)
		if seen[key] || excluded[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
		if len(out) == 5 {
			break
		}
	}
	return out
}

func truncateRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return strings.TrimSpace(string(r[:limit]))
}
