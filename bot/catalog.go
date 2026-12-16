package bot

import (
	"context"
	"fmt"

	"postagent/catalog"
	"postagent/domain"
)

// createCatalogDraft формирует карточку товара напрямую из HTML, без LLM.
func (b *Bot) createCatalogDraft(ctx context.Context, rawURL string) {
	b.Notify(ctx, "🔍 Читаю товар и скачиваю обложку…")
	product, err := b.Catalog.Fetch(ctx, rawURL)
	if err != nil {
		b.wizardPrompt(ctx, "Не получилось прочитать товар: "+short(err.Error(), 400)+"\n\nПроверьте ссылку и попробуйте ещё раз.", false)
		return
	}
	if product.CoverURL != "" {
		data, err := catalog.DownloadCover(ctx, product.CoverURL)
		if err != nil {
			b.wizardPrompt(ctx, "Не удалось скачать обложку: "+short(err.Error(), 300), false)
			return
		}
		path, err := SaveCover(data)
		if err != nil {
			b.wizardPrompt(ctx, "Не удалось сохранить обложку: "+short(err.Error(), 300), false)
			return
		}
		product.CoverURL = "file://" + path
	}

	course, err := b.Courses.Create(ctx, product.Course())
	if err != nil {
		b.Notify(ctx, "Не удалось сохранить курс: "+short(err.Error(), 400))
		return
	}
	chatID := course.ChatID
	if chatID == 0 {
		chatID = b.DefaultChat
	}
	draft, err := b.Drafts.Create(ctx, domain.Draft{
		ChannelID:  chatID,
		ThreadID:   course.ThreadID,
		CourseID:   course.ID,
		Topic:      course.Name,
		Text:       catalog.FormatProduct(product),
		ButtonText: course.ButtonText,
		ButtonURL:  course.ButtonURL,
		CoverURL:   course.CoverURL,
		Status:     domain.DraftPending,
	})
	if err != nil {
		b.Notify(ctx, "Не удалось создать черновик: "+short(err.Error(), 400))
		return
	}
	b.wizard = nil
	if err := b.SendDraft(ctx, draft); err != nil {
		b.Notify(ctx, fmt.Sprintf("Черновик #%d создан, но не отправился: %s", draft.ID, short(err.Error(), 400)))
	}
}
