package catalog

import (
	"strings"
	"testing"
)

func TestHashtagsByMeaning(t *testing.T) {
	tests := []struct {
		name    string
		product Product
		want    string
	}{
		{
			name:    "yoga",
			product: Product{Name: "[Fitstars] Парная йога", Category: "Йога", Paragraphs: []string{"Шесть тренировок для пары"}},
			want:    "#тренировки #йога",
		},
		{
			name:    "bread",
			product: Product{Name: "Мини Чабатта", Category: "Кулинария", Paragraphs: []string{"Ржаной пшеничный хлеб"}},
			want:    "#кулинария #выпечка",
		},
		{
			name:    "buffet menu",
			product: Product{Name: "Фуршетное меню 1.0 + 2.0", Category: "Кулинария"},
			want:    "#кулинария #меню",
		},
		{
			name:    "ai",
			product: Product{Name: "[AI.Цех] Внедрите AI-агентов", Category: "Нейросети"},
			want:    "#нейросети",
		},
		{
			name:    "programming",
			product: Product{Name: "Unity-разработчик", Category: "Администрирование и программирование"},
			want:    "#программирование",
		},
		{
			name:    "psychology",
			product: Product{Name: "Финансовые блоки", Category: "Психология", Paragraphs: []string{"Работа с убеждениями"}},
			want:    "#психология",
		},
		{
			name:    "tarot",
			product: Product{Name: "Таро для начинающих", Category: "Эзотерика"},
			want:    "#эзотерика #таро",
		},
		{
			name:    "animals outside main categories",
			product: Product{Name: "Уход за животными", Category: "Другое"},
			want:    "#животные",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Hashtags(tt.product); got != tt.want {
				t.Fatalf("Hashtags() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHashtagsShortTokensDoNotFalseMatch(t *testing.T) {
	p := Product{Name: "Поддержка приложения", Category: "Другое", Paragraphs: []string{"Никаких отдельных меток"}}
	if got := Hashtags(p); strings.Contains(got, "#ПП") || strings.Contains(got, "#IT") || strings.Contains(got, "#AI") {
		t.Fatalf("short token false match: %q", got)
	}
}

func TestHashtagsNeverMoreThanTwo(t *testing.T) {
	p := Product{Name: "Психология отношений", Category: "Психология", Paragraphs: []string{"Границы, самооценка, сепарация, коучинг, медитации, мотивация и энергия"}}
	if got := len(strings.Fields(Hashtags(p))); got > 2 {
		t.Fatalf("too many hashtags: %d", got)
	}
}
