package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"postagent/telegram"
)

// onWizardMedia принимает JPG-фото или JPG-документ на шаге обложки.
func (b *Bot) onWizardMedia(ctx context.Context, m *telegram.Message) bool {
	if b.wizard == nil || b.wizard.Step != stepCover {
		return false
	}

	fileID := ""
	var declaredSize int64
	switch {
	case len(m.Photo) > 0:
		photo := m.Photo[len(m.Photo)-1] // последний вариант — самый большой
		fileID = photo.FileID
		declaredSize = photo.FileSize
	case m.Document != nil:
		doc := m.Document
		ext := strings.ToLower(filepath.Ext(doc.FileName))
		if doc.MimeType != "image/jpeg" && ext != ".jpg" && ext != ".jpeg" {
			b.wizardPrompt(ctx, "Нужен именно JPG. Пришлите фото или JPG-файл, HTTPS-ссылку либо нажмите «Пропустить обложку».", true)
			return true
		}
		fileID = doc.FileID
		declaredSize = doc.FileSize
	default:
		return false
	}

	if declaredSize > telegram.MaxCoverBytes {
		b.wizardPrompt(ctx, "Обложка больше 10 МБ. Пришлите JPG поменьше или пропустите этот шаг.", true)
		return true
	}
	b.Notify(ctx, "⏳ Загружаю обложку…")
	info, err := b.API.GetFile(ctx, fileID)
	if err != nil {
		b.coverError(ctx, err)
		return true
	}
	if info.FileSize > telegram.MaxCoverBytes {
		b.wizardPrompt(ctx, "Обложка больше 10 МБ. Пришлите JPG поменьше или пропустите этот шаг.", true)
		return true
	}
	data, err := b.API.DownloadFile(ctx, info.FilePath)
	if err != nil {
		b.coverError(ctx, err)
		return true
	}
	if len(data) < 3 || data[0] != 0xFF || data[1] != 0xD8 || data[2] != 0xFF {
		b.wizardPrompt(ctx, "Похоже, это не JPG. Пришлите JPG-фото или файл.", true)
		return true
	}

	path, err := SaveCover(data)
	if err != nil {
		b.coverError(ctx, err)
		return true
	}
	b.wizard.Course.CoverURL = "file://" + path
	b.saveCourse(ctx)
	return true
}

func (b *Bot) coverError(ctx context.Context, err error) {
	b.Notify(ctx, "Не удалось загрузить обложку: "+short(err.Error(), 400))
	b.askCourseCover(ctx)
}

// SaveCover сохраняет JPG локально и возвращает абсолютный путь.
func SaveCover(data []byte) (string, error) {
	dir := os.Getenv("COVERS_DIR")
	if dir == "" {
		dir = filepath.Join("data", "covers")
	}
	if err := os.MkdirAll(dir, 0750); err != nil {
		return "", err
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	path, err := filepath.Abs(filepath.Join(dir, hex.EncodeToString(random)+".jpg"))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return "", fmt.Errorf("сохранение обложки: %w", err)
	}
	return path, nil
}
