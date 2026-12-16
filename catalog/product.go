// Пакет catalog извлекает карточки товаров с WooCommerce-витрины без LLM:
// источник карточек задаётся через Options (SOURCE_DOMAIN в .env), поэтому
// один и тот же код работает с любым магазином.
package catalog

import (
	"context"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"

	"postagent/domain"
)

const (
	// Оставляем запас от лимита подписи Telegram 1024 символа.
	maxPostLen = 900
)

// Options — настройки витрины для конкретного проекта: откуда брать карточки
// и куда вести кнопку. Приходят из .env через config, код не меняется.
type Options struct {
	SourceDomain string // домен магазина, например "shop.example.ru"; пусто — витрина отключена
	ButtonURL    string // куда ведёт кнопка карточки (оплата, чат менеджера, страница курса)
	ButtonText   string // надпись на кнопке; пусто — «Купить»
}

// Domain нормализует SourceDomain: убирает схему, www, порт, путь и регистр.
func (o Options) Domain() string {
	d := strings.ToLower(strings.TrimSpace(o.SourceDomain))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	if i := strings.IndexAny(d, "/?#"); i >= 0 {
		d = d[:i]
	}
	if i := strings.LastIndex(d, ":"); i >= 0 && !strings.Contains(d[i:], "]") {
		d = d[:i] // порт
	}
	d = strings.TrimSuffix(d, ".")
	d = strings.TrimPrefix(d, "www.")
	return d
}

// IsProductURL сообщает, что ссылка ведёт на страницу товара разрешённой витрины.
func (o Options) IsProductURL(rawURL string) bool {
	domain := o.Domain()
	if domain == "" {
		return false
	}
	u, err := url.Parse(rawURL)
	return err == nil && sameHost(u.Hostname(), domain)
}

// Fetch скачивает страницу товара разрешённой витрины и разбирает её в Product.
func (o Options) Fetch(ctx context.Context, rawURL string) (Product, error) {
	domain := o.Domain()
	if domain == "" {
		return Product{}, errors.New("не задан SOURCE_DOMAIN в .env: выкладка карточек из витрины отключена")
	}
	if !o.IsProductURL(rawURL) {
		return Product{}, fmt.Errorf("нужна ссылка на товар с сайта %s", domain)
	}
	body, err := download(ctx, rawURL, 3<<20)
	if err != nil {
		return Product{}, err
	}
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return Product{}, err
	}
	p, err := parseDocument(doc, rawURL)
	if err != nil {
		return Product{}, err
	}
	p.ButtonURL = o.ButtonURL
	p.ButtonText = o.ButtonText
	return p, nil
}

// sameHost сравнивает хосты с учётом www и поддоменов:
// www.example.ru и shop.example.ru считаются сайтами example.ru.
func sameHost(hostname, domain string) bool {
	hostname = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(hostname), "www."))
	return hostname == domain || strings.HasSuffix(hostname, "."+domain)
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

type collectionItem struct {
	Title string
	Text  string
}

type Product struct {
	Name       string
	Price      string
	Category   string
	SourceURL  string
	CoverURL   string
	Paragraphs []string
	Collection []collectionItem

	ButtonURL  string // куда ведёт кнопка карточки (заполняется из Options)
	ButtonText string // надпись кнопки; пусто — «Купить»
}

func (p Product) Course() domain.Course {
	buttonText := p.ButtonText
	if buttonText == "" {
		buttonText = "Купить"
	}
	return domain.Course{
		Name:        p.Name,
		Description: strings.Join(p.Paragraphs, "\n\n"),
		CoverURL:    p.CoverURL,
		ButtonURL:   p.ButtonURL,
		ButtonText:  buttonText,
		Price:       p.Price,
		Category:    p.Category,
		SourceURL:   p.SourceURL,
	}
}

