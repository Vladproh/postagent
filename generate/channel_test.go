package generate

import (
	"context"
	"strings"
	"testing"

	"postagent/domain"
)

type channelLLM struct {
	system string
	user   string
}

func (f *channelLLM) Complete(_ context.Context, system, user string) (string, error) {
	f.system, f.user = system, user
	return `<b>Новый пост</b>`, nil
}

type channelPosts struct{}

func (channelPosts) Upsert(context.Context, []domain.Post) error              { return nil }
func (channelPosts) UpdateReactions(context.Context, int64, int64, int) error { return nil }
func (channelPosts) TopByEngagement(context.Context, int64, int) ([]domain.Post, error) {
	return []domain.Post{{Text: "Лучший старый пост"}}, nil
}
func (channelPosts) Recent(context.Context, int64, int) ([]domain.Post, error) {
	return []domain.Post{{Text: "Последняя старая тема"}}, nil
}
func (channelPosts) RandomCover(context.Context, int64) (string, error) {
	return "file:///tmp/channel-cover.jpg", nil
}

type channelStyles struct{}

func (channelStyles) Get(context.Context, int64) (domain.StyleProfile, error) {
	return domain.StyleProfile{Summary: "Коротко и дружелюбно"}, nil
}
func (channelStyles) Save(context.Context, domain.StyleProfile) error { return nil }

type channelDrafts struct{ created domain.Draft }

func (r *channelDrafts) Create(_ context.Context, d domain.Draft) (domain.Draft, error) {
	d.ID = 1
	r.created = d
	return d, nil
}
func (*channelDrafts) Get(context.Context, int64) (domain.Draft, error)           { return domain.Draft{}, nil }
func (*channelDrafts) SetStatus(context.Context, int64, domain.DraftStatus) error { return nil }
func (*channelDrafts) SetPublished(context.Context, int64, int64) error           { return nil }
func (*channelDrafts) UpdateText(context.Context, int64, string) error            { return nil }
func (*channelDrafts) UpdateDestination(context.Context, int64, int64, int64) error {
	return nil
}
func (*channelDrafts) Recent(context.Context, int64, int) ([]domain.Draft, error) {
	return []domain.Draft{{Text: "Недавний черновик"}}, nil
}

type channelCourses struct{}

func (channelCourses) Get(context.Context, int64) (domain.Course, error) { return domain.Course{}, nil }
func (channelCourses) Create(_ context.Context, c domain.Course) (domain.Course, error) {
	return c, nil
}
func (channelCourses) List(context.Context) ([]domain.Course, error) {
	return []domain.Course{
		{Name: "Йога для двоих", Category: "Йога", Description: "Шесть мягких тренировок для пары", Price: "248 ₽"},
		{Name: "Йога для двоих", Category: "Йога", Description: "Дубликат тестовой карточки"},
		{Name: "Кондитерская практика", Category: "Кондитерские изделия", Description: "Практика приготовления десертов"},
	}, nil
}

func TestGenerateAutoUsesCourseCatalog(t *testing.T) {
	llm := &channelLLM{}
	service := &Service{
		Posts: channelPosts{}, Styles: channelStyles{}, Drafts: &channelDrafts{}, Courses: channelCourses{},
		LLM: llm, DefaultChatID: -1001,
	}
	if _, err := service.GenerateAuto(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Каталог курсов", "Йога для двоих", "Шесть мягких тренировок для пары", "248 ₽", "Кондитерская практика"} {
		if !strings.Contains(llm.user, want) {
			t.Errorf("prompt does not contain %q", want)
		}
	}
	if got := strings.Count(llm.user, "Йога для двоих"); got != 1 {
		t.Fatalf("duplicate course was not removed: %d occurrences", got)
	}
}

func TestGenerateAutoUsesChannelWithoutCourses(t *testing.T) {
	llm := &channelLLM{}
	drafts := &channelDrafts{}
	service := &Service{
		Posts: channelPosts{}, Styles: channelStyles{}, Drafts: drafts,
		LLM: llm, DefaultChatID: -1001,
		// Courses намеренно nil: генерация должна работать и без каталога.
	}
	draft, err := service.GenerateAuto(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if draft.ChannelID != -1001 || draft.CourseID != 0 || draft.ButtonURL != "" || draft.CoverURL != "file:///tmp/channel-cover.jpg" {
		t.Fatalf("unexpected draft: %+v", draft)
	}
	for _, want := range []string{"Коротко и дружелюбно", "Лучший старый пост", "Последняя старая тема", "Недавний черновик"} {
		if !strings.Contains(llm.user, want) {
			t.Errorf("prompt does not contain %q", want)
		}
	}
	if !strings.Contains(llm.system, "поддерживать канал живым") {
		t.Fatalf("unexpected system prompt: %s", llm.system)
	}
}
