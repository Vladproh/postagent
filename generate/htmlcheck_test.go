package generate

import (
	"context"
	"strings"
	"testing"
)

func TestParseOutputNormalizesBreakTags(t *testing.T) {
	text, _, err := parseOutput(`{"text":"Первая строка<br>Вторая строка<br />Третья</br>","button_text":""}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(text), "br") {
		t.Fatalf("break tag remained: %q", text)
	}
	if text != "Первая строка\nВторая строка\nТретья" {
		t.Fatalf("unexpected text: %q", text)
	}
	if problem := checkText(text, 1000); problem != "" {
		t.Fatalf("normalized text failed validation: %s", problem)
	}
}

func TestNormalizeTelegramHTMLKeepsSupportedTags(t *testing.T) {
	text := normalizeTelegramHTML("<b>Жирный</b><br>новая строка")
	if text != "<b>Жирный</b>\nновая строка" {
		t.Fatalf("unexpected text: %q", text)
	}
}

func TestNormalizeTelegramHTMLDropsInvalidLinks(t *testing.T) {
	input := `Текст <a href="link_to_course">подробнее</a> и <a href="https://example.com">настоящий сайт</a>.`
	got := normalizeTelegramHTML(input)
	if strings.Contains(got, "link_to_course") || strings.Contains(got, "<a href=\"link_to_course\"") {
		t.Fatalf("invalid link remained: %q", got)
	}
	if !strings.Contains(got, `<a href="https://example.com">настоящий сайт</a>`) {
		t.Fatalf("valid link was removed: %q", got)
	}
	if problem := checkText(got, 500); problem != "" {
		t.Fatalf("normalized text invalid: %s", problem)
	}
}

func TestShortenToLimitAlwaysProducesValidShortText(t *testing.T) {
	long := "<b>Заголовок</b>\n" + strings.Repeat("Длинное предложение с русским текстом. ", 20) + "Символы & < > тоже проверяем."
	got := shortenToLimit(long, 120)
	if n := len([]rune(got)); n > 120 {
		t.Fatalf("shortened length = %d", n)
	}
	if problem := checkText(got, 120); problem != "" {
		t.Fatalf("shortened text invalid: %s; text=%q", problem, got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("missing ellipsis: %q", got)
	}
}

func TestPolishFallsBackToDeterministicShortening(t *testing.T) {
	long := strings.Repeat("Очень длинный пост, который модель не хочет сокращать. ", 10)
	llm := &fakeLLM{responses: []string{long, long}}
	service := &Service{LLM: llm}
	got, err := service.polish(context.Background(), long, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(got)) > 100 || checkText(got, 100) != "" {
		t.Fatalf("invalid shortened post: %q", got)
	}
}
