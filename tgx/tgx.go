// Пакет tgx читает зашифрованный экспорт Telegram Desktop формата TGX1.
// Расшифровка выполняется локально по алгоритму штатного HTML-просмотрщика.
package tgx

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
)

const tagLength = 32

var (
	magic     = []byte("TGX1")
	chunkWrap = regexp.MustCompile(`(?s)^tgx\("[0-9a-f]+",[0-9]+,"([^"]+)"\);?\s*$`)
)

type config struct {
	Format int    `json:"format"`
	Export string `json:"export"`
	Index  struct {
		ID     string `json:"id"`
		Chunks int    `json:"chunks"`
	} `json:"index"`
	KDF struct {
		Salt       string `json:"salt"`
		Check      string `json:"check"`
		Iterations int    `json:"iterations"`
	} `json:"kdf"`
}

type File struct {
	Path   string
	ID     string
	Size   int64
	Chunks int
}

type diskIndex struct {
	V     int                 `json:"v"`
	Entry string              `json:"entry"`
	Files [][]json.RawMessage `json:"files"`
}

type Archive struct {
	root     string
	exportID []byte
	enc      []byte
	mac      []byte
	files    map[string]File
	entry    string
}

// Open проверяет пароль и расшифровывает индекс экспорта.
func Open(viewerPath, password string) (*Archive, error) {
	raw, err := os.ReadFile(viewerPath)
	if err != nil {
		return nil, err
	}
	cfg, err := parseConfig(raw)
	if err != nil {
		return nil, err
	}
	if cfg.Format != 1 || cfg.KDF.Iterations < 1 || cfg.Index.Chunks < 1 {
		return nil, errors.New("tgx: неподдерживаемый формат экспорта")
	}
	exportID, err := hex.DecodeString(cfg.Export)
	if err != nil || len(exportID) != 16 {
		return nil, errors.New("tgx: некорректный ID экспорта")
	}
	salt, err := base64.StdEncoding.DecodeString(cfg.KDF.Salt)
	if err != nil {
		return nil, fmt.Errorf("tgx: salt: %w", err)
	}

	password = norm.NFC.String(strings.TrimSpace(password))
	master := pbkdf2.Key([]byte(password), salt, cfg.KDF.Iterations, 32, sha256.New)
	enc := hmacSHA256(master, append([]byte("TGX1 encryption key"), 1))
	mac := hmacSHA256(master, append([]byte("TGX1 authentication key"), 1))
	for i := range master {
		master[i] = 0
	}

	check, err := hex.DecodeString(cfg.KDF.Check)
	if err != nil {
		return nil, fmt.Errorf("tgx: password check: %w", err)
	}
	if !hmac.Equal(hmacSHA256(mac, append([]byte("TGX1 password check"), exportID...)), check) {
		return nil, errors.New("tgx: неверный пароль экспорта")
	}

	a := &Archive{root: filepath.Dir(viewerPath), exportID: exportID, enc: enc, mac: mac}
	indexFile := File{ID: cfg.Index.ID, Chunks: cfg.Index.Chunks}
	indexRaw, err := a.readFile(indexFile)
	if err != nil {
		return nil, fmt.Errorf("tgx: чтение индекса: %w", err)
	}
	var index diskIndex
	if err := json.Unmarshal(indexRaw, &index); err != nil {
		return nil, fmt.Errorf("tgx: индекс: %w", err)
	}
	if index.V != 1 {
		return nil, errors.New("tgx: неподдерживаемая версия индекса")
	}
	a.entry = index.Entry
	a.files = make(map[string]File, len(index.Files))
	for _, row := range index.Files {
		if len(row) < 4 {
			continue
		}
		var f File
		if json.Unmarshal(row[0], &f.Path) != nil || json.Unmarshal(row[1], &f.ID) != nil ||
			json.Unmarshal(row[2], &f.Size) != nil || json.Unmarshal(row[3], &f.Chunks) != nil {
			continue
		}
		if f.ID == "" || f.Chunks < 1 || f.Size < 0 {
			continue
		}
		a.files[norm.NFC.String(f.Path)] = f
	}
	return a, nil
}