func parseDocument(doc *html.Node, rawURL string) (Product, error) {
	p := Product{}
	if node := findClass(doc, "product_title"); node != nil {
		p.Name = normalizeSpace(textContent(node))
	}
	if node := findClass(doc, "price"); node != nil {
		p.Price = currentPriceText(node)
	}
	if node := findClass(doc, "posted_in"); node != nil {
		p.Category = strings.TrimSpace(strings.TrimPrefix(normalizeSpace(textContent(node)), "Категория:"))
	}
	if p.Name == "" || p.Price == "" {
		return Product{}, errors.New("на странице не найдены название или цена товара")
	}

	description := findID(doc, "tab-description")
	if description == nil {
		return Product{}, errors.New("на странице не найдено описание товара")
	}
	sourceURL := externalLink(description, rawURL, hostOf(rawURL))
	if wrapper := findClass(description, "bbWrapper"); wrapper != nil {
		description = wrapper
	}
	p.Collection = extractCollection(description)
	for _, node := range findAll(description, "p", "li") {
		text := normalizeSpace(textContent(node))
		if text == "" || isDate(text) || strings.HasPrefix(text, "Сайт:") {
			continue
		}
		p.Paragraphs = append(p.Paragraphs, text)
	}
	if len(p.Paragraphs) == 0 {
		// Некоторые старые товары содержат описание простым текстом с <br>,
		// без параграфов и списков.
		p.Paragraphs = textParagraphs(description)
	}
	if len(p.Paragraphs) == 0 {
		return Product{}, errors.New("описание товара пустое")
	}
	p.SourceURL = sourceURL
	p.CoverURL = productImage(doc)
	return p, nil
}

// DownloadCover скачивает обложку товара с ограничением размера.
func DownloadCover(ctx context.Context, imageURL string) ([]byte, error) {
	return download(ctx, imageURL, 10<<20)
}

func FormatProduct(p Product) string {
	header := fmt.Sprintf("<b>%s\nЦена за курс - %s</b>", escapeParagraph(p.Name), escapeParagraph(priceLabel(p.Price)))
	footer := fmt.Sprintf("\n\n<a href=\"%s\">⏩Сайт</a>\n\n%s", stdhtml.EscapeString(p.SourceURL), Hashtags(p))

	paragraphs, droppedClosing := filterChoiceParagraphs(p.Paragraphs)
	if len(paragraphs) == 0 {
		return header + footer
	}
	if shouldUsePlainParagraphs(paragraphs) {
		return formatPlainParagraphs(header, footer, paragraphs)
	}

	lead, middle, closing := splitLeadAndClosing(paragraphs, droppedClosing)
	sections := splitSections(middle)
	if len(p.Collection) > 1 {
		lead = collectionLead(p.Collection)
		sections = []postSection{{Title: "В сборнике", Items: collectionTexts(p.Collection)}}
		closing = ""
	}
	perSection := 6
	if len(sections) > 1 {
		perSection = 3
	}
	for perSection >= 1 {
		post := renderSections(header, footer, lead, closing, sections, perSection)
		if utf8.RuneCountInString(post) <= maxPostLen {
			return post
		}
		if perSection > 1 {
			perSection--
			continue
		}
		if utf8.RuneCountInString(lead) > 220 || utf8.RuneCountInString(closing) > 160 {
			lead = completeSentences(lead, 220)
			closing = completeSentences(closing, 160)
			post := renderSections(header, footer, lead, closing, sections, perSection)
			if utf8.RuneCountInString(post) <= maxPostLen {
				return post
			}
		}
		break
	}

	// Крайний случай: оставляем только вступление, но не ломаем HTML.
	escapedLead := escapeParagraph(lead)
	available := maxPostLen - utf8.RuneCountInString(header+footer+"<i></i>") - 2
	return header + "\n\n<i>" + truncate(escapedLead, available) + "</i>" + footer
}

func extractCollection(root *html.Node) []collectionItem {
	var out []collectionItem
	for _, paragraph := range findAll(root, "p") {
		list := nextElement(paragraph)
		if list == nil || list.Data != "ul" {
			continue
		}
		title, description, ok := boldSectionHeading(paragraph)
		if !ok {
			continue
		}
		detail := firstListDetail(list)
		text := title
		switch {
		case description != "" && detail != "" && utf8.RuneCountInString(description) < 60:
			text += ": " + description + " " + detail
		case description != "":
			text += ": " + description
		case detail != "":
			text += ": " + detail
		}
		out = append(out, collectionItem{Title: title, Text: completeSentences(text, 180)})
	}
	return out
}

func boldSectionHeading(p *html.Node) (title, description string, ok bool) {
	full := normalizeSpace(textContent(p))
	for child := p.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || (child.Data != "b" && child.Data != "strong") {
			continue
		}
		rawTitle := normalizeSpace(textContent(child))
		title = strings.TrimSpace(strings.TrimRight(rawTitle, " .:"))
		if title == "" || len([]rune(title)) > 60 || !strings.HasPrefix(full, rawTitle) {
			return "", "", false
		}
		description = strings.TrimSpace(strings.TrimPrefix(full, rawTitle))
		description = strings.TrimSpace(strings.TrimLeft(description, " .:;—–-"))
		return title, description, true
	}
	return "", "", false
}

