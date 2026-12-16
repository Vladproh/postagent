package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const MaxCoverBytes = 10 << 20 // 10 МБ

func IsLocalCover(photoURL string) bool {
	return strings.HasPrefix(photoURL, "file://")
}

func localCoverPath(photoURL string) (string, error) {
	if !IsLocalCover(photoURL) {
		return "", errors.New("not a local cover")
	}
	path := strings.TrimPrefix(photoURL, "file://")
	if !filepath.IsAbs(path) {
		return "", errors.New("local cover must contain an absolute path")
	}
	return path, nil
}

type FileInfo struct {
	FileID   string `json:"file_id"`
	FileSize int64  `json:"file_size"`
	FilePath string `json:"file_path"`
}

func (a *API) GetFile(ctx context.Context, fileID string) (FileInfo, error) {
	res, err := a.Call(ctx, "getFile", map[string]any{"file_id": fileID})
	if err != nil {
		return FileInfo{}, err
	}
	var info FileInfo
	if err := json.Unmarshal(res, &info); err != nil {
		return FileInfo{}, fmt.Errorf("getFile: parse: %w", err)
	}
	if info.FilePath == "" {
		return FileInfo{}, errors.New("getFile: empty file_path")
	}
	return info, nil
}

// DownloadFile скачивает файл с ограничением размера и не раскрывает токен в ошибках.
func (a *API) DownloadFile(ctx context.Context, filePath string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.telegram.org/file/bot"+a.token+"/"+filePath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("telegram downloadFile: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram downloadFile: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxCoverBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxCoverBytes {
		return nil, fmt.Errorf("файл больше %d МБ", MaxCoverBytes/(1<<20))
	}
	return data, nil
}

func (a *API) sendPhotoFile(ctx context.Context, chatID, threadID int64, photoURL, caption, parseMode string, markup any) (int64, error) {
	path, err := localCoverPath(photoURL)
	if err != nil {
		return 0, err
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("open cover: %w", err)
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return 0, err
	}
	if stat.Size() > MaxCoverBytes {
		return 0, fmt.Errorf("обложка больше %d МБ", MaxCoverBytes/(1<<20))
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := map[string]string{
		"chat_id": fmt.Sprint(chatID),
		"caption": caption,
	}
	if threadID > 1 {
		fields["message_thread_id"] = fmt.Sprint(threadID)
	}
	if parseMode != "" {
		fields["parse_mode"] = parseMode
	}
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			return 0, err
		}
	}
	if markup != nil {
		raw, err := json.Marshal(markup)
		if err != nil {
			return 0, err
		}
		if err := writer.WriteField("reply_markup", string(raw)); err != nil {
			return 0, err
		}
	}
	part, err := writer.CreateFormFile("photo", filepath.Base(path))
	if err != nil {
		return 0, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return 0, err
	}
	if err := writer.Close(); err != nil {
		return 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+"sendPhoto", &body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := a.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, fmt.Errorf("telegram sendPhoto: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out apiResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return 0, fmt.Errorf("telegram sendPhoto: bad response (status %d)", resp.StatusCode)
	}
	if !out.OK {
		return 0, &APIError{Method: "sendPhoto", Code: resp.StatusCode, Description: out.Description}
	}
	return messageID(out.Result)
}
