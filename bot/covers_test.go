package bot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveCover(t *testing.T) {
	t.Setenv("COVERS_DIR", t.TempDir())
	data := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	path, err := SaveCover(data)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(path) || filepath.Ext(path) != ".jpg" {
		t.Fatalf("unexpected path: %s", path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatalf("unexpected data: %v", got)
	}
}
