package generate

import (
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	tagRe     = regexp.MustCompile(`<(/?)([a-zA-Z][a-zA-Z0-9-]*)([^<>]*)>`)
	brRe      = regexp.MustCompile(`(?i)</?br\s*/?>`)
	anchorRe  = regexp.MustCompile(`(?is)<a\b[^>]*>(.*?)</a>`)
	hrefRe    = regexp.MustCompile(`(?i)href\s*=\s*["']([^"']*)["']`)
	hashtagRe = regexp.MustCompile(`#[\p{L}\p{N}_]+`)
	entityRe  = regexp.MustCompile(`&(?:amp|lt|gt|quot|#[0-9]+|#x[0-9a-fA-F]+);`)
	allowed   = map[string]bool{
		"b": true, "strong": true, "i": true, "em": true, "u": true, "ins": true,
		"s": true, "strike": true, "del": true, "a": true, "code": true, "pre": true,
		"blockquote": true, "tg-spoiler": true, "tg-emoji": true,
	}
)

// checkText проверяет пост на длину и корректность Telegram HTML.
// Возвращает описание проблемы или "" если всё в порядке.
func checkText(text string, limit int) string {
	if strings.TrimSpace(text) == "" {
		return "пустой текст"
	}
	if n := utf8.RuneCountInString(text); n > limit {
		return fmt.Sprintf("текст слишком длинный: %d символов, максимум %d", n, limit)
	}

	var stack []string
	var plain strings.Builder
	last := 0
	for _, m := range tagRe.FindAllStringSubmatchIndex(text, -1) {
		plain.WriteString(text[last:m[0]])
		last = m[1]
		closing := text[m[2]:m[3]] == "/"
		name := strings.ToLower(text[m[4]:m[5]])
		if !allowed[name] {
			return fmt.Sprintf("тег <%s> не поддерживается Telegram", name)
		}
		if closing {
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return fmt.Sprintf("неправильно закрыт тег </%s>", name)
			}
			stack = stack[:len(stack)-1]
		} else {
			stack = append(stack, name)
		}
	}
	plain.WriteString(text[last:])

	if len(stack) > 0 {
		return fmt.Sprintf("не закрыт тег <%s>", stack[len(stack)-1])
	}
	p := plain.String()
	if strings.ContainsAny(p, "<>") {
		return "в обычном тексте есть символы < или >, их нужно писать как &lt; и &gt;"
	}
	if strings.Contains(entityRe.ReplaceAllString(p, ""), "&") {
		return "символ & в обычном тексте нужно писать как &amp;"
	}
	return ""
}

type modelOut struct {
	Text       string `json:"text"`
	ButtonText string `json:"button_text"`
}

// parseOutput разбирает ответ модели: JSON {"text","button_text"} или, как запасной вариант, просто текст.
func parseOutput(raw string) (text, button string, err error) {
	raw = strings.TrimSpace(raw)
	i, j := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	if i >= 0 && j > i {
		var o modelOut
		if jerr := json.Unmarshal([]byte(raw[i:j+1]), &o); jerr == nil && strings.TrimSpace(o.Text) != "" {
			return normalizeTelegramHTML(o.Text), strings.TrimSpace(o.ButtonText), nil
		}
		if strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "```") {
			return "", "", errors.New("не удалось разобрать ответ модели, попробуйте ещё раз")
		}
	}
	return normalizeTelegramHTML(cleanText(raw)), "", nil
}

// Telegram не поддерживает <br>: заменяем его на обычный перенос строки.
func normalizeTelegramHTML(s string) string {
	s = brRe.ReplaceAllString(s, "\n")
	// Удаляем только ссылки с заведомо неверным/выдуманным URL,
	// сохраняя их текст. Настоящие http(s)/tg ссылки остаются нетронутыми.
	s = anchorRe.ReplaceAllStringFunc(s, func(anchor string) string {
		parts := anchorRe.FindStringSubmatch(anchor)
		href := hrefRe.FindStringSubmatch(anchor)
		if len(href) == 2 {
			href[1] = stdhtml.UnescapeString(href[1])
			if strings.HasPrefix(href[1], "https://") || strings.HasPrefix(href[1], "http://") || strings.HasPrefix(href[1], "tg://") {
				return anchor
			}
		}
		if len(parts) == 2 {
			return parts[1]
		}
		return ""
	})
	return closeUnclosedTags(strings.TrimSpace(s))
}

// closeUnclosedTags закрывает только действительно незакрытые теги.
// При неправильном порядке закрытия оставляет текст для обычной проверки.
func closeUnclosedTags(text string) string {
	var stack []string
	for _, m := range tagRe.FindAllStringSubmatchIndex(text, -1) {
		closing := text[m[2]:m[3]] == "/"
		name := strings.ToLower(text[m[4]:m[5]])
		if closing {
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return text
			}
			stack = stack[:len(stack)-1]
		} else {
			stack = append(stack, name)
		}
	}
	for i := len(stack) - 1; i >= 0; i-- {
		text += "</" + stack[i] + ">"
	}
	return text
}

// simpleHashtagRemoval выполняет локальную правку без обращения к модели.
func simpleHashtagRemoval(text, instruction string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(instruction))
	if strings.Contains(lower, "не убирай") || strings.Contains(lower, "не удаляй") || strings.Contains(lower, "оставь") {
		return text, false
	}
	verbs := []string{"убери", "удали", "удалить", "убрать", "сними", "выкини"}
	hasVerb := false
	for _, verb := range verbs {
		if strings.Contains(lower, verb) {
			hasVerb = true
			break
		}
	}
	if !hasVerb || (!strings.Contains(lower, "хеш") && !strings.Contains(lower, "хэш") && !strings.Contains(lower, "тег")) {
		return text, false
	}

	changed := false
	for _, tag := range hashtagRe.FindAllString(text, -1) {
		bare := strings.ToLower(strings.TrimPrefix(tag, "#"))
		if !strings.Contains(lower, bare) {
			continue
		}
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(tag) + `[ \t]*`)
		text = re.ReplaceAllString(text, "")
		changed = true
	}
	if !changed {
		return text, false
	}
	return strings.TrimSpace(text), true
}

// shortenToLimit — последний страховочный вариант при упрямой модели.
// Снимает разметку, экранирует текст и режет по границе слова или предложения.
func shortenToLimit(text string, limit int) string {
	plain := stdhtml.UnescapeString(tagRe.ReplaceAllString(text, ""))
	plain = strings.TrimSpace(plain)
	if limit < 2 {
		return ""
	}

	var b strings.Builder
	length := 0
	lastBreak := -1
	lastBreakLength := 0
	for _, r := range plain {
		escaped := stdhtml.EscapeString(string(r))
		escapedLen := utf8.RuneCountInString(escaped)
		if length+escapedLen+1 > limit { // один символ резервируем под многоточие
			break
		}
		b.WriteString(escaped)
		length += escapedLen
		if unicode.IsSpace(r) || strings.ContainsRune(".!?", r) {
			lastBreak = b.Len()
			lastBreakLength = length
		}
	}
	result := b.String()
	if lastBreak > 0 && lastBreakLength >= limit/2 {
		result = result[:lastBreak]
	}
	return strings.TrimSpace(result) + "…"
}

// cleanText убирает обрамляющие ``` и пробелы.
func cleanText(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```")
		if nl := strings.Index(s, "\n"); nl >= 0 {
			s = s[nl+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	return strings.TrimSpace(s)
}