func (a *Archive) Files() []File {
	out := make([]File, 0, len(a.files))
	for _, f := range a.files {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func (a *Archive) Entry() string { return a.entry }

func (a *Archive) ReadFile(path string) ([]byte, error) {
	f, ok := a.files[norm.NFC.String(path)]
	if !ok {
		return nil, fmt.Errorf("tgx: файл %q не найден в экспорте", path)
	}
	return a.readFile(f)
}

func (a *Archive) readFile(f File) ([]byte, error) {
	var out []byte
	if f.Size > 0 {
		out = make([]byte, 0, f.Size)
	}
	for n := 0; n < f.Chunks; n++ {
		part, err := a.openChunk(f.ID, n, n == f.Chunks-1)
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	if f.Size > 0 && int64(len(out)) != f.Size {
		return nil, fmt.Errorf("tgx: %s: размер %d вместо %d", f.Path, len(out), f.Size)
	}
	return out, nil
}

func (a *Archive) openChunk(id string, n int, last bool) ([]byte, error) {
	path := filepath.Join(a.root, "data", id[:2], fmt.Sprintf("%s.%d.js", id, n))
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("tgx: часть %s.%d: %w", id, n, err)
	}
	match := chunkWrap.FindSubmatch(raw)
	if match == nil {
		return nil, fmt.Errorf("tgx: часть %s.%d повреждена", id, n)
	}
	data, err := base64.StdEncoding.DecodeString(string(match[1]))
	if err != nil || len(data) < 16+tagLength {
		return nil, fmt.Errorf("tgx: часть %s.%d повреждена", id, n)
	}
	tagStart := len(data) - tagLength
	signed := make([]byte, 33+tagStart)
	copy(signed, magic)
	copy(signed[4:], a.exportID)
	idBytes, err := hex.DecodeString(id)
	if err != nil || len(idBytes) != 8 {
		return nil, errors.New("tgx: некорректный ID части")
	}
	copy(signed[20:], idBytes)
	binary.BigEndian.PutUint32(signed[28:32], uint32(n))
	if last {
		signed[32] = 1
	}
	copy(signed[33:], data[:tagStart])
	if !hmac.Equal(hmacSHA256(a.mac, signed), data[tagStart:]) {
		return nil, fmt.Errorf("tgx: часть %s.%d не прошла проверку подлинности", id, n)
	}
	for _, b := range data[8:16] {
		if b != 0 {
			return nil, errors.New("tgx: повреждённый счётчик шифрования")
		}
	}
	block, err := aes.NewCipher(a.enc)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, tagStart-16)
	cipher.NewCTR(block, data[:16]).XORKeyStream(plain, data[16:tagStart])
	return plain, nil
}

func parseConfig(raw []byte) (config, error) {
	doc, err := html.Parse(strings.NewReader(string(raw)))
	if err != nil {
		return config{}, err
	}
	var find func(*html.Node) string
	find = func(n *html.Node) string {
		if n.Type == html.ElementNode && n.Data == "script" {
			for _, attr := range n.Attr {
				if attr.Key == "id" && attr.Val == "tgx-config" && n.FirstChild != nil {
					return n.FirstChild.Data
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if found := find(child); found != "" {
				return found
			}
		}
		return ""
	}
	text := find(doc)
	if text == "" {
		return config{}, errors.New("tgx: в HTML нет tgx-config; это не зашифрованный экспорт Telegram")
	}
	var cfg config
	if err := json.Unmarshal([]byte(text), &cfg); err != nil {
		return config{}, fmt.Errorf("tgx: config: %w", err)
	}
	return cfg, nil
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write(data)
	return h.Sum(nil)
}
