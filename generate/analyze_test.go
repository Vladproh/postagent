package generate

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeLLM struct {
	responses []string
	prompts   []string
}

func (f *fakeLLM) Complete(_ context.Context, _, user string) (string, error) {
	f.prompts = append(f.prompts, user)
	if len(f.responses) == 0 {
		return "", fmt.Errorf("no fake response")
	}
	response := f.responses[0]
	f.responses = f.responses[1:]
	return response, nil
}

func TestAnalyzeCourseAndSuggestNames(t *testing.T) {
	pageText := "Практический курс для начинающих. Двадцать уроков, домашние задания и обратная связь от преподавателя. Вы научитесь работать с основными инструментами."
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><head><style>hidden-style</style><script>hidden-script</script></head><body><h1>Курс</h1><p>%s</p></body></html>`, pageText)
	}))
	defer server.Close()

	llm := &fakeLLM{responses: []string{
		`{"description":"Курс для начинающих с уроками и обратной связью.","names":["Первый","Второй","Третий","Четвёртый","Пятый"]}`,
		`{"names":["Шестой","Седьмой","Восьмой","Девятый","Десятый"]}`,
	}}
	service := &Service{LLM: llm}
	analysis, err := service.AnalyzeCourse(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if analysis.Description == "" || len(analysis.Names) != 5 {
		t.Fatalf("unexpected analysis: %+v", analysis)
	}
	if strings.Contains(llm.prompts[0], "hidden-script") || strings.Contains(llm.prompts[0], "hidden-style") {
		t.Fatal("script or style leaked into page text")
	}

	names, err := service.SuggestCourseNames(context.Background(), analysis.Description, analysis.Names)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 5 || names[0] != "Шестой" {
		t.Fatalf("unexpected names: %v", names)
	}
	if !strings.Contains(llm.prompts[1], "Первый") {
		t.Fatal("previous names were not excluded")
	}
}

func TestNormalizeNames(t *testing.T) {
	got := normalizeNames([]string{" Один ", "один", "Два", "Три"}, []string{"Два"})
	if len(got) != 2 || got[0] != "Один" || got[1] != "Три" {
		t.Fatalf("unexpected normalized names: %v", got)
	}
}
