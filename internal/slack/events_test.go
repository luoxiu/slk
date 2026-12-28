package slackclient

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slack-go/slack"
)

// mockEventHandler records what the dispatcher hands it.
type mockEventHandler struct {
	messages        []string
	subtypes        []string
	changed         []bool
	edited          []bool
	deletedMessages []string
	reactions       []string
	lastBlocks      slack.Blocks
	lastAttachments []slack.Attachment
	lastUserID      string
	lastBotID       string
	lastUsername    string
	channelMarks    []channelMarkRecord
	threadMarks     []threadMarkRecord
}

type channelMarkRecord struct{ channelID, ts string }

type threadMarkRecord struct{ channelID, threadTS, lastRead string }

func (m *mockEventHandler) OnConnect() {}

func (m *mockEventHandler) OnMessage(channelID, userID, ts, text, threadTS, subtype string, changed, edited bool, files []slack.File, blocks slack.Blocks, attachments []slack.Attachment, botID, username string) {
	m.messages = append(m.messages, text)
	m.changed = append(m.changed, changed)
	m.edited = append(m.edited, edited)
	m.subtypes = append(m.subtypes, subtype)
	m.lastBlocks = blocks
	m.lastAttachments = attachments
	m.lastUserID = userID
	m.lastBotID = botID
	m.lastUsername = username
}

func (m *mockEventHandler) OnMessageDeleted(channelID, ts string) {
	m.deletedMessages = append(m.deletedMessages, ts)
}

func (m *mockEventHandler) OnReactionAdded(channelID, ts, userID, emoji string) {
	m.reactions = append(m.reactions, emoji)
}

func (m *mockEventHandler) OnReactionRemoved(channelID, ts, userID, emoji string) {}

func (m *mockEventHandler) OnChannelMarked(channelID, ts string) {
	m.channelMarks = append(m.channelMarks, channelMarkRecord{channelID, ts})
}

func (m *mockEventHandler) OnThreadMarked(channelID, threadTS, lastRead string) {
	m.threadMarks = append(m.threadMarks, threadMarkRecord{channelID, threadTS, lastRead})
}

func TestEventHandlerInterface(t *testing.T) {
	handler := &mockEventHandler{}
	var _ EventHandler = handler

	handler.OnMessage("C1", "U1", "123.456", "hello", "", "", false, false, nil, slack.Blocks{}, nil, "", "")
	if len(handler.messages) != 1 || handler.messages[0] != "hello" {
		t.Error("expected message to be recorded")
	}
}

func TestDispatchWebSocketMessageEvent(t *testing.T) {
	handler := &mockEventHandler{}

	data := []byte(`{"type":"message","channel":"C1","user":"U1","text":"hello world","ts":"123.456"}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(handler.messages))
	}
	if handler.messages[0] != "hello world" {
		t.Errorf("expected 'hello world', got %q", handler.messages[0])
	}
}

func TestDispatchWebSocketBotMessageEvent(t *testing.T) {
	handler := &mockEventHandler{}

	data := []byte(`{"type":"message","subtype":"bot_message","channel":"C1","text":"bot says hi","ts":"123.456","bot_id":"B123","username":"Deploybot"}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(handler.messages))
	}
	if handler.messages[0] != "bot says hi" {
		t.Errorf("expected 'bot says hi', got %q", handler.messages[0])
	}
	// bot_message has no user; the bot_id + username must flow through so
	// the handler can key identity/avatar on the bot.
	if handler.lastUserID != "" {
		t.Errorf("expected empty userID on bot_message, got %q", handler.lastUserID)
	}
	if handler.lastBotID != "B123" {
		t.Errorf("expected bot_id B123, got %q", handler.lastBotID)
	}
	if handler.lastUsername != "Deploybot" {
		t.Errorf("expected username Deploybot, got %q", handler.lastUsername)
	}
}

func TestDispatchWebSocketReactionAddedEvent(t *testing.T) {
	handler := &mockEventHandler{}

	data := []byte(`{"type":"reaction_added","user":"U1","reaction":"thumbsup","item":{"channel":"C1","ts":"123.456"}}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.reactions) != 1 {
		t.Fatalf("expected 1 reaction, got %d", len(handler.reactions))
	}
	if handler.reactions[0] != "thumbsup" {
		t.Errorf("expected 'thumbsup', got %q", handler.reactions[0])
	}
}

func TestDispatchWebSocketMessageDeletedEvent(t *testing.T) {
	handler := &mockEventHandler{}

	data := []byte(`{"type":"message","subtype":"message_deleted","channel":"C1","deleted_ts":"123.456"}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.deletedMessages) != 1 {
		t.Fatalf("expected 1 deleted message, got %d", len(handler.deletedMessages))
	}
	if handler.deletedMessages[0] != "123.456" {
		t.Errorf("expected '123.456', got %q", handler.deletedMessages[0])
	}
}

