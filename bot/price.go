package bot

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var (
	priceInputRE    = regexp.MustCompile(`^[0-9]+(?:[.,][0-9]{1,2})?$`)
	materialPriceRE = regexp.MustCompile(`(?m)(Цена за (?:материал|курс)\s+(?:—|-)\s*)[^\n<]+`)
)

func normalizePriceInput(input string) (string, error) {
	input = strings.ToLower(strings.TrimSpace(input))
	input = strings.NewReplacer("₽", "", "рублей", "", "руб.", "", "руб", "", "р", "").Replace(input)
	input = strings.ReplaceAll(input, " ", "")
	if !priceInputRE.MatchString(input) {
		return "", errors.New("введите цену числом, например 299 или 299,50")
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(input, ",", "."), 64)
	if err != nil || value <= 0 || value > 10000000 {
		return "", errors.New("цена должна быть больше нуля и не больше 10000000")
	}
	return input + " рублей", nil
}

func replaceMaterialPrice(text, price string) (string, error) {
	if !materialPriceRE.MatchString(text) {
		return "", errors.New("в черновике не найдена строка цены")
	}
	return materialPriceRE.ReplaceAllString(text, "${1}"+price), nil
}

func (b *Bot) publishPricedDraft(ctx context.Context, draftID int64, price string) (int64, error) {
	d, err := b.Drafts.Get(ctx, draftID)
	if err != nil {
		return 0, err
	}
	text, err := replaceMaterialPrice(d.Text, price)
	if err != nil {
		return 0, err
	}
	if err := b.Drafts.UpdateText(ctx, d.ID, text); err != nil {
		return 0, err
	}
	return b.publishCourseToTopic(ctx, d)
}
