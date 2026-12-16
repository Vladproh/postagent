package domain

import "time"

type Post struct {
	ID        int64
	ChannelID int64
	Text      string
	PostedAt  time.Time
	Views     int
	Reactions int
	Forwards  int
	CoverURL  string // file:/// путь к фото из экспорта, если оно было
}

// Engagement — простая метрика вовлечённости; формулу потом можно тюнить.
func (p Post) Engagement() float64 {
	if p.Views == 0 {
		return 0
	}
	return float64(p.Reactions+2*p.Forwards) / float64(p.Views)
}

type StyleProfile struct {
	ChannelID int64
	Summary   string // описание тона, структуры, приёмов
	UpdatedAt time.Time
}

// Course — каталог курсов. Обложку и ссылку для кнопки берём отсюда (кодом),
// а не доверяем модели: так не будет выдуманных ссылок и перепутанных курсов.
type TopicRoute struct {
	ChatID   int64
	ThreadID int64
	Slug     string
	Title    string
}

type CourseAnalysis struct {
	Description string   // фактическое описание страницы для будущих постов
	Names       []string // первые предложенные названия
}

type Course struct {
	ID          int64
	Name        string
	Description string // для промпта: о чём курс, для кого
	CoverURL    string // HTTPS-ссылка или file:///абсолютный/путь к JPG
	ButtonURL   string
	ButtonText  string // текст кнопки по умолчанию
	Price       string // цена с витрины, например "248 ₽"
	Category    string // категория товара для хэштега
	SourceURL   string // исходный сайт автора курса
	ChatID      int64  // группа по умолчанию
	ThreadID    int64  // тема по умолчанию (0 — без темы)
}

type DraftStatus string

const (
	DraftPending   DraftStatus = "pending"
	DraftApproved  DraftStatus = "approved"
	DraftRejected  DraftStatus = "rejected"
	DraftPublished DraftStatus = "published"
)

type Draft struct {
	ID         int64
	ChannelID  int64 // chat_id группы, куда публикуем
	ThreadID   int64 // message_thread_id темы (0 или 1 — без темы / General)
	CourseID   int64
	Topic      string
	Text       string // Telegram HTML
	ButtonText string
	ButtonURL  string
	CoverURL   string
	MessageID  int64 // заполняется после публикации, нужен для редактирования
	Status     DraftStatus
	CreatedAt  time.Time
}