func TestDispatchWebSocketMessageChangedEvent(t *testing.T) {
	handler := &mockEventHandler{}

	data := []byte(`{"type":"message","subtype":"message_changed","channel":"C1","message":{"user":"U1","text":"edited text","ts":"123.456"},"previous_message":{"text":"original"}}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(handler.messages))
	}
	if handler.messages[0] != "edited text" {
		t.Errorf("expected 'edited text', got %q", handler.messages[0])
	}
	// No `edited` object: Slack sends this for an unfurl or a removed
	// preview. It is a change, but nobody edited the text.
	if !handler.changed[0] || handler.edited[0] {
		t.Errorf("changed=%v edited=%v, want changed only", handler.changed[0], handler.edited[0])
	}
}

func TestDispatchWebSocketMessageChangedWithEditedObject(t *testing.T) {
	handler := &mockEventHandler{}

	data := []byte(`{"type":"message","subtype":"message_changed","channel":"C1","message":{"user":"U1","text":"edited text","ts":"123.456","edited":{"user":"U1","ts":"124.000"}}}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.changed) != 1 || !handler.changed[0] || !handler.edited[0] {
		t.Errorf("changed=%v edited=%v, want both true", handler.changed, handler.edited)
	}
}

func TestDispatchWebSocketPlainMessageIsNeitherChangedNorEdited(t *testing.T) {
	handler := &mockEventHandler{}

	dispatchWebSocketEvent([]byte(`{"type":"message","channel":"C1","user":"U1","text":"hi","ts":"123.456"}`), handler)

	if len(handler.changed) != 1 || handler.changed[0] || handler.edited[0] {
		t.Errorf("changed=%v edited=%v, want both false", handler.changed, handler.edited)
	}
}

// TestDispatchWebSocketThreadBroadcastEvent asserts that a
// thread_broadcast subtype is forwarded as a regular OnMessage call
// with the subtype preserved so the UI can render the
// "replied to a thread" label.
func TestDispatchWebSocketThreadBroadcastEvent(t *testing.T) {
	handler := &mockEventHandler{}

	data := []byte(`{"type":"message","subtype":"thread_broadcast","channel":"C1","user":"U1","text":"broadcast","ts":"200.0","thread_ts":"100.0"}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(handler.messages))
	}
	if handler.messages[0] != "broadcast" {
		t.Errorf("expected 'broadcast', got %q", handler.messages[0])
	}
	if handler.subtypes[0] != "thread_broadcast" {
		t.Errorf("expected subtype 'thread_broadcast', got %q", handler.subtypes[0])
	}
}

// channel_join/channel_leave (public channels) and group_join/
// group_leave (private channels/mpims) must forward like any other
// message, not get dropped by the subtype switch.
func TestDispatchWebSocketChannelJoinLeaveEvents(t *testing.T) {
	for _, subtype := range []string{"channel_join", "channel_leave", "group_join", "group_leave"} {
		handler := &mockEventHandler{}

		data := []byte(`{"type":"message","subtype":"` + subtype + `","channel":"C1","user":"U1","text":"<@U1> has joined the channel","ts":"200.0"}`)
		dispatchWebSocketEvent(data, handler)

		if len(handler.messages) != 1 {
			t.Fatalf("subtype %q: expected 1 message, got %d", subtype, len(handler.messages))
		}
		if handler.subtypes[0] != subtype {
			t.Errorf("subtype %q: expected subtype preserved, got %q", subtype, handler.subtypes[0])
		}
	}
}

// A huddle starting and a canvas update arrive as top-level messages from
// the system bot with empty text; they must reach OnMessage with the
// subtype, and a message_changed edit of one must keep it.
func TestDispatchWebSocketHuddleAndCanvasEvents(t *testing.T) {
	for _, subtype := range []string{"huddle_thread", "tabbed_canvas_updated"} {
		handler := &mockEventHandler{}
		data := []byte(`{"type":"message","subtype":"` + subtype + `","channel":"C000","user":"USLACKBOT","text":"","ts":"200.0"}`)
		dispatchWebSocketEvent(data, handler)
		if len(handler.messages) != 1 || handler.subtypes[0] != subtype {
			t.Fatalf("subtype %q: messages=%d subtypes=%v, want one delivery with the subtype", subtype, len(handler.messages), handler.subtypes)
		}

		handler = &mockEventHandler{}
		data = []byte(`{"type":"message","subtype":"message_changed","channel":"C000","message":{"subtype":"` + subtype + `","user":"USLACKBOT","text":"","ts":"200.0"}}`)
		dispatchWebSocketEvent(data, handler)
		if len(handler.messages) != 1 || handler.subtypes[0] != subtype {
			t.Errorf("subtype %q edit: subtypes=%v, want the subtype kept", subtype, handler.subtypes)
		}
	}

	// An ordinary edit still reports no subtype.
	handler := &mockEventHandler{}
	dispatchWebSocketEvent([]byte(`{"type":"message","subtype":"message_changed","channel":"C000","message":{"subtype":"thread_broadcast","user":"U000","text":"x","ts":"1.0"}}`), handler)
	if len(handler.subtypes) != 1 || handler.subtypes[0] != "" {
		t.Errorf("ordinary edit subtypes = %v, want [\"\"]", handler.subtypes)
	}
}

func TestDispatchMessageForwardsBlocks(t *testing.T) {
	handler := &mockEventHandler{}
	payload := []byte(`{
		"type": "message",
		"channel": "C1",
		"user": "U1",
		"ts": "1700000000.000000",
		"text": "hi",
		"blocks": [
			{ "type": "section", "text": {"type": "mrkdwn", "text": "*hello*"} }
		],
		"attachments": [
			{ "color": "good", "title": "T" }
		]
	}`)
	dispatchWebSocketEvent(payload, handler)

	if len(handler.lastBlocks.BlockSet) != 1 {
		t.Errorf("expected 1 block forwarded; got %d", len(handler.lastBlocks.BlockSet))
	}
	if len(handler.lastAttachments) != 1 {
		t.Errorf("expected 1 attachment forwarded; got %d", len(handler.lastAttachments))
	}
	if handler.lastAttachments[0].Color != "good" {
		t.Errorf("attachment Color = %q, want \"good\"", handler.lastAttachments[0].Color)
	}
}

func TestDispatch_ChannelMarked_CallsHandler(t *testing.T) {
	handler := &mockEventHandler{}
	data := []byte(`{"type":"channel_marked","channel":"C123","ts":"1700000000.000100","unread_count_display":3}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.channelMarks) != 1 {
		t.Fatalf("expected 1 channelMark, got %d", len(handler.channelMarks))
	}
	got := handler.channelMarks[0]
	if got.channelID != "C123" || got.ts != "1700000000.000100" {
		t.Errorf("unexpected: %+v", got)
	}
}

