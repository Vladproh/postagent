package bot

import (
	"strings"
	"testing"
)

func TestNormalizePriceInput(t *testing.T) {
	valid := map[string]string{
		"299":          "299 рублей",
		"299 ₽":        "299 рублей",
		"299,50 руб.":  "299,50 рублей",
		"1 299 рублей": "1299 рублей",
		"49.99":        "49.99 рублей",
	}
	for input, want := range valid {
		got, err := normalizePriceInput(input)
		if err != nil || got != want {
			t.Errorf("normalizePriceInput(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "0", "-10", "abc", "10,123", "100000000"} {
		if _, err := normalizePriceInput(input); err == nil {
			t.Errorf("normalizePriceInput(%q) should fail", input)
		}
	}
}

func TestReplaceMaterialPrice(t *testing.T) {
	input := "<b>Курс\nЦена за материал — 40 рублей</b>\n\n<i>Описание</i>"
	got, err := replaceMaterialPrice(input, "299 рублей")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Цена за материал — 299 рублей</b>") || strings.Contains(got, "40 рублей") {
		t.Fatalf("price was not replaced: %s", got)
	}
	if _, err := replaceMaterialPrice("без цены", "299 рублей"); err == nil {
		t.Fatal("expected missing price error")
	}
}
