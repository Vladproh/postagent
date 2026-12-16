package catalog

import (
	"strings"
	"unicode"
)

type semanticTag struct {
	Tag     string
	Aliases []string
}

// Список соответствует хэштегам из закреплённых сообщений тем.
var topicSemanticTags = map[string][]semanticTag{
	"culinary": {
		{Tag: "питание"}, {Tag: "кулинария"}, {Tag: "кондитерка", Aliases: []string{"кондитер", "десерт", "торт", "печенье", "кекс", "бисквит"}},
		{Tag: "выпечка", Aliases: []string{"выпечк", "хлеб", "чабатта", "багет", "круассан", "булоч"}},
		{Tag: "зефир"}, {Tag: "куличи"}, {Tag: "кето"}, {Tag: "веган"},
		{Tag: "нутрициология", Aliases: []string{"нутрициолог", "нутриц"}}, {Tag: "меню"}, {Tag: "ПП", Aliases: []string{"пп", "правильное питание"}},
	},
	"growth": {
		{Tag: "психология"}, {Tag: "границы"}, {Tag: "сепарация"}, {Tag: "самооценка"},
		{Tag: "сексуальность"}, {Tag: "женственность"}, {Tag: "отношения", Aliases: []string{"отношен"}},
		{Tag: "знакомства"}, {Tag: "секс"}, {Tag: "предназначение"}, {Tag: "архетипы"},
		{Tag: "психосоматика"}, {Tag: "нейрографика"}, {Tag: "стресс"}, {Tag: "МАК", Aliases: []string{"мак"}},
		{Tag: "коучинг"}, {Tag: "медитации", Aliases: []string{"медитац"}}, {Tag: "мотивация"}, {Tag: "энергия"},
	},
	"kids": {
		{Tag: "дети"}, {Tag: "воспитание"}, {Tag: "беременность"}, {Tag: "роды"}, {Tag: "прикорм"},
		{Tag: "гв"}, {Tag: "сон"}, {Tag: "речь"}, {Tag: "логопедия"}, {Tag: "нейропсихология"},
		{Tag: "школа"}, {Tag: "почерк"},
	},
	"sport": {
		{Tag: "тренировки", Aliases: []string{"тренировк"}}, {Tag: "похудение", Aliases: []string{"похуд"}},
		{Tag: "зарядка"}, {Tag: "йога"}, {Tag: "пилатес"}, {Tag: "растяжка"}, {Tag: "осанка"},
		{Tag: "поясница"}, {Tag: "пресс"}, {Tag: "ягодицы"}, {Tag: "таз"}, {Tag: "стопы"}, {Tag: "биомеханика"},
		{Tag: "здоровье"}, {Tag: "волосы"}, {Tag: "кожа"}, {Tag: "зубы"}, {Tag: "витамины"}, {Tag: "анализы"},
		{Tag: "гормоны"}, {Tag: "ЖКТ", Aliases: []string{"жкт"}}, {Tag: "кишечник"}, {Tag: "массаж"}, {Tag: "отёки", Aliases: []string{"отёк", "отек"}},
		{Tag: "РПП", Aliases: []string{"рпп"}}, {Tag: "косметология"}, {Tag: "гомеопатия"},
	},
	"beauty": {
		{Tag: "макияж"}, {Tag: "маникюр"}, {Tag: "педикюр"}, {Tag: "стиль"}, {Tag: "прически"},
		{Tag: "стрижки"}, {Tag: "окрашивание"}, {Tag: "брови"}, {Tag: "татуаж"}, {Tag: "ресницы"},
		{Tag: "фейсфитнес"}, {Tag: "молодость"}, {Tag: "тейпы"}, {Tag: "депиляция"}, {Tag: "шугаринг"},
	},
	"finance": {
		{Tag: "деньги", Aliases: []string{"деньг", "финанс"}}, {Tag: "инвестиции"}, {Tag: "недвижимость"},
		{Tag: "трейдинг"}, {Tag: "криптовалюта", Aliases: []string{"крипто"}}, {Tag: "трудоустройство"},
	},
	"smm": {
		{Tag: "таргет"}, {Tag: "smm"}, {Tag: "реклама"}, {Tag: "маркетинг"}, {Tag: "бренд"}, {Tag: "бизнес"},
		{Tag: "продажи"}, {Tag: "аналитика"}, {Tag: "копирайтинг"}, {Tag: "тексты"}, {Tag: "продюсирование"},
		{Tag: "запуски"}, {Tag: "продвижение"}, {Tag: "прогревы"}, {Tag: "монетизация"},
		{Tag: "инстаграм"}, {Tag: "сторис"}, {Tag: "facebook"}, {Tag: "тикток"}, {Tag: "youtube"},
		{Tag: "reels"}, {Tag: "вконтакте"}, {Tag: "telegram"}, {Tag: "хештеги"}, {Tag: "блог"},
	},
	"photo": {
		{Tag: "фотография"}, {Tag: "видео"}, {Tag: "photoshop"}, {Tag: "lightroom"}, {Tag: "пресеты"}, {Tag: "позирование"},
	},
	"china": {
		{Tag: "wildberries"}, {Tag: "маркетплейсы"}, {Tag: "ozon"}, {Tag: "taobao"}, {Tag: "инфографика"},
		{Tag: "авито"}, {Tag: "Китай", Aliases: []string{"китай", "кита"}},
	},
	"it": {
		{Tag: "нейросети", Aliases: []string{"нейросет", "нейрон", "ai", "ии", "искусственн"}},
		{Tag: "программирование", Aliases: []string{"программирован", "разработчик", "код", "c#", "python", "java"}},
		{Tag: "IT", Aliases: []string{"it", "ит", "информационн"}}, {Tag: "сайты", Aliases: []string{"сайт", "веб", "web"}},
		{Tag: "тестированиеПО", Aliases: []string{"тестирование"}}, {Tag: "taplink"},
		{Tag: "excel", Aliases: []string{"excel", "таблиц"}}, {Tag: "powerpoint", Aliases: []string{"powerpoint", "презентац"}},
	},
	"esoteric": {
		{Tag: "астрология"}, {Tag: "таро"}, {Tag: "отливки"}, {Tag: "нумерология"},
		{Tag: "МатрицаСудьбы", Aliases: []string{"матрица"}}, {Tag: "магия"},
	},
	"animals": {{Tag: "животные", Aliases: []string{"животн", "животные", "кошк", "собак", "питомц"}}},
}

