// Импорт истории из зашифрованного экспорта Telegram Desktop (TGX1).
// Пароль запрашивается локально и нигде не сохраняется.
//
//	go run ./cmd/import-export "Telegram Export .../Telegram Export.html"
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"golang.org/x/term"

	"postagent/bot"
	"postagent/history"
	"postagent/postgres"
	"postagent/tgx"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, `Использование: go run ./cmd/import-export "путь/Telegram Export.html"`)
		os.Exit(2)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1], log); err != nil {
		log.Error("импорт экспорта", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, viewerPath string, log *slog.Logger) error {
	_ = godotenv.Load()
	chatID, err := strconv.ParseInt(os.Getenv("CHAT_ID"), 10, 64)
	if err != nil {
		return errors.New("задайте числовой CHAT_ID канала в .env")
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("задайте DATABASE_URL в .env")
	}
	loc := time.UTC
	if zone := os.Getenv("TIMEZONE"); zone != "" {
		loc, err = time.LoadLocation(zone)
		if err != nil {
			return fmt.Errorf("TIMEZONE: %w", err)
		}
	}

	password := os.Getenv("EXPORT_PASSWORD") // для автоматизации; в файл не сохраняется
	if password == "" {
		fmt.Print("Пароль экспорта: ")
		raw, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			return err
		}
		password = string(raw)
	}
	archive, err := tgx.Open(viewerPath, password)
	if err != nil {
		return err
	}
	entry := archive.Entry()
	if entry == "" {
		entry = "messages.html"
	}
	raw, err := archive.ReadFile(entry)
	if err != nil {
		return err
	}
	posts, err := history.ParseDesktopHTML(raw, chatID, loc)
	if err != nil {
		return err
	}
	if len(posts) == 0 {
		return errors.New("в экспорте не найдено текстовых постов")
	}

	photos := 0
	for i := range posts {
		if posts[i].CoverURL == "" {
			continue
		}
		photo, err := archive.ReadFile(posts[i].CoverURL)
		if err != nil {
			return fmt.Errorf("чтение фото поста %d: %w", posts[i].ID, err)
		}
		path, err := bot.SaveCover(photo)
		if err != nil {
			return fmt.Errorf("сохранение фото поста %d: %w", posts[i].ID, err)
		}
		posts[i].CoverURL = "file://" + path
		photos++
	}

	db, err := postgres.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("подключение к БД: %w", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		return fmt.Errorf("миграции: %w", err)
	}
	if err := db.Posts().Import(ctx, posts); err != nil {
		return fmt.Errorf("сохранение постов: %w", err)
	}
	log.Info("история экспорта загружена", "file", viewerPath, "posts", len(posts), "photos", photos, "first", posts[0].PostedAt, "last", posts[len(posts)-1].PostedAt)
	fmt.Printf("Готово: сохранено %d текстовых постов и %d фотографий. Период: %s — %s.\n",
		len(posts), photos, posts[0].PostedAt.Format("02.01.2006"), posts[len(posts)-1].PostedAt.Format("02.01.2006"))
	return nil
}
