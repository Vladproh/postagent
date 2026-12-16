// Тестовая отправка поста из Go в вашу группу (без БД и LLM).
//
//	BOT_TOKEN=... CHAT_ID=-100... go run ./cmd/sendtest
//	(или просто заполните .env — он подхватывается автоматически)
//
// Необязательно: THREAD_ID, COVER_URL (https), BUTTON_TEXT, BUTTON_URL, EDIT=1.
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"

	"postagent/domain"
	"postagent/telegram"
)

func main() {
	_ = godotenv.Load()

	token := os.Getenv("BOT_TOKEN")
	chatID, err := strconv.ParseInt(os.Getenv("CHAT_ID"), 10, 64)
	if token == "" || err != nil {
		fmt.Fprintln(os.Stderr, "нужны переменные BOT_TOKEN и CHAT_ID")
		os.Exit(1)
	}
	threadID, _ := strconv.ParseInt(os.Getenv("THREAD_ID"), 10, 64)

	d := domain.Draft{
		ChannelID:  chatID,
		ThreadID:   threadID,
		Text:       "<b>Тест</b>: пост из Go-агента",
		CoverURL:   os.Getenv("COVER_URL"),
		ButtonText: os.Getenv("BUTTON_TEXT"),
		ButtonURL:  os.Getenv("BUTTON_URL"),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pub := telegram.NewPublisher(token)
	id, err := pub.Publish(ctx, d)
	if err != nil {
		fmt.Fprintln(os.Stderr, "publish:", err)
		os.Exit(1)
	}
	fmt.Println("опубликовано, message_id =", id)

	if os.Getenv("EDIT") == "1" {
		d.MessageID = id
		d.Text += "\n\n<i>(отредактировано)</i>"
		if err := pub.Edit(ctx, d); err != nil {
			fmt.Fprintln(os.Stderr, "edit:", err)
			os.Exit(1)
		}
		fmt.Println("отредактировано")
	}
}
