package catalog

import (
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/net/html"
)

func TestParseDocumentAndFormat(t *testing.T) {
	raw := `<html><head><meta property="og:image" content="https://shop.example.ru/image.jpg"></head><body>
<h1 class="product_title entry-title">[Fitstars] Парная йога (Евгений Улитин)</h1>
<p class="price"><span class="woocommerce-Price-amount amount"><bdi>248&nbsp;<span class="woocommerce-Price-currencySymbol">&#8381;</span></bdi></span></p>
<span class="posted_in">Категория: <a rel="tag">Йога</a></span>
<div id="tab-description"><div class="bbWrapper">30.11.2026</p>
<p>Хотите попробовать йогу вдвоём? Приглашайте близкого человека и открывайте новый формат тренировок!</p>
<p>В программе 6 тренировок по 30–40 минут. Вас ждут мягкие практики для спины и суставов.</p>
<p>Программа подойдёт для любого уровня подготовки. Здесь нет сложных элементов.</p>
<p>Разворачивайте коврики и включайте первую тренировку!</p></div>
<dl><dd><a href="https://fitstars.ru/programs/couples-yoga">https://fitstars.ru/programs/couples-yoga</a></dd></dl></div>
</body></html>`
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	product, err := parseDocument(doc, "https://shop.example.ru/product/test/")
	if err != nil {
		t.Fatal(err)
	}
	if product.Name != "[Fitstars] Парная йога (Евгений Улитин)" || product.Price != "248 ₽" {
		t.Fatalf("unexpected product: %+v", product)
	}
	if product.Category != "Йога" || product.SourceURL != "https://fitstars.ru/programs/couples-yoga" {
		t.Fatalf("unexpected metadata: %+v", product)
	}
	if product.CoverURL != "https://shop.example.ru/image.jpg" {
		t.Fatalf("unexpected cover: %s", product.CoverURL)
	}
	if len(product.Paragraphs) != 4 {
		t.Fatalf("paragraphs = %d: %v", len(product.Paragraphs), product.Paragraphs)
	}

	post := FormatProduct(product)
	for _, want := range []string{"<b>[Fitstars] Парная йога", "Цена за курс - 248 рублей</b>", "<u><b>Программа:</b></u>", "- В программе 6 тренировок", "<a href=\"https://fitstars.ru/programs/couples-yoga\">⏩Сайт</a>", "#йога"} {
		if !strings.Contains(post, want) {
			t.Errorf("post does not contain %q:\n%s", want, post)
		}
	}
	if utf8.RuneCountInString(post) > maxPostLen {
		t.Fatalf("post is too long: %d", utf8.RuneCountInString(post))
	}
}

func TestFormatProductKeepsAuthorInsideItalic(t *testing.T) {
	product := Product{
		Name: "Курс", Price: "28 ₽", Category: "Бизнес", SourceURL: "https://example.com",
		Paragraphs: []string{"Вступление", "Первый урок", "Автор — Олеся Прохорова"},
	}
	post := FormatProduct(product)
	if !strings.Contains(post, "\n\nАвтор — Олеся Прохорова</i>\n\n<a href=") {
		t.Fatalf("author is not formatted correctly:\n%s", post)
	}
}

func TestFormatProductRemovesNumberedChoiceParagraph(t *testing.T) {
	product := Product{
		Name: "[insideout] Клуб 8:30", Price: "295 ₽", Category: "Спорт и тренировки", SourceURL: "https://example.com",
		Paragraphs: []string{
			"Как вы получите результат за 15 минут в день:",
			"Ежедневная поддержка профессиональных тренеров",
			"Помимо зарядок, вы получаете доступ к курсам:",
			"Здоровая спина", "Восполнение дефицитов", "Молодость лица",
			"1 Вы можете развернуться и уйти. В вашей жизни ничего не изменится. 2 Либо вы можете зайти в КЛУБ8.30. Если для вас это не сработает, вы вернете свои деньги. Но если сработает...",
		},
	}
	post := FormatProduct(product)
	for _, unwanted := range []string{"1 Вы можете", "2 Либо", "не сработает", "ничего не изменится"} {
		if strings.Contains(post, unwanted) {
			t.Errorf("choice paragraph was not removed: %s\n%s", unwanted, post)
		}
	}
	if !strings.Contains(post, "<u><b>") || !strings.Contains(post, "- Молодость лица") {
		t.Fatalf("program was damaged by filtering:\n%s", post)
	}
}

