package bot

import (
	"strings"
	"testing"
)

func TestTopicChoiceTextExplainsBinding(t *testing.T) {
	text := topicChoiceText("culinary")
	for _, want := range []string{"ещё НЕ опубликован", "/bind culinary", "Кулинария"} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt does not contain %q: %s", want, text)
		}
	}
}
