// Разовый импорт существующей истории канала через MTProto (user account).
//
// В .env нужны DATABASE_URL, CHAT_ID, TELEGRAM_API_ID и TELEGRAM_API_HASH.
// Последние два получают на https://my.telegram.org → API development tools.
// Номер телефона, код входа и пароль 2FA команда спросит в терминале.
//
//	go run ./cmd/history -limit 200  # только 200 последних сообщений
//	go run ./cmd/history             # вся доступная история
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/gotd/contrib/middleware/floodwait"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/joho/godotenv"
	"golang.org/x/term"

	"postagent/history"
	"postagent/postgres"
)

func main() {
	limit := flag.Int("limit", 0, "сколько последних сообщений загрузить; 0 — вся история")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, *limit, log); err != nil {
		if errors.Is(err, context.Canceled) {
			log.Info("импорт остановлен")
			return
		}
		log.Error("импорт истории", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, limit int, log *slog.Logger) error {
	_ = godotenv.Load()
	apiID, err := strconv.Atoi(os.Getenv("TELEGRAM_API_ID"))
	if err != nil || apiID <= 0 {
		return errors.New("задайте числовой TELEGRAM_API_ID в .env (my.telegram.org)")
	}
	apiHash := strings.TrimSpace(os.Getenv("TELEGRAM_API_HASH"))
	if apiHash == "" {
		return errors.New("задайте TELEGRAM_API_HASH в .env (my.telegram.org)")
	}
	chatID, err := strconv.ParseInt(os.Getenv("CHAT_ID"), 10, 64)
	if err != nil {
		return errors.New("задайте числовой CHAT_ID канала в .env")
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("задайте DATABASE_URL в .env")
	}
	sessionPath := os.Getenv("TELEGRAM_SESSION")
	if sessionPath == "" {
		sessionPath = filepath.Join(".telegram", "session.json")
	}
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0700); err != nil {
		return fmt.Errorf("каталог сессии: %w", err)
	}

	db, err := postgres.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("подключение к БД: %w", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		return fmt.Errorf("миграции: %w", err)
	}

	waiter := floodwait.NewWaiter().WithCallback(func(ctx context.Context, wait floodwait.FloodWait) {
		log.Warn("Telegram просит паузу, продолжу автоматически", "wait", wait.Duration)
	})
	client := telegram.NewClient(apiID, apiHash, telegram.Options{
		NoUpdates:      true,
		SessionStorage: &telegram.FileSessionStorage{Path: sessionPath},
		Middlewares:    []telegram.Middleware{waiter},
	})
	flow := auth.NewFlow(&terminalAuth{
		phone:  strings.TrimSpace(os.Getenv("TELEGRAM_PHONE")),
		reader: bufio.NewReader(os.Stdin),
	}, auth.SendCodeOptions{})

	importer := &history.Importer{Store: db.Posts(), Log: log}
	return waiter.Run(ctx, func(ctx context.Context) error {
		return client.Run(ctx, func(ctx context.Context) error {
			if err := client.Auth().IfNecessary(ctx, flow); err != nil {
				return fmt.Errorf("авторизация: %w", err)
			}
			self, err := client.Self(ctx)
			if err != nil {
				return fmt.Errorf("проверка аккаунта: %w", err)
			}
			log.Info("авторизовано", "user_id", self.ID, "session", sessionPath)

			stats, err := importer.Import(ctx, client.API(), chatID, limit)
			if err != nil {
				return err
			}
			log.Info("история загружена", "messages", stats.Seen, "posts", stats.Imported)
			fmt.Printf("Готово: обработано %d сообщений, сохранено %d текстовых постов.\n", stats.Seen, stats.Imported)
			return nil
		})
	})
}

// terminalAuth запрашивает данные входа только локально, в терминале.
type terminalAuth struct {
	phone  string
	reader *bufio.Reader
}

func (a *terminalAuth) Phone(context.Context) (string, error) {
	if a.phone != "" {
		return a.phone, nil
	}
	fmt.Print("Номер телефона в международном формате (например +79123456789): ")
	return a.readLine()
}

func (a *terminalAuth) Code(context.Context, *tg.AuthSentCode) (string, error) {
	fmt.Print("Код из Telegram: ")
	return a.readLine()
}

func (a *terminalAuth) Password(context.Context) (string, error) {
	fmt.Print("Пароль двухфакторной аутентификации: ")
	password, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	return strings.TrimSpace(string(password)), err
}

func (a *terminalAuth) SignUp(context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, errors.New("регистрация нового аккаунта не поддерживается")
}

func (a *terminalAuth) AcceptTermsOfService(_ context.Context, tos tg.HelpTermsOfService) error {
	return &auth.SignUpRequired{TermsOfService: tos}
}

func (a *terminalAuth) readLine() (string, error) {
	line, err := a.reader.ReadString('\n')
	return strings.TrimSpace(line), err
}
