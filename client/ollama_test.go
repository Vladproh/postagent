package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOllamaComplete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Fatalf("unexpected authorization header: %q", got)
		}
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req.Model != "glm-5.3-flash" || req.Stream {
			t.Fatalf("unexpected request: %+v", req)
		}
		if len(req.Messages) != 2 || req.Messages[0].Role != "system" || req.Messages[1].Role != "user" {
			t.Fatalf("unexpected messages: %+v", req.Messages)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"готово"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()

	c := NewOllama("test-key", "glm-5.3-flash")
	c.BaseURL = server.URL + "/v1"
	c.HTTP = server.Client()
	got, err := c.Complete(context.Background(), "система", "пользователь")
	if err != nil {
		t.Fatal(err)
	}
	if got != "готово" {
		t.Fatalf("got %q", got)
	}
}

func TestOllamaCompleteError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Unauthorized"}}`))
	}))
	defer server.Close()

	c := NewOllama("bad-key", "glm-5.3-flash")
	c.BaseURL = server.URL
	c.HTTP = server.Client()
	if _, err := c.Complete(context.Background(), "", "test"); err == nil {
		t.Fatal("expected authentication error")
	}
}