func nextElement(n *html.Node) *html.Node {
	for sibling := n.NextSibling; sibling != nil; sibling = sibling.NextSibling {
		if sibling.Type == html.ElementNode {
			return sibling
		}
	}
	return nil
}

func firstListDetail(list *html.Node) string {
	for child := list.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && child.Data == "li" {
			return normalizeSpace(textWithoutNestedLists(child))
		}
	}
	return ""
}

func textWithoutNestedLists(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "ul" || n.Data == "ol") {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		walk(child)
	}
	return b.String()
}

func collectionTexts(items []collectionItem) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Text)
	}
	return out
}

func collectionLead(items []collectionItem) string {
	titles := make([]string, 0, 3)
	for i, item := range items {
		if i == 3 {
			break
		}
		titles = append(titles, item.Title)
	}
	lead := fmt.Sprintf("Сборник из %d тематических блоков: %s", len(items), strings.Join(titles, ", "))
	if len(items) > len(titles) {
		lead += " и другие"
	}
	return lead + "."
}

func shouldUsePlainParagraphs(paragraphs []string) bool {
	if len(paragraphs) > 2 {
		return false
	}
	total := 0
	for _, paragraph := range paragraphs {
		if _, ok := sectionTitleCandidate(paragraph); ok {
			return false
		}
		total += utf8.RuneCountInString(paragraph)
	}
	return total <= 320
}

func formatPlainParagraphs(header, footer string, paragraphs []string) string {
	out := make([]string, 0, len(paragraphs))
	for _, paragraph := range paragraphs {
		if text := strings.TrimSpace(paragraph); text != "" {
			out = append(out, escapeParagraph(text))
		}
	}
	return header + "\n\n<i>" + strings.Join(out, "\n\n") + "</i>" + footer
}

func splitLeadAndClosing(paragraphs []string, droppedClosing bool) (lead string, middle []string, closing string) {
	lead = leadParagraph(paragraphs[0])
	middle = paragraphs[1:]
	if len(middle) > 0 && !droppedClosing && isClosingParagraph(middle[len(middle)-1]) {
		closing = middle[len(middle)-1]
		middle = middle[:len(middle)-1]
	}
	closing = truncate(closing, 220)
	return lead, middle, closing
}

type postSection struct {
	Title string
	Items []string
}

func splitSections(paragraphs []string) []postSection {
	var sections []postSection
	current := postSection{}
	for _, paragraph := range paragraphs {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		if title, ok := sectionTitleCandidate(paragraph); ok {
			// «Меню 2.0» задаёт название, а следующее «Содержание» не создаёт
			// ещё один пустой раздел.
			if title == "Содержание" && current.Title != "" && len(current.Items) == 0 {
				continue
			}
			if len(current.Items) > 0 || current.Title != "" {
				sections = append(sections, current)
			}
			current = postSection{Title: title}
			continue
		}
		current.Items = append(current.Items, paragraph)
	}
	if len(current.Items) > 0 || current.Title != "" {
		sections = append(sections, current)
	}
	return sections
}

func renderSections(header, footer, lead, closing string, sections []postSection, perSection int) string {
	var b strings.Builder
	b.WriteString(header)
	b.WriteString("\n\n<i>")
	b.WriteString(escapeParagraph(lead))
	for _, section := range sections {
		items := programItemsLimit(section.Items, perSection)
		if len(items) == 0 {
			continue
		}
		title := section.Title
		if title == "" {
			title = sectionHeading(section.Items)
		}
		b.WriteString("\n\n<u><b>")
		b.WriteString(escapeParagraph(withColon(title)))
		b.WriteString("</b></u>\n")
		for _, item := range items {
			b.WriteString("\n- ")
			b.WriteString(item)
		}
	}
	if closing != "" {
		b.WriteString("\n\n")
		b.WriteString(escapeParagraph(closing))
	}
	b.WriteString("</i>")
	b.WriteString(footer)
	return b.String()
}

