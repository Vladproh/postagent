package history

import (
	"testing"
	"time"

	"github.com/gotd/td/tg"
)

func TestSplitBotChatID(t *testing.T) {
	tests := []struct {
		name     string
		input    int64
		wantID   int64
		wantKind peerKind
		wantErr  bool
	}{
		{name: "channel", input: -1001234567890, wantID: 1234567890, wantKind: peerChannel},
		{name: "supergroup", input: -1009876543210, wantID: 9876543210, wantKind: peerChannel},
		{name: "basic group", input: -123456, wantID: 123456, wantKind: peerChat},
		{name: "user id rejected", input: 123456, wantErr: true},
		{name: "zero rejected", input: 0, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotID, gotKind, err := splitBotChatID(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if gotID != tt.wantID || gotKind != tt.wantKind {
				t.Fatalf("got (%d, %v), want (%d, %v)", gotID, gotKind, tt.wantID, tt.wantKind)
			}
		})
	}
}

func TestPostFromMessage(t *testing.T) {
	msg := &tg.Message{
		ID:       42,
		Date:     1700000000,
		Message:  "Текст поста",
		Views:    1200,
		Forwards: 7,
		Reactions: tg.MessageReactions{Results: []tg.ReactionCount{
			{Count: 5}, {Count: 3},
		}},
	}
	post, ok := postFromMessage(msg, -1001234567890)
	if !ok {
		t.Fatal("post was skipped")
	}
	if post.ID != 42 || post.ChannelID != -1001234567890 || post.Text != msg.Message {
		t.Fatalf("unexpected post: %+v", post)
	}
	if post.Views != 1200 || post.Forwards != 7 || post.Reactions != 8 {
		t.Fatalf("unexpected counters: %+v", post)
	}
	if !post.PostedAt.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("unexpected date: %v", post.PostedAt)
	}
}

func TestPostFromMessageSkipsEmptyText(t *testing.T) {
	if _, ok := postFromMessage(&tg.Message{Message: " \n\t "}, -1001); ok {
		t.Fatal("empty post was not skipped")
	}
}
