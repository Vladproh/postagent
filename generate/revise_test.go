package generate

import (
	"context"
	"strings"
	"testing"

	"postagent/domain"
)

type revisionDrafts struct{ draft domain.Draft }

func (r *revisionDrafts) Create(_ context.Context, d domain.Draft) (domain.Draft, error) {
	return d, nil
}
func (r *revisionDrafts) Get(context.Context, int64) (domain.Draft, error)           { return r.draft, nil }
func (r *revisionDrafts) SetStatus(context.Context, int64, domain.DraftStatus) error { return nil }
func (r *revisionDrafts) SetPublished(context.Context, int64, int64) error           { return nil }
func (r *revisionDrafts) UpdateText(_ context.Context, _ int64, text string) error {
	r.draft.Text = text
	return nil
}
func (r *revisionDrafts) UpdateDestination(context.Context, int64, int64, int64) error { return nil }
func (r *revisionDrafts) Recent(context.Context, int64, int) ([]domain.Draft, error)   { return nil, nil }

func TestReviseRemovesHashtagWithoutLLM(t *testing.T) {
	repo := &revisionDrafts{draft: domain.Draft{
		ID: 49, Status: domain.DraftPending,
		Text: "<b>Курс</b>\n\n<i>Описание</i>\n\n#кондитерка #зефир",
	}}
	llm := &fakeLLM{}
	service := &Service{Drafts: repo, LLM: llm}
	draft, err := service.Revise(context.Background(), 49, "убери хештег зефир")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(draft.Text, "#зефир") || !strings.Contains(draft.Text, "#кондитерка") {
		t.Fatalf("unexpected revised text: %q", draft.Text)
	}
	if repo.draft.Text != draft.Text {
		t.Fatal("updated text was not persisted")
	}
	if len(llm.prompts) != 0 {
		t.Fatal("LLM was called for a deterministic hashtag removal")
	}
}

func TestCloseUnclosedTags(t *testing.T) {
	text := closeUnclosedTags("<b>Заголовок</b>\n<i>Описание")
	if problem := checkText(text, 1000); problem != "" {
		t.Fatalf("repaired HTML is invalid: %s; text=%q", problem, text)
	}
	if !strings.HasSuffix(text, "</i>") {
		t.Fatalf("missing closing tag: %q", text)
	}
}