func TestDispatch_IMMarked_CallsHandler(t *testing.T) {
	handler := &mockEventHandler{}
	data := []byte(`{"type":"im_marked","channel":"D1","ts":"1.0","unread_count_display":1}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.channelMarks) != 1 {
		t.Fatalf("expected 1 channelMark, got %d", len(handler.channelMarks))
	}
	if handler.channelMarks[0].channelID != "D1" {
		t.Errorf("channel: %q", handler.channelMarks[0].channelID)
	}
}

func TestDispatch_GroupMarked_CallsHandler(t *testing.T) {
	handler := &mockEventHandler{}
	data := []byte(`{"type":"group_marked","channel":"G1","ts":"1.0","unread_count_display":0}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.channelMarks) != 1 {
		t.Fatalf("expected 1 channelMark, got %d", len(handler.channelMarks))
	}
	if handler.channelMarks[0].channelID != "G1" {
		t.Errorf("channel: %q", handler.channelMarks[0].channelID)
	}
}

func TestDispatch_MPIMMarked_CallsHandler(t *testing.T) {
	handler := &mockEventHandler{}
	data := []byte(`{"type":"mpim_marked","channel":"G2","ts":"1.0","unread_count_display":2}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.channelMarks) != 1 {
		t.Fatalf("expected 1 channelMark, got %d", len(handler.channelMarks))
	}
}

func TestDispatch_ChannelMarked_MalformedJSON_NoCall(t *testing.T) {
	handler := &mockEventHandler{}
	data := []byte(`{"type":"channel_marked","channel":`) // truncated
	dispatchWebSocketEvent(data, handler)

	if len(handler.channelMarks) != 0 {
		t.Errorf("expected 0 calls on malformed JSON, got %d", len(handler.channelMarks))
	}
}

func TestDispatch_ThreadMarked_PassesCursorThrough(t *testing.T) {
	handler := &mockEventHandler{}
	data := []byte(`{"type":"thread_marked","subscription":{"channel":"C1","thread_ts":"1700000000.000100","last_read":"1700000000.000200","active":true}}`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.threadMarks) != 1 {
		t.Fatalf("expected 1 threadMark, got %d", len(handler.threadMarks))
	}
	got := handler.threadMarks[0]
	if got.channelID != "C1" || got.threadTS != "1700000000.000100" || got.lastRead != "1700000000.000200" {
		t.Errorf("unexpected: %+v", got)
	}
}

func TestDispatch_ThreadMarked_MalformedJSON_NoCall(t *testing.T) {
	handler := &mockEventHandler{}
	data := []byte(`{"type":"thread_marked","subscription":{`)
	dispatchWebSocketEvent(data, handler)

	if len(handler.threadMarks) != 0 {
		t.Errorf("expected 0 calls on malformed JSON, got %d", len(handler.threadMarks))
	}
}

// topLevelFields feeds the "message raw fields" WS debug line, which
// exists to surface whatever marks a message ephemeral. That marker can
// sit after kilobytes of blocks, so every top-level key must appear
// regardless of position, with nested values abbreviated.
func TestTopLevelFields_ListsEveryKeyAndAbbreviatesNested(t *testing.T) {
	data := []byte(`{"type":"message","attachments":[{"id":1}],"blocks":[],"user":"USLACKBOT","is_ephemeral":true,"n":3,"meta":{"a":1}}`)
	got := topLevelFields(data)
	want := `attachments=[…] blocks=[…] is_ephemeral=true meta={…} n=3 type="message" user="USLACKBOT"`
	if got != want {
		t.Errorf("topLevelFields =\n  %s\nwant\n  %s", got, want)
	}
}

// capturedMentionEphemeral is Slackbot's "not in this channel" frame as
// captured from the Slack web client (IDs replaced with placeholders).
const capturedMentionEphemeral = `{"type":"message","subtype":"bot_message","channel":"C0EXAMPLE01",
 "text":"You mentioned <@U0EXAMPLE01>, but they’re not in this private channel.",
 "blocks":[{"type":"rich_text","block_id":"amnwN","elements":[{"type":"rich_text_section","elements":[
   {"type":"text","text":"You mentioned "},{"type":"user","user_id":"U0EXAMPLE01"},
   {"type":"text","text":", but they’re not in this private channel."}]}]}],
 "username":"slackbot","user":"USLACKBOT","bot_id":"B01","ts":"1791541429.559220",
 "attachments":[{"callback_id":"consistentephemeralmentions_U0EXAMPLE01_1791541429559219_0",
   "fallback":"You may want to invite them.","id":1,"actions":[
   {"id":"1","name":"invite","text":"Add Them","type":"button","value":"invite","style":"",
    "confirm":{"text":"New members will be able to see all of the channel's history, including any files that have been shared in the channel.",
               "title":"Are you sure you want to add them?","ok_text":"Add","dismiss_text":"Cancel"}},
   {"id":"2","name":"ignore","text":"Dismiss","type":"button","value":"ignore","style":""},
   {"id":"3","name":"dont-show-again","text":"Don't Show Again","type":"button","value":"dont-show-again","style":""}]}],
 "is_ephemeral":true,"event_ts":"1791541429.004800"}`

// A message only the user can see is not reported; the same frame without
// the flag is.
func TestDispatchEphemeralMessage_IsDropped(t *testing.T) {
	h := &mockEventHandler{}
	dispatchWebSocketEvent([]byte(capturedMentionEphemeral), h)
	if len(h.messages) != 0 {
		t.Errorf("ephemeral: messages=%d, want 0", len(h.messages))
	}
	frame := strings.Replace(capturedMentionEphemeral, `"is_ephemeral":true,`, "", 1)
	dispatchWebSocketEvent([]byte(frame), h)
	if len(h.messages) != 1 {
		t.Errorf("without the flag: messages=%d, want 1", len(h.messages))
	}
}

// Nor is an edit of one (Slack replacing an app's preview).
func TestDispatchEphemeralMessageChanged_IsDropped(t *testing.T) {
	for name, frame := range map[string]string{
		"flag on event": `{"type":"message","subtype":"message_changed","channel":"C1","is_ephemeral":true,
		  "message":{"user":"U1","text":"shuffled","ts":"1.000000"}}`,
		"flag on inner message": `{"type":"message","subtype":"message_changed","channel":"C1",
		  "message":{"user":"U1","text":"shuffled","ts":"1.000000","is_ephemeral":true}}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := &mockEventHandler{}
			dispatchWebSocketEvent([]byte(frame), h)
			if len(h.messages) != 0 {
				t.Errorf("messages=%d, want 0", len(h.messages))
			}
		})
	}
}

// A /me line is a message like any other.
func TestDispatchMeMessage_CapturedFrame(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "ws_me_message.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := &mockEventHandler{}
	dispatchWebSocketEvent(data, h)
	if len(h.messages) != 1 || h.messages[0] != "waves" || h.subtypes[0] != "me_message" {
		t.Fatalf("messages = %v subtypes = %v, want [waves] [me_message]", h.messages, h.subtypes)
	}
}
