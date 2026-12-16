package bot

import (
	"testing"

	"postagent/telegram"
)

func TestCanBindTopics(t *testing.T) {
	const forumID int64 = -1001234567890
	const owner int64 = 8863317546
	b := &Bot{Owner: owner, BindChatID: forumID}

	message := func(fromID int64) *telegram.Message {
		return &telegram.Message{
			Chat: telegram.Chat{ID: forumID, Type: "supergroup"},
			From: &telegram.User{ID: fromID}, ThreadID: 35,
		}
	}
	if !b.canBindTopics(message(owner)) {
		t.Fatal("owner should be allowed")
	}
	if !b.canBindTopics(message(anonymousAdminBotID)) {
		t.Fatal("GroupAnonymousBot should be allowed")
	}
	if b.canBindTopics(message(12345)) {
		t.Fatal("unrelated user should not be allowed")
	}

	anonymous := message(0)
	anonymous.From = nil
	if !b.canBindTopics(anonymous) {
		t.Fatal("anonymous admin should be allowed")
	}
	asChannel := message(12345)
	asChannel.SenderChat = &telegram.Chat{ID: forumID, Type: "supergroup"}
	if !b.canBindTopics(asChannel) {
		t.Fatal("posting as channel should be allowed")
	}

	wrongChat := message(owner)
	wrongChat.Chat.ID = -1001
	if b.canBindTopics(wrongChat) {
		t.Fatal("bind should be limited to the configured forum chat")
	}

	private := message(owner)
	private.Chat.Type = "private"
	if b.canBindTopics(private) {
		t.Fatal("bind should not work in private chats")
	}

	// BindChatID == 0: команда /bind разрешена в любой группе.
	anyGroup := &Bot{Owner: owner}
	otherForum := message(owner)
	otherForum.Chat.ID = -100999888777
	if !anyGroup.canBindTopics(otherForum) {
		t.Fatal("without BIND_CHAT_ID any group should be allowed")
	}
}
