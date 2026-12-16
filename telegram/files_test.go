package telegram

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"postagent/domain"
)

func TestSendPhotoWithThreadUploadsLocalJPG(t *testing.T) {
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x01, 0x02}
	path := filepath.Join(t.TempDir(), "cover.jpg")
	if err := os.WriteFile(path, jpeg, 0600); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		if r.FormValue("chat_id") != "-1001" || r.FormValue("message_thread_id") != "42" {
			t.Fatalf("unexpected fields: %+v", r.MultipartForm.Value)
		}
		file, _, err := r.FormFile("photo")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		got, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(jpeg) {
			t.Fatalf("unexpected JPEG: %v", got)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":99}}`)
	}))
	defer server.Close()

	api := &API{base: server.URL + "/", http: server.Client()}
	id, err := api.SendPhotoWithThread(context.Background(), -1001, 42, "file://"+path, "caption", "HTML", nil)
	if err != nil {
		t.Fatal(err)
	}
	if id != 99 {
		t.Fatalf("message id = %d", id)
	}
}

func TestValidateDraftAllowsLocalCover(t *testing.T) {
	d := domain.Draft{ChannelID: -1001, Text: "text", CoverURL: "file:///tmp/cover.jpg"}
	if err := ValidateDraft(d); err != nil {
		t.Fatal(err)
	}
}