func programItemsLimit(paragraphs []string, limit int) []string {
	var out []string
	for _, paragraph := range paragraphs {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		// Один абзац остаётся одним пунктом. Если он слишком длинный,
		// берём его законченные предложения по порядку, не выдергивая куски.
		item := normalizeProgramItem(paragraph)
		if item == "" {
			continue
		}
		item = completeSentences(item, 180)
		out = append(out, escapeParagraph(item))
		if len(out) == limit {
			break
		}
	}
	return out
}

func leadParagraph(text string) string {
	return completeSentences(text, 320)
}

// completeSentences сокращает только по законченным предложениям,
// не разрывая мысль посреди фразы. Перенос строки тоже является границей.
func completeSentences(text string, limit int) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	var out []string
	used := 0
	for _, sentence := range splitSentences(text) {
		sentence = strings.TrimSpace(sentence)
		if sentence == "" {
			continue
		}
		need := utf8.RuneCountInString(sentence)
		if len(out) > 0 {
			need++
		}
		if used+need > limit {
			break
		}
		out = append(out, sentence)
		used += need
	}
	if len(out) == 0 {
		return truncate(text, limit)
	}
	return strings.Join(out, " ")
}

func programItems(paragraphs []string) []string {
	return programItemsLimit(paragraphs, 6)
}

var knownSectionTitles = map[string]string{
	"программа": "Программа", "программа курса": "Программа", "содержание": "Содержание",
	"что внутри": "Что внутри", "для кого": "Для кого", "для кого программа": "Для кого",
	"для кого этот курс": "Для кого", "кому подходит": "Для кого",
	"что вы узнаете": "Что вы узнаете", "что узнаете": "Что вы узнаете",
	"что происходит за курс": "Что происходит за курс", "что будет на курсе": "Что будет на курсе",
	"цели": "Цели", "цель": "Цель", "техники": "Техники", "секреты": "Секреты",
	"результаты": "Результаты", "результат": "Результат",
	"что получите": "Что вы получите", "что вы получите": "Что вы получите",
	"кому будет полезен": "Кому будет полезен", "кому полезен": "Кому полезен",
}

var sectionSuffixRE = regexp.MustCompile(`(?i)\s+(?:содержание|программа)\s*:?\s*$`)

func sectionTitleCandidate(text string) (string, bool) {
	clean := strings.TrimSpace(text)
	if title, ok := knownSectionTitles[strings.ToLower(strings.Trim(clean, " :."))]; ok {
		return title, true
	}
	if len([]rune(clean)) > 90 {
		return "", false
	}
	lower := strings.ToLower(clean)
	keywords := []string{"содержание", "программа", "меню", "модуль", "неделя", "день", "часть", "раздел", "блок", "бонус", "тариф", "урок", "что происходит"}
	if !strings.HasSuffix(clean, ":") {
		// Без двоеточия разделом считаем только явные названия вроде
		// «Фуршетное меню 2.0» или «Бонусные файлы», а не любое предложение
		// со словом «программа».
		keywords = []string{"меню", "бонус", "тариф"}
	}
	found := false
	for _, keyword := range keywords {
		if strings.Contains(lower, keyword) {
			found = true
			break
		}
	}
	if !found {
		return "", false
	}
	title := strings.TrimSpace(sectionSuffixRE.ReplaceAllString(clean, ""))
	title = strings.TrimSpace(strings.Trim(title, " :"))
	if title == "" {
		return "Содержание", true
	}
	return title, true
}

func normalizeProgramItem(text string) string {
	text = strings.TrimSpace(text)
	if _, ok := knownSectionTitles[strings.ToLower(strings.Trim(text, " :."))]; ok {
		return "" // исходный подзаголовок не должен становиться пунктом списка
	}
	text = strings.TrimSpace(trailingPageRE.ReplaceAllString(text, ""))

	if !leadingItemNumberRE.MatchString(text) {
		return text
	}
	text = strings.TrimSpace(leadingItemNumberRE.ReplaceAllString(text, ""))
	fields := strings.Fields(text)
	if len(fields) > 1 && len([]rune(fields[0])) <= 18 {
		rest := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
		first, _ := utf8.DecodeRuneInString(rest)
		if unicode.IsUpper(first) {
			// «00. Старт Пройти блок…» → «Старт: Пройти блок…».
			return fields[0] + ": " + rest
		}
	}
	return text
}