func TestParseDocumentPlainDescription(t *testing.T) {
	raw := `<html><body><h1 class="product_title">Вкусные мечты</h1><p class="price">40 ₽</p>
<span class="posted_in">Категория: Кондитерские изделия</span>
<div id="tab-description"><div class="bbWrapper">Сложные десерты готовить просто!<br />
Форматы: скан PDF<br />
цена 761р</div><a href="https://www.labirint.ru/books/815391/">Сайт</a></div></body></html>`
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	product, err := parseDocument(doc, "https://shop.example.ru/product/test/")
	if err != nil {
		t.Fatal(err)
	}
	if len(product.Paragraphs) != 3 {
		t.Fatalf("unexpected paragraphs: %v", product.Paragraphs)
	}
	if product.Paragraphs[0] != "Сложные десерты готовить просто!" || product.Paragraphs[1] != "Форматы: скан PDF" {
		t.Fatalf("unexpected paragraphs: %v", product.Paragraphs)
	}
	if product.SourceURL != "https://www.labirint.ru/books/815391/" {
		t.Fatalf("unexpected source: %s", product.SourceURL)
	}
}

func TestProgramItemsKeepWholeParagraphs(t *testing.T) {
	items := programItems([]string{
		"Первый пункт имеет связанное продолжение. Оно должно остаться вместе.",
		"Второй пункт.",
	})
	if len(items) != 2 {
		t.Fatalf("unexpected items: %v", items)
	}
	if items[0] != "Первый пункт имеет связанное продолжение. Оно должно остаться вместе." {
		t.Fatalf("paragraph was split: %q", items[0])
	}
}

func TestProgramItemsRemoveSectionNumbers(t *testing.T) {
	items := programItems([]string{
		"Программа",
		"00. Старт Пройти блок до первого урока и настроить доступ",
		"01) Как устроено обучение: платформа, кураторы, трекер",
		"Что такое AI и языковые модели: на пальцах, без матчасти",
	})
	if len(items) != 3 {
		t.Fatalf("unexpected items: %v", items)
	}
	if items[0] != "Старт: Пройти блок до первого урока и настроить доступ" {
		t.Fatalf("number prefix was not cleaned: %q", items[0])
	}
	if strings.HasPrefix(items[1], "01") {
		t.Fatalf("second number prefix remained: %q", items[1])
	}
	for _, item := range items {
		if item == "Программа" {
			t.Fatal("duplicate program heading was not removed")
		}
	}
}

func TestProgramItemsRemoveSectionLabels(t *testing.T) {
	items := programItems([]string{"Для кого", "Что внутри", "Результат", "Практика"})
	if len(items) != 1 || items[0] != "Практика" {
		t.Fatalf("section labels remained: %v", items)
	}
}

func TestLastListItemIsNotPromotedToClosing(t *testing.T) {
	product := Product{
		Name: "Клуб", Price: "295 ₽", Category: "Спорт", SourceURL: "https://example.com",
		Paragraphs: []string{"Вступление", "Первый пункт", "Молодость лица"},
	}
	post := FormatProduct(product)
	if !strings.Contains(post, "- Первый пункт\n- Молодость лица</i>") {
		t.Fatalf("last list item became a closing paragraph:\n%s", post)
	}
}

func TestFormatProductShortDescriptionWithoutHeading(t *testing.T) {
	product := Product{
		Name: "[Xleb.tartin] Мини Чабатта", Price: "99 ₽", Category: "Кулинария", SourceURL: "https://example.com",
		Paragraphs: []string{"Мини Чабатта праздничная ржано пшеничная в семенах и соли.", "Очень вкусный красивый хлеб высокой гидратации."},
	}
	post := FormatProduct(product)
	if strings.Contains(post, "<u>") {
		t.Fatalf("short description got an invented heading:\n%s", post)
	}
	if !strings.Contains(post, "соли.\n\nОчень вкусный") {
		t.Fatalf("short description is not two paragraphs:\n%s", post)
	}
}