func Hashtags(p Product) string {
	course := p.Course()
	slug := DetectTopic(course)
	primaryText := strings.ToLower(p.Name + " " + p.Category)
	text := strings.ToLower(strings.Join([]string{p.Name, p.Category, strings.Join(p.Paragraphs, " ")}, " "))
	if containsAny(text, "животн", "кошк", "собак", "питомц") {
		slug = "animals" // «уход» сам по себе не означает тему красоты
	}

	var selected []string
	seen := make(map[string]bool)
	add := func(tag string) {
		tag = strings.TrimPrefix(strings.TrimSpace(tag), "#")
		if tag == "" || seen[strings.ToLower(tag)] || len(selected) == 2 {
			return
		}
		seen[strings.ToLower(tag)] = true
		selected = append(selected, tag)
	}

	if slug != "" {
		add(baseSemanticTag(slug, primaryText))
		rules := topicSemanticTags[slug]
		// Сначала совпадения по названию и категории, только потом — по описанию.
		// Так бонусные десерты не перетягивают фуршетное меню в кондитерку.
		for _, source := range []string{primaryText, text} {
			for _, rule := range rules {
				if tagMatches(source, rule) {
					add(rule.Tag)
				}
			}
		}
	} else {
		// Если раздел не распознан, ищем только конкретные совпадения по всем спискам.
		for _, def := range TopicDefinitions {
			for _, rule := range topicSemanticTags[def.Slug] {
				if tagMatches(text, rule) {
					add(rule.Tag)
				}
			}
		}
		for _, rule := range topicSemanticTags["animals"] {
			if tagMatches(text, rule) {
				add(rule.Tag)
			}
		}
	}
	if len(selected) == 0 {
		return hashtag(p.Category)
	}
	return "#" + strings.Join(selected, " #")
}

func baseSemanticTag(slug, text string) string {
	switch slug {
	case "culinary":
		if containsAny(text, "кондитер", "десерт", "торт", "печенье", "кекс", "бисквит") {
			return "кондитерка"
		}
		return "кулинария"
	case "sport":
		fitness := containsAny(text, "тренировк", "йога", "пилатес", "спорт", "зарядк", "похуд", "растяжк", "осанка", "поясниц", "пресс", "ягодиц", "таз", "стопы", "биомеханик")
		if !fitness && containsAny(text, "здоровье", "витамин", "гормон", "анализ", "жкт", "кишечник", "кожа", "волосы", "зубы", "отёк", "отек", "массаж", "косметолог", "гомеопат") {
			return "здоровье"
		}
		return "тренировки"
	case "creativity":
		return "хобби"
	case "it":
		if containsAny(text, "нейросет", "нейрон", "искусственн") || containsToken(text, "ai") || containsToken(text, "ии") {
			return "нейросети"
		}
		if containsAny(text, "программирован", "разработчик", "код", "c#", "python", "java") {
			return "программирование"
		}
		return "IT"
	case "smm":
		return "smm"
	case "growth":
		return "психология"
	case "kids":
		return "дети"
	case "beauty":
		return "стиль"
	case "finance":
		return "деньги"
	case "esoteric":
		return "эзотерика"
	case "photo":
		return "фотография"
	case "china":
		return "маркетплейсы"
	case "animals":
		return "животные"
	default:
		return ""
	}
}

func tagMatches(text string, rule semanticTag) bool {
	aliases := rule.Aliases
	if len(aliases) == 0 {
		aliases = []string{rule.Tag}
	}
	for _, alias := range aliases {
		alias = strings.ToLower(strings.TrimSpace(alias))
		if alias == "" {
			continue
		}
		if len([]rune(alias)) <= 3 {
			if containsToken(text, alias) {
				return true
			}
		} else if strings.Contains(text, alias) {
			return true
		}
	}
	return false
}

func containsToken(text, token string) bool {
	for _, field := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		if field == token {
			return true
		}
	}
	return false
}

func containsAny(text string, keywords ...string) bool {
	for _, keyword := range keywords {
		if strings.Contains(text, keyword) {
			return true
		}
	}
	return false
}
