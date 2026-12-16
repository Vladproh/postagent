package history

import (
	"errors"
	"fmt"
	stdhtml "html"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"postagent/domain"
)

var months = map[string]time.Month{
	"января": time.January, "февраля": time.February, "марта": time.March,
	"апреля": time.April, "мая": time.May, "июня": time.June,
	"июля": time.July, "августа": time.August, "сентября": time.September,
	"октября": time.October, "ноября": time.November, "декабря": time.December,
	"january": time.January, "february": time.February, "march": time.March,
	"april": time.April, "may": time.May, "june": time.June,
	"july": time.July, "august": time.August, "september": time.September,
	"october": time.October, "november": time.November, "december": time.December,
}

// ParseDesktopHTML читает messages.html из экспорта Telegram Desktop.
// Текст сохраняется в Telegram HTML, поэтому ссылки и акценты остаются образцами стиля.
func ParseDesktopHTML(data []byte, channelID int64, loc *time.Location) ([]domain.Post, error) {
	if loc == nil {
		loc = time.UTC
	}
	doc, err := html.Parse(strings.NewReader(string(data)))
	if err != nil {
		return nil, err
	}
	var out []domain.Post
	var walk func(*html.Node) error
	walk = func(n *html.Node) error {
		if n.Type == html.ElementNode && hasClass(n, "message") && strings.HasPrefix(attr(n, "id"), "message") {
			if hasClass(n, "service") {
				return nil
			}
			post, ok, err := parseExportMessage(n, channelID, loc)
			if err != nil {
				return err
			}
			if ok {
				out = append(out, post)
			}
			return nil // вложенные сообщения не ищем
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(doc); err != nil {
		return nil, err
	}
	return out, nil
}

func parseExportMessage(n *html.Node, channelID int64, loc *time.Location) (domain.Post, bool, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(attr(n, "id"), "message"), 10, 64)
	if err != nil || id <= 0 {
		return domain.Post{}, false, fmt.Errorf("экспорт: некорректный %s", attr(n, "id"))
	}
	textNode := findClass(n, "text")
	if textNode == nil {
		return domain.Post{}, false, nil
	}
	text := telegramHTML(textNode)
	if strings.TrimSpace(stripTags(text)) == "" {
		return domain.Post{}, false, nil
	}
	dateNode := findClass(n, "date")
	if dateNode == nil {
		return domain.Post{}, false, fmt.Errorf("экспорт: у message%d нет даты", id)
	}
	postedAt, err := parseExportDate(attr(dateNode, "title"), loc)
	if err != nil {
		return domain.Post{}, false, fmt.Errorf("экспорт: message%d: %w", id, err)
	}

	reactions := 0
	if reactionsNode := findClass(n, "reactions"); reactionsNode != nil {
		for _, countNode := range findAllClass(reactionsNode, "count") {
			count, err := strconv.Atoi(strings.TrimSpace(textContent(countNode)))
			if err == nil {
				reactions += count
			}
		}
	}
	return domain.Post{
		ID: id, ChannelID: channelID, Text: text, PostedAt: postedAt, Reactions: reactions,
		CoverURL: exportPhotoPath(n),
	}, true, nil
}

func exportPhotoPath(n *html.Node) string {
	photo := findClass(n, "photo_wrap")
	if photo == nil {
		return ""
	}
	href := attr(photo, "href")
	if strings.HasPrefix(href, "photos/") && (strings.HasSuffix(strings.ToLower(href), ".jpg") || strings.HasSuffix(strings.ToLower(href), ".jpeg")) {
		return href
	}
	return ""
}

func telegramHTML(n *html.Node) string {
	var b strings.Builder
	var write func(*html.Node)
	write = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(stdhtml.EscapeString(n.Data))
			return
		}
		if n.Type != html.ElementNode {
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				write(child)
			}
			return
		}
		switch n.Data {
		case "script", "style":
			return
		case "br":
			b.WriteByte('\n')
			return
		}

		tag := ""
		switch n.Data {
		case "b", "strong":
			tag = "b"
		case "i", "em":
			tag = "i"
		case "u", "ins":
			tag = "u"
		case "s", "strike", "del":
			tag = "s"
		case "code", "pre", "blockquote":
			tag = n.Data
		case "a":
			href := attr(n, "href")
			if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "tg://") {
				b.WriteString(`<a href="` + stdhtml.EscapeString(href) + `">`)
				for child := n.FirstChild; child != nil; child = child.NextSibling {
					write(child)
				}
				b.WriteString("</a>")
			} else {
				for child := n.FirstChild; child != nil; child = child.NextSibling {
					write(child)
				}
			}
			return
		case "span":
			if hasClass(n, "spoiler") {
				tag = "tg-spoiler"
			}
		}
		if tag != "" {
			b.WriteString("<" + tag + ">")
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			write(child)
		}
		if tag != "" {
			b.WriteString("</" + tag + ">")
		}
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		write(child)
	}
	return strings.TrimSpace(b.String())
}

func parseExportDate(title string, loc *time.Location) (time.Time, error) {
	parts := strings.Split(title, ",")
	if len(parts) != 2 {
		return time.Time{}, errors.New("неизвестная дата " + strconv.Quote(title))
	}
	date := strings.Fields(strings.TrimSpace(parts[0]))
	if len(date) != 3 {
		return time.Time{}, errors.New("неизвестная дата " + strconv.Quote(title))
	}
	day, err := strconv.Atoi(date[0])
	if err != nil {
		return time.Time{}, err
	}
	year, err := strconv.Atoi(date[2])
	if err != nil {
		return time.Time{}, err
	}
	month, ok := months[strings.ToLower(date[1])]
	if !ok {
		return time.Time{}, errors.New("неизвестный месяц " + strconv.Quote(date[1]))
	}
	clock, err := time.Parse("15:04:05", strings.TrimSpace(parts[1]))
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(year, month, day, clock.Hour(), clock.Minute(), clock.Second(), 0, loc), nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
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

func findAllClass(n *html.Node, class string) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if hasClass(n, class) {
			out = append(out, n)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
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

func stripTags(s string) string {
	inTag := false
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	return stdhtml.UnescapeString(b.String())
}