func TestFormatProductKeepsMultipleSections(t *testing.T) {
	product := Product{
		Name: "Фуршетное меню 1.0 + 2.0", Price: "320 ₽", Category: "Кулинария", SourceURL: "https://example.com",
		Paragraphs: []string{
			"28 разнообразных идей закусок",
			"Стол из заготовок", "Подборка вин к каждой закуске",
			"Фуршетное меню 1.0 Содержание:",
			"Мини-эклеры с оливье и лососем — 8", "Парма с дыней — 12",
			"Фуршетное меню 2.0", "Содержание:",
			"Мини-чизбургеры — 8", "Мини-бургеры с говядиной — 13",
			"Бонусные файлы:", "4 моих любимых десерта",
		},
	}
	post := FormatProduct(product)
	for _, want := range []string{"Что внутри:", "Фуршетное меню 1.0:", "Фуршетное меню 2.0:", "Бонусные файлы:"} {
		if !strings.Contains(post, want) {
			t.Errorf("missing section %q:\n%s", want, post)
		}
	}
	if strings.Contains(post, "— 8") || strings.Contains(post, "— 12") {
		t.Fatalf("page numbers remained:\n%s", post)
	}
	if utf8.RuneCountInString(post) > maxPostLen {
		t.Fatalf("post is too long: %d", utf8.RuneCountInString(post))
	}
}

func TestCollectionProductIncludesSeveralDishes(t *testing.T) {
	raw := `<html><body><h1 class="product_title">[Cake School] Десерты к праздникам</h1>
<p class="price">360 ₽</p><span class="posted_in">Категория: Кондитерские изделия</span>
<div id="tab-description"><div class="bbWrapper">
<p><b>Пирожное «Картошка»</b></p><ul><li>Три бисквита и два крема</li></ul>
<p><b>Макарон.</b> Французское миндальное печенье с нежной начинкой</p><ul><li>Две технологии крышечек</li></ul>
</div><a href="https://cake-school.com/desert26">Сайт</a></div></body></html>`
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	product, err := parseDocument(doc, "https://shop.example.ru/product/test/")
	if err != nil {
		t.Fatal(err)
	}
	if len(product.Collection) != 2 {
		t.Fatalf("collection = %d, want 2", len(product.Collection))
	}
	post := FormatProduct(product)
	for _, want := range []string{"2 тематических блоков", "В сборнике:", "Пирожное «Картошка»", "Макарон"} {
		if !strings.Contains(post, want) {
			t.Errorf("post does not contain %q:\n%s", want, post)
		}
	}
	if utf8.RuneCountInString(post) > maxPostLen {
		t.Fatalf("collection post is too long: %d", utf8.RuneCountInString(post))
	}
}