func isClosingParagraph(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	prefixes := []string{
		"автор", "об авторе", "преподаватель", "лектор",
		"разворачивайте", "записывайтесь", "регистрируйтесь", "начинайте", "начните",
		"присоединяйтесь", "скачивайте", "переходите", "забирайте", "попробуйте",
		"загляните", "подключайтесь", "выбирайте",
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func withColon(title string) string {
	if strings.HasSuffix(strings.TrimSpace(title), ":") {
		return title
	}
	return title + ":"
}

func sectionHeading(paragraphs []string) string {
	for _, paragraph := range paragraphs {
		key := strings.ToLower(strings.Trim(strings.TrimSpace(paragraph), " :."))
		if title, ok := knownSectionTitles[key]; ok {
			return title + ":"
		}
	}

	rules := []struct {
		title    string
		keywords []string
	}{
		{"Секреты", []string{"секрет", "тайн"}},
		{"Техники", []string{"техник", "метод", "приём", "прием", "трекинг", "якор", "медитац"}},
		{"Для кого", []string{"предпринимател", "специалист", "фрилансер", "новичк", "родител", "эксперт", "блогер", "мам", "сотрудник", "руководител", "для тех"}},
		{"Цели", []string{"научитесь", "научишься", "сможете", "сможешь", "создадите", "добавите", "получите", "результат", "цель", "освоите", "научиться"}},
		{"Что вы узнаете", []string{"почему", "как ", "что такое", "когда", "какие", "узнаете", "поймёте", "поймешь"}},
		{"Что внутри", []string{"видеоурок", "доступ", "материал", "промпт", "шаблон", "дневник", "бонус", "поддержка", "обратная связь", "чек-лист"}},
		{"Программа", []string{"программ", "неделя", "день", "модул", "блок"}},
	}
	bestScore := 0
	bestTitle := "Программа"
	for _, rule := range rules {
		score := 0
		for _, paragraph := range paragraphs {
			lower := strings.ToLower(paragraph)
			for _, keyword := range rule.keywords {
				if strings.Contains(lower, keyword) {
					score++
				}
			}
		}
		if score >= bestScore {
			bestScore = score
			bestTitle = rule.title
		}
	}
	if bestScore == 0 {
		return "Что внутри:"
	}
	return bestTitle + ":"
}

var (
	choiceOneRe         = regexp.MustCompile(`(?m)(?:^|\s)1[.)]?\s`)
	choiceTwoRe         = regexp.MustCompile(`(?m)(?:^|\s)2[.)]?\s`)
	leadingItemNumberRE = regexp.MustCompile(`^\s*\d{1,2}[.)]\s+`)
	trailingPageRE      = regexp.MustCompile(`\s+[—–-]\s+\d+\s*$`)
)

func filterChoiceParagraphs(paragraphs []string) (filtered []string, droppedClosing bool) {
	for i, paragraph := range paragraphs {
		if isChoiceParagraph(paragraph) {
			if i == len(paragraphs)-1 {
				droppedClosing = true
			}
			continue
		}
		filtered = append(filtered, paragraph)
	}
	return filtered, droppedClosing
}

func isChoiceParagraph(text string) bool {
	if !choiceOneRe.MatchString(text) || !choiceTwoRe.MatchString(text) {
		return false
	}
	lower := strings.ToLower(text)
	return strings.Contains(lower, "либо") ||
		strings.Contains(lower, "ничего не изменится") ||
		(strings.Contains(lower, "не сработает") && strings.Contains(lower, "сработает"))
}

func download(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	client := &http.Client{Timeout: 25 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; CourseCardBot/1.0)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("открытие страницы: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("страница ответила HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errors.New("файл слишком большой")
	}
	return body, nil
}

func productImage(doc *html.Node) string {
	var walk func(*html.Node) string
	walk = func(n *html.Node) string {
		if n.Type == html.ElementNode && n.Data == "meta" && attr(n, "property") == "og:image" {
			return attr(n, "content")
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if found := walk(child); found != "" {
				return found
			}
		}
		return ""
	}
	if image := walk(doc); image != "" {
		return image
	}
	if node := findClass(doc, "wp-post-image"); node != nil {
		if large := attr(node, "data-large_image"); large != "" {
			return large
		}
		return attr(node, "src")
	}
	return ""
}

// externalLink ищет в описании первую внешнюю HTTPS-ссылку — сайт автора
// курса. Ссылки самого магазина (тот же домен, что у страницы товара) пропускаем.
func externalLink(n *html.Node, fallback, pageHost string) string {
	var walk func(*html.Node) string
	walk = func(n *html.Node) string {
		if n.Type == html.ElementNode && n.Data == "a" {
			href := attr(n, "href")
			if strings.HasPrefix(href, "https://") && !sameHost(hostOf(href), pageHost) {
				return href
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if found := walk(child); found != "" {
				return found
			}
		}
		return ""
	}
	if found := walk(n); found != "" {
		return found
	}
	return fallback
}

func priceLabel(price string) string {
	price = strings.ReplaceAll(price, "₽", "рублей")
	return normalizeSpace(price)
}

func hashtag(category string) string {
	category = strings.ToLower(category)
	var b strings.Builder
	for _, r := range category {
		if (r >= 'а' && r <= 'я') || r == 'ё' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "#курсы"
	}
	return "#" + b.String()
}

func splitSentences(text string) []string {
	var out []string
	start := 0
	for i, r := range text {
		if r != '.' && r != '!' && r != '?' {
			continue
		}
		end := i + utf8.RuneLen(r)
		if part := strings.TrimSpace(text[start:end]); part != "" {
			out = append(out, part)
		}
		start = end
	}
	if part := strings.TrimSpace(text[start:]); part != "" {
		out = append(out, part)
	}
	return out
}

func truncate(text string, limit int) string {
	if limit < 2 {
		return ""
	}
	r := []rune(text)
	if len(r) <= limit {
		return text
	}
	cut := r[:limit-1]
	for i := len(cut) - 1; i > len(cut)/2; i-- {
		if cut[i] == ' ' || cut[i] == '\n' {
			return strings.TrimSpace(string(cut[:i])) + "…"
		}
	}
	return strings.TrimSpace(string(cut)) + "…"
}

func escapeParagraph(s string) string { return stdhtml.EscapeString(s) }

func normalizeSpace(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\u00a0", " ")), " ")
}

func isDate(s string) bool {
	matched, _ := regexp.MatchString(`^\d{1,2}\.\d{1,2}\.\d{4}$`, s)
	return matched
}

func currentPriceText(n *html.Node) string {
	// WooCommerce при распродаже выводит старую цену в <del>, новую — в <ins>.
	if ins := findTag(n, "ins"); ins != nil {
		if price := normalizeSpace(textContent(ins)); price != "" {
			return price
		}
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if n.Data == "del" || n.Data == "s" || n.Data == "strike" || strings.Contains(strings.ToLower(attr(n, "style")), "line-through") {
				return
			}
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return normalizeSpace(b.String())
}

func findTag(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findTag(child, tag); found != nil {
			return found
		}
	}
	return nil
}

func findID(n *html.Node, id string) *html.Node {
	if n.Type == html.ElementNode && attr(n, "id") == id {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findID(child, id); found != nil {
			return found
		}
	}
	return nil
}

func findClass(n *html.Node, class string) *html.Node {
	if hasClass(n, class) {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findClass(child, class); found != nil {
			return found
		}
	}
	return nil
}

func hasClass(n *html.Node, class string) bool {
	for _, value := range strings.Fields(attr(n, "class")) {
		if value == class {
			return true
		}
	}
	return false
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func findAll(n *html.Node, tags ...string) []*html.Node {
	wanted := make(map[string]bool, len(tags))
	for _, tag := range tags {
		wanted[tag] = true
	}
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && wanted[n.Data] {
			out = append(out, n)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return out
}

func textParagraphs(n *html.Node) []string {
	blocks := map[string]bool{
		"p": true, "div": true, "article": true, "section": true, "li": true,
		"h1": true, "h2": true, "h3": true, "h4": true, "blockquote": true,
	}
	var out []string
	var current strings.Builder
	flush := func() {
		text := normalizeSpace(current.String())
		current.Reset()
		if text == "" || text == "Описание" || isDate(text) || strings.HasPrefix(text, "Сайт:") || strings.HasPrefix(text, "http") {
			return
		}
		out = append(out, text)
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style":
				return
			case "br":
				flush()
				return
			}
			if blocks[n.Data] {
				flush()
			}
		}
		if n.Type == html.TextNode {
			current.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if n.Type == html.ElementNode && blocks[n.Data] {
			flush()
		}
	}
	walk(n)
	flush()
	return out
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return b.String()
}
