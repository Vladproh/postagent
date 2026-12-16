// Агент: читает посты канала/группы, готовит черновики через LLM,
// присылает их владельцу на согласование и публикует по кнопке или по расписанию.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // часовые пояса внутри бинарника (нужно для контейнеров)

	"github.com/joho/godotenv"

	"postagent/bot"
	"postagent/catalog"
	"postagent/client"
	"postagent/config"
	"postagent/generate"
	"postagent/ingest"
	"postagent/ports"
	"postagent/postgres"
	"postagent/schedule"
	"postagent/telegram"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))

	_ = godotenv.Load() // локально берём переменные из .env; на сервере их задаёт окружение
	cfg, err := config.Load()
	if err != nil {
		log.Error("конфигурация", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("подключение к БД", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		log.Error("миграции", "err", err)
		os.Exit(1)
	}

	ollama := client.NewOllama(cfg.AIKey, cfg.AIModel)
	if cfg.AIBaseURL != "" {
		ollama.BaseURL = cfg.AIBaseURL
	}
	var llm ports.LLM = ollama
	if cfg.AIProvider == "anthropic" {
		llm = client.New(cfg.AIKey, cfg.AIModel)
	}

	gen := &generate.Service{
		Posts:         db.Posts(),
		Styles:        db.Styles(),
		Drafts:        db.Drafts(),
		Courses:       db.Courses(),
		LLM:           llm,
		DefaultChatID: cfg.DefaultChatID,
	}

	// Настройки витрины карточек: домен источника, кнопка под карточкой
	// и чат форума для /bind приходят из .env и не требуют правок кода.
	shop := catalog.Options{
		SourceDomain: cfg.SourceDomain,
		ButtonURL:    cfg.ButtonURL,
		ButtonText:   cfg.ButtonText,
	}

	tgBot := &bot.Bot{
		API:         telegram.NewAPI(cfg.ApprovalToken),
		Owner:       cfg.OwnerChatID,
		DefaultChat: cfg.DefaultChatID,
		Gen:         gen,
		Drafts:      db.Drafts(),
		Courses:     db.Courses(),
		Styles:      db.Styles(),
		Topics:      db.TopicRoutes(),
		Publisher:   telegram.NewPublisher(cfg.PublishToken),
		Log:         log,
		Catalog:     shop,
		BindChatID:  cfg.BindChatID,
	}

	// Сбор постов канала идёт по токену публикующего бота (он админ канала).
	// У одного бота getUpdates может вызывать только один поллер, поэтому
	// бот согласования (owner) и бот-публикатор (канал) должны быть разными.
	if cfg.ApprovalToken != cfg.PublishToken {
		courseBot := &bot.Bot{
			API:         telegram.NewAPI(cfg.PublishToken),
			Owner:       cfg.OwnerChatID,
			DefaultChat: cfg.DefaultChatID,
			Gen:         gen,
			Drafts:      db.Drafts(),
			Courses:     db.Courses(),
			Styles:      db.Styles(),
			Topics:      db.TopicRoutes(),
			Publisher:   telegram.NewPublisher(cfg.PublishToken),
			Log:         log,
			Catalog:     shop,
			BindChatID:  cfg.BindChatID,
			CourseMode:  true,
		}
		poller := &ingest.Poller{
			API:     telegram.NewAPI(cfg.PublishToken),
			Posts:   db.Posts(),
			Handler: courseBot,
			Log:     log,
		}
		go poller.Run(ctx)
		log.Info("сбор постов канала включён")
	} else {
		log.Warn("BOT_TOKEN и APPROVAL_BOT_TOKEN одинаковые: сбор постов канала выключен, заведите второго бота")
	}

	if cfg.Port != "" {
		go serveHealth(cfg.Port, log)
	}

	if cfg.Schedule != "" {
		slots, err := schedule.Parse(cfg.Schedule)
		if err != nil {
			log.Error("SCHEDULE", "err", err)
			os.Exit(1)
		}
		go schedule.Run(ctx, cfg.Location, slots, scheduledJob(gen, tgBot, cfg.AutoPublish, log))
		log.Info("расписание включено", "slots", cfg.Schedule, "tz", cfg.Location.String(), "auto_publish", cfg.AutoPublish)
	}

	log.Info("генерация настроена", "provider", cfg.AIProvider, "model", cfg.AIModel, "base_url", ollama.BaseURL)
	log.Info("бот запущен")
	if err := tgBot.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("бот остановлен", "err", err)
		os.Exit(1)
	}
	log.Info("остановлено")
}

// scheduledJob: по расписанию создаёт черновик и либо присылает на согласование, либо публикует сам.
func scheduledJob(gen *generate.Service, b *bot.Bot, autoPublish bool, log *slog.Logger) func(context.Context) {
	return func(ctx context.Context) {
		d, err := gen.GenerateAuto(ctx)
		if err != nil {
			log.Error("автогенерация", "err", err)
			b.Notify(ctx, "⚠️ Автогенерация не удалась: "+err.Error())
			return
		}
		if autoPublish {
			msgID, err := b.Publish(ctx, d.ID)
			if err != nil {
				log.Error("автопубликация", "err", err)
				b.Notify(ctx, fmt.Sprintf("⚠️ Автопубликация черновика #%d не удалась: %v", d.ID, err))
				return
			}
			b.Notify(ctx, fmt.Sprintf("✅ Автопубликация: черновик #%d, message_id %d", d.ID, msgID))
			return
		}
		if err := b.SendDraft(ctx, d); err != nil {
			log.Error("отправка черновика", "err", err)
		}
	}
}

// serveHealth нужен, если сервис развёрнут как Render Web Service (ему надо слушать порт).
func serveHealth(port string, log *slog.Logger) {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	srv := &http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("health server", "err", err)
	}
}