func TestCollectionDescriptionDropsPeriodAfterBoldTitle(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<p><b>Птичье молоко</b>. Нежные конфеты</p>`))
	if err != nil {
		t.Fatal(err)
	}
	_, description, ok := boldSectionHeading(findTag(doc, "p"))
	if !ok || description != "Нежные конфеты" {
		t.Fatalf("description = %q, ok=%v", description, ok)
	}
}

func TestIsProductURL(t *testing.T) {
	opts := Options{SourceDomain: "shop.example.ru"}
	valid := []string{
		"https://shop.example.ru/product/test/",
		"https://www.shop.example.ru/product/test/",
		"http://shop.example.ru/product/test/",
	}
	for _, raw := range valid {
		if !opts.IsProductURL(raw) {
			t.Errorf("expected product URL: %s", raw)
		}
	}
	invalid := []string{
		"https://example.com/product/test/",
		"https://shop.example.ru.evil.com/product/test/",
		"добавь ссылку https://shop.example.ru/product/test/",
		"просто текст",
	}
	for _, raw := range invalid {
		if opts.IsProductURL(raw) {
			t.Errorf("unexpected product URL: %s", raw)
		}
	}
}

func TestOptionsDomainNormalization(t *testing.T) {
	for raw, want := range map[string]string{
		"shop.example.ru":            "shop.example.ru",
		"https://shop.example.ru":    "shop.example.ru",
		"http://www.example.ru/path": "example.ru",
		"EXAMPLE.ru":                 "example.ru",
		"":                           "",
	} {
		if got := (Options{SourceDomain: raw}).Domain(); got != want {
			t.Errorf("Domain(%q) = %q, want %q", raw, got, want)
		}
	}
	// Поддомен разрешённого домена — тоже витрина.
	opts := Options{SourceDomain: "example.ru"}
	if !opts.IsProductURL("https://shop.example.ru/product/1") {
		t.Error("subdomain should be allowed")
	}
	if opts.IsProductURL("https://notexample.ru/product/1") {
		t.Error("similar domain must not be allowed")
	}
}

func TestCourseButtonDefaults(t *testing.T) {
	p := Product{Name: "Курс", Price: "100 ₽", Paragraphs: []string{"Описание"}}
	course := p.Course()
	if course.ButtonText != "Купить" || course.ButtonURL != "" {
		t.Fatalf("unexpected defaults: %+v", course)
	}
	p.ButtonURL = "https://t.me/manager"
	p.ButtonText = "Забрать"
	course = p.Course()
	if course.ButtonURL != "https://t.me/manager" || course.ButtonText != "Забрать" {
		t.Fatalf("unexpected button: %+v", course)
	}
}

func TestFormatProductTruncatesLongDescription(t *testing.T) {
	product := Product{
		Name: "Длинный курс", Price: "250 ₽", Category: "Здоровье",
		SourceURL: "https://example.com",
		Paragraphs: []string{
			strings.Repeat("Очень длинное вступление. ", 50),
			strings.Repeat("Первый модуль с большим описанием. ", 30),
			strings.Repeat("Второй модуль с большим описанием. ", 30),
			"Финальный призыв.",
		},
	}
	post := FormatProduct(product)
	if utf8.RuneCountInString(post) > maxPostLen {
		t.Fatalf("post is too long: %d", utf8.RuneCountInString(post))
	}
	if !strings.Contains(post, "Цена за курс - 250 рублей") || !strings.Contains(post, "example.com") {
		t.Fatalf("required data lost: %s", post)
	}
}

func TestCurrentPriceUsesFinalSalePrice(t *testing.T) {
	raw := `<html><body><h1 class="product_title">Финансовые блоки</h1>
<p class="price"><del><span class="woocommerce-Price-amount amount">690 ₽</span></del>
<ins><span class="woocommerce-Price-amount amount">69 ₽</span></ins></p>
<span class="posted_in">Категория: Бизнес</span>
<div id="tab-description"><p>Описание курса с достаточным количеством текста.</p></div></body></html>`
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	product, err := parseDocument(doc, "https://shop.example.ru/product/test/")
	if err != nil {
		t.Fatal(err)
	}
	if product.Price != "69 ₽" {
		t.Fatalf("price = %q, want 69 ₽", product.Price)
	}
	post := FormatProduct(product)
	if strings.Contains(post, "690") || !strings.Contains(post, "Цена за курс - 69 рублей") {
		t.Fatalf("old price leaked into post:\n%s", post)
	}
}

func TestSectionHeadingVariesByContent(t *testing.T) {
	tests := []struct {
		name       string
		paragraphs []string
		want       string
	}{
		{name: "curriculum", paragraphs: []string{"Неделя 1: установка", "Модуль 2: практика"}, want: "Программа:"},
		{name: "yoga program", paragraphs: []string{"В программе 6 тренировок по 30–40 минут. Вас ждут мягкие практики.", "Программа подойдёт для любого уровня подготовки."}, want: "Программа:"},
		{name: "yoga full", paragraphs: []string{"В программе 6 тренировок по 30–40 минут. Вас ждут мягкие практики, которые помогут снять напряжение в спине, улучшить подвижность суставов, развить гибкость и чувство равновесия. Каждое занятие посвящено отдельной задаче: от бережного вытяжения мышц до упражнений на баланс и взаимодействие с партнёром.", "Программа подойдёт для любого уровня подготовки. Здесь нет сложных акробатических элементов, а все упражнения рассчитаны на комфортную и безопасную практику. Заниматься можно с партнёром, другом, родителями или ребёнком школьного возраста."}, want: "Программа:"},
		{name: "goals", paragraphs: []string{"Научитесь создавать визуал", "Получите готовый результат"}, want: "Цели:"},
		{name: "techniques", paragraphs: []string{"Соматический трекинг", "Телесные якоря", "Практика мышечного тестирования"}, want: "Техники:"},
		{name: "secrets", paragraphs: []string{"Древние секреты хорошего сна"}, want: "Секреты:"},
		{name: "audience", paragraphs: []string{"Предприниматели и руководители", "Специалисты и фрилансеры"}, want: "Для кого:"},
		{name: "contents", paragraphs: []string{"Доступ сразу после оплаты", "Бонус: шаблоны и чек-листы"}, want: "Что внутри:"},
		{name: "explicit", paragraphs: []string{"Секреты", "Описание одного секрета"}, want: "Секреты:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sectionHeading(tt.paragraphs); got != tt.want {
				t.Fatalf("sectionHeading() = %q, want %q", got, tt.want)
			}
		})
	}
}
