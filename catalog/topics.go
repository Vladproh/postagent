package catalog

import (
	"strings"

	"postagent/domain"
)

// Список разделов — данные конкретного канала, а не логика: под новый проект
// замените slugs, названия и ключевые слова под темы клиента (см. README).
// ThreadID здесь не задаётся: темы привязываются командой /bind в форуме
// или через seed.sql — у каждого канала свои номера тем.
type TopicDefinition struct {
	Slug     string
	Title    string
	ThreadID int64 // 0 — тему нужно один раз привязать командой /bind в форуме
	Keywords []string
}

var TopicDefinitions = []TopicDefinition{
	{Slug: "culinary", Title: "Кулинария и кондитерское искусство", Keywords: []string{"кулинар", "кондитер", "выпечк", "десерт", "торт", "печенье", "кекс", "рецепт", "хлеб", "меню", "питание"}},
	{Slug: "sport", Title: "Спорт и здоровье", Keywords: []string{"спорт", "тренировк", "йог", "пилатес", "растяжк", "позвоночник", "поясниц", "пресс", "ягодиц", "таз", "стопы", "биомеханик", "биохакинг", "здоровье", "массаж", "витамин", "отёк", "отек", "похуд", "зарядк"}},
	{Slug: "creativity", Title: "Творчество и хобби", Keywords: []string{"хобби", "рисован", "музык", "игр", "автомото", "танц", "английск", "свеч", "шить", "дизайн", "строительств", "путешеств", "живопис", "рукодел", "декор", "творчеств", "флористик", "валяние", "вязание", "бисер", "брошь", "лепка"}},
	{Slug: "it", Title: "IT и программирование", Keywords: []string{"программирован", "нейросет", "1с", "сайт", "презентац", "таблиц", "python", "разработк", "данны", "ит ", "it "}},
	{Slug: "smm", Title: "SMM и Интернет-маркетинг", Keywords: []string{"smm", "маркетинг", "реклам", "аналитик", "запуск", "продвижение", "копирайтинг", "сторителлинг", "инстаграм", "сторис", "facebook", "тикток", "youtube", "reels", "вконтакте", "telegram", "хештег", "блог", "таргет", "социальн"}},
	{Slug: "growth", Title: "Личностный рост и саморазвитие", Keywords: []string{"психолог", "отношени", "секс", "стресс", " мак ", "коучинг", "эмоци", "энергия", "мотивация", "саморазвит", "личностн", "привычк", "тайм", "целеполаган"}},
	{Slug: "kids", Title: "Дети: развитие, воспитание, здоровье", Keywords: []string{"дет", "воспитан", "здоровьеребенка", "беременн", "роды", "прикорм", "счёт", "логопед", "родител"}},
	{Slug: "beauty", Title: "Красота и стиль", Keywords: []string{"маникюр", "стиль", "фейсфитнес", "пластик", "мода", "макияж", "красот", "уход", "имидж", "гардероб", "ногти", "шугаринг"}},
	{Slug: "finance", Title: "Инвестиции и финансы", Keywords: []string{"деньг", "инвест", "недвижим", "трейдинг", "криптовалют", "трудоустройств", "бизнес", "финанс", "бухгалтер", "форекс", "бюджет", "капитал"}},
	{Slug: "esoteric", Title: "Эзотерика и духовные практики", Keywords: []string{"эзотерик", "астролог", "таро", "шаман", "рэйки", "нумеролог", "отливк", "матрица", "магия", "гипноз", "медитац", "осознанн"}},
	{Slug: "photo", Title: "Фотографии и видеомонтаж", Keywords: []string{"фотограф", "видео", "photoshop", "монтаж", "lightroom", "фото", "композиц"}},
	{Slug: "china", Title: "Китай: бизнес и покупки", Keywords: []string{"wildberries", "маркетплейс", "ozon", "taobao", "инфографик", "авито", "китай", "кита", "wb", "озон"}},
}

func TopicDefinitionBySlug(slug string) (TopicDefinition, bool) {
	for _, def := range TopicDefinitions {
		if def.Slug == slug {
			return def, true
		}
	}
	return TopicDefinition{}, false
}

// DetectTopic определяет раздел по категории витрины, затем по названию курса.
func DetectTopic(course domain.Course) string {
	if slug := detectByText(course.Category); slug != "" {
		return slug
	}
	return detectByText(course.Name)
}

func detectByText(text string) string {
	text = " " + strings.ToLower(strings.TrimSpace(text)) + " "
	for _, def := range TopicDefinitions {
		for _, keyword := range def.Keywords {
			if strings.Contains(text, keyword) {
				return def.Slug
			}
		}
	}
	return ""
}
