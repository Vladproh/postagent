package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL   string
	PublishToken  string // бот-админ группы: публикует посты
	ApprovalToken string // второй бот: общение с владельцем
	OwnerChatID   int64  // ваш Telegram ID
	DefaultChatID int64  // группа по умолчанию
	AIProvider    string // ollama или anthropic
	AIKey         string
	AIModel       string
	AIBaseURL     string // например http://localhost:11434/v1 для локальной Ollama
	Schedule      string // "10:00,19:00"; пусто — без автогенерации
	Location      *time.Location
	AutoPublish   bool
	Port          string // если задан — поднимаем /healthz (для Render Web Service)

	SourceDomain string // домен витрины карточек, например shop.example.ru; пусто — витрина отключена
	ButtonURL    string // куда ведёт кнопка карточки
	ButtonText   string // надпись кнопки; пусто — «Купить»
	BindChatID   int64  // чат форума для /bind; 0 — любая группа, где бот админ
}

func Load() (Config, error) {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("AI_PROVIDER")))
	if provider == "" {
		provider = "ollama"
	}
	c := Config{
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		PublishToken:  os.Getenv("BOT_TOKEN"),
		ApprovalToken: os.Getenv("APPROVAL_BOT_TOKEN"),
		AIProvider:    provider,
		Schedule:      os.Getenv("SCHEDULE"),
		AutoPublish:   strings.EqualFold(os.Getenv("AUTO_PUBLISH"), "true"),
		Port:          os.Getenv("PORT"),
		SourceDomain:  os.Getenv("SOURCE_DOMAIN"),
		ButtonURL:     strings.TrimSpace(os.Getenv("BUTTON_URL")),
		ButtonText:    strings.TrimSpace(os.Getenv("BUTTON_TEXT")),
	}

	keyLabel := "OLLAMA_API_KEY (или API_KEY)"
	switch provider {
	case "ollama":
		c.AIKey = firstEnv("OLLAMA_API_KEY", "API_KEY")
		c.AIModel = firstEnv("OLLAMA_MODEL")
		c.AIBaseURL = firstEnv("OLLAMA_BASE_URL")
		if c.AIModel == "" {
			c.AIModel = "qwen2.5:3b"
		}
	case "anthropic":
		keyLabel = "ANTHROPIC_API_KEY (или API_KEY)"
		c.AIKey = firstEnv("ANTHROPIC_API_KEY", "API_KEY")
		c.AIModel = firstEnv("ANTHROPIC_MODEL")
		if c.AIModel == "" {
			c.AIModel = "claude-sonnet-4-5"
		}
	default:
		return c, fmt.Errorf("AI_PROVIDER должен быть ollama или anthropic, получено %q", provider)
	}

	var missing []string
	for _, kv := range [][2]string{
		{"DATABASE_URL", c.DatabaseURL},
		{"BOT_TOKEN", c.PublishToken},
		{"APPROVAL_BOT_TOKEN", c.ApprovalToken},
		{keyLabel, c.AIKey},
	} {
		if kv[1] == "" {
			missing = append(missing, kv[0])
		}
	}

	var err error
	if c.OwnerChatID, err = strconv.ParseInt(os.Getenv("OWNER_CHAT_ID"), 10, 64); err != nil {
		missing = append(missing, "OWNER_CHAT_ID (число)")
	}
	if c.DefaultChatID, err = strconv.ParseInt(os.Getenv("CHAT_ID"), 10, 64); err != nil {
		missing = append(missing, "CHAT_ID (число, с минусом)")
	}
	if raw := strings.TrimSpace(os.Getenv("BIND_CHAT_ID")); raw != "" {
		if c.BindChatID, err = strconv.ParseInt(raw, 10, 64); err != nil {
			missing = append(missing, "BIND_CHAT_ID (число, например -1001234567890)")
		}
	}
	if len(missing) > 0 {
		return c, fmt.Errorf("не заданы переменные окружения: %s", strings.Join(missing, ", "))
	}

	if c.ButtonURL != "" &&
		!strings.HasPrefix(c.ButtonURL, "http://") && !strings.HasPrefix(c.ButtonURL, "https://") {
		return c, fmt.Errorf("BUTTON_URL должен начинаться с http:// или https://, получено %q", c.ButtonURL)
	}

	tz := os.Getenv("TIMEZONE")
	if tz == "" {
		tz = "Europe/Moscow"
	}
	if c.Location, err = time.LoadLocation(tz); err != nil {
		return c, fmt.Errorf("TIMEZONE %q: %w", tz, err)
	}
	return c, nil
}

func firstEnv(names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return ""
}
