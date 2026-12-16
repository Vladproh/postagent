package history

import (
	"testing"
	"time"
)

func TestParseDesktopHTML(t *testing.T) {
	raw := `<html><body><div class="history">
<div class="message service" id="message1"><div class="body details">Канал создан</div></div>
<div class="message default clearfix" id="message49"><div class="body">
<div class="pull_right date details" title="26 октября 2026, 03:33:18">edited 03:33</div>
<a class="photo_wrap clearfix pull_left" href="photos/photo_49_0.jpg"><img class="photo" src="photos/photo_49_0.jpg"></a>
<div class="text">🔥 <strong>Важно</strong><br><a href="https://example.com">Ссылка</a> &amp; текст
<blockquote>Цитата</blockquote><span class="spoiler hidden">Секрет</span></div>
<div class="reactions"><span class="reaction"><span class="count">3</span></span><span class="reaction"><span class="count">2</span></span></div>
</div></div>
<div class="message default clearfix" id="message50"><div class="body">
<div class="pull_right date details" title="26 October 2026, 04:00:00">04:00</div>
<a class="photo_wrap" href="photos/photo.jpg"><img src="photos/photo.jpg"></a>
</div></div>
</div></body></html>`

	posts, err := ParseDesktopHTML([]byte(raw), -1001, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 1 {
		t.Fatalf("got %d posts, want 1", len(posts))
	}
	p := posts[0]
	if p.ID != 49 || p.ChannelID != -1001 || p.Reactions != 5 || p.CoverURL != "photos/photo_49_0.jpg" {
		t.Fatalf("unexpected post: %+v", p)
	}
	wantText := `🔥 <b>Важно</b>
<a href="https://example.com">Ссылка</a> &amp; текст
<blockquote>Цитата</blockquote><tg-spoiler>Секрет</tg-spoiler>`
	if p.Text != wantText {
		t.Fatalf("text:\n%q\nwant:\n%q", p.Text, wantText)
	}
	if p.PostedAt.Year() != 2026 || p.PostedAt.Month() != time.October || p.PostedAt.Hour() != 3 {
		t.Fatalf("unexpected date: %v", p.PostedAt)
	}
}

func TestParseExportDateEnglish(t *testing.T) {
	got, err := parseExportDate("1 November 2026, 01:03:21", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if got.Day() != 1 || got.Month() != time.November || got.Hour() != 1 {
		t.Fatalf("unexpected date: %v", got)
	}
}
