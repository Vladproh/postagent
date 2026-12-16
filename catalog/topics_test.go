package catalog

import (
	"testing"

	"postagent/domain"
)

func TestDetectTopic(t *testing.T) {
	tests := []struct {
		category string
		name     string
		want     string
	}{
		{category: "Кондитерские изделия", want: "culinary"},
		{category: "Йога", want: "sport"},
		{category: "Программирование", want: "it"},
		{category: "Психология", want: "growth"},
		{category: "Красота", want: "beauty"},
		{category: "Бизнес", want: "finance"},
		{category: "Эзотерика", want: "esoteric"},
		{category: "Фото", want: "photo"},
		{category: "Другое", name: "Как продавать на Wildberries", want: "china"},
		{category: "Другое", name: "Монтаж видео в Premiere", want: "photo"},
		{category: "Другое", name: "Курс для родителей", want: "kids"},
		{category: "Другое", name: "Просто интересный курс", want: ""},
	}
	for _, tt := range tests {
		got := DetectTopic(domain.Course{Category: tt.category, Name: tt.name})
		if got != tt.want {
			t.Errorf("DetectTopic(%q, %q) = %q, want %q", tt.category, tt.name, got, tt.want)
		}
	}
}
