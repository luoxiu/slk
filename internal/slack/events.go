package slackclient

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/luoxiu/slk/internal/core"
	"github.com/luoxiu/slk/internal/debuglog"
	"github.com/slack-go/slack"
)

// EventHandler receives Slack's real-time events. Its methods run one at
// a time on the socket's event owner; WsDone closes after the last call.
type EventHandler interface {
	// OnConnect is Slack's hello: events flow from here on.
	OnConnect()
	// OnMessage delivers a new or changed message. subtype mirrors
	// Slack's `subtype` field; "" for normal messages, "bot_message"
	// for bot posts, "thread_broadcast" for thread replies that the
	// author also sent to the main channel. files carries any file
	// attachments on the message (empty for plain text messages).
	//
	// changed and edited are different facts. changed: this event is a
	// message_changed, a re-delivery of a message already sent (an edit,
	// an unfurl added, a preview removed). edited: Slack says a human
	// edited the message (the inner message's `edited` object). A changed
	// event need not be edited.
	OnMessage(channelID, userID, ts, text, threadTS, subtype string, changed, edited bool, files []slack.File, blocks slack.Blocks, attachments []slack.Attachment, botID, username string)
	OnMessageDeleted(channelID, ts string)
	OnReactionAdded(channelID, ts, userID, emoji string)
	OnReactionRemoved(channelID, ts, userID, emoji string)
	// OnChannelMarked is channel_marked, im_marked, group_marked or
	// mpim_marked: the user's read cursor moved to ts, in any client.
	OnChannelMarked(channelID, ts string)
	// OnThreadMarked is thread_marked: the user's read cursor inside a
	// thread moved, in either direction. lastRead is the new cursor.
	OnThreadMarked(channelID, threadTS, lastRead string)
}

// wsEvent is the minimal structure for identifying a WebSocket event type.
type wsEvent struct {
	Type    string `json:"type"`
	SubType string `json:"subtype"`
}

// wsMessageEvent represents a message event from the WebSocket.
type wsMessageEvent struct {
	Type            string             `json:"type"`
	SubType         string             `json:"subtype"`
	Channel         string             `json:"channel"`
	User            string             `json:"user"`
	BotID           string             `json:"bot_id"`   // set on bot_message (no User)
	Username        string             `json:"username"` // bot display name on bot_message
	Text            string             `json:"text"`
	TS              string             `json:"ts"`
	ThreadTS        string             `json:"thread_ts"`
	DeletedTS       string             `json:"deleted_ts"`
	Files           []slack.File       `json:"files"`
	Blocks          slack.Blocks       `json:"blocks"`
	Attachments     []slack.Attachment `json:"attachments"`
	Message         *wsSubMsg          `json:"message"`          // for message_changed
	PreviousMessage *wsSubMsg          `json:"previous_message"` // for message_changed
	IsEphemeral     bool               `json:"is_ephemeral"`
}

// wsSubMsg is the inner message for message_changed events.
type wsSubMsg struct {
	SubType     string             `json:"subtype"`
	User        string             `json:"user"`
	BotID       string             `json:"bot_id"`
	Username    string             `json:"username"`
	Text        string             `json:"text"`
	TS          string             `json:"ts"`
	ThreadTS    string             `json:"thread_ts"`
	Files       []slack.File       `json:"files"`
	Blocks      slack.Blocks       `json:"blocks"`
	Attachments []slack.Attachment `json:"attachments"`
	IsEphemeral bool               `json:"is_ephemeral"`
	// Edited is Slack's `edited` object, present once a human edited the
	// message. A message_changed for an unfurl or a removed preview
	// does not carry it.
	Edited *slack.Edited `json:"edited"`
}

// wsReactionEvent represents a reaction_added or reaction_removed event.
type wsReactionEvent struct {
	Type     string `json:"type"`
	User     string `json:"user"`
	Reaction string `json:"reaction"`
	Item     struct {
		Channel string `json:"channel"`
		TS      string `json:"ts"`
	} `json:"item"`
}

// wsChannelMarkedEvent represents a channel_marked / im_marked /
// group_marked / mpim_marked event. Slack uses the same payload
// shape across all four — the type field disambiguates.
type wsChannelMarkedEvent struct {
	Type    string `json:"type"`
	Channel string `json:"channel"`
	TS      string `json:"ts"`
}

// wsThreadMarkedEvent represents a thread_marked event from Slack's
// browser-protocol WebSocket. The subscription block carries the
// channel/thread and the new last-read ts. Its `active` flag means
// "subscribed to this thread", not unread, so it is not decoded.
type wsThreadMarkedEvent struct {
	Type         string `json:"type"`
	Subscription struct {
		Channel  string `json:"channel"`
		ThreadTS string `json:"thread_ts"`
		LastRead string `json:"last_read"`
	} `json:"subscription"`
}

// topLevelFields renders a WS event's top-level keys, sorted, as
// key=value with objects and arrays abbreviated to {…} / […]. It is for
// the debug log only: wsMessageEvent drops every field it does not
// declare, so this is the one place an undeclared marker (such as
// whatever flags a Slackbot ephemeral) can be seen. Text is quoted and
// clipped so one long message cannot flood the line.
func topLevelFields(data []byte) string {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return "unparseable: " + err.Error()
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(' ')
		}
		v := fields[k]
		switch {
		case len(v) > 0 && v[0] == '{':
			v = json.RawMessage("{…}")
		case len(v) > 0 && v[0] == '[':
			v = json.RawMessage("[…]")
		case len(v) > 80:
			v = append(v[:80:80], "…"...)
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.Write(v)
	}
	return b.String()
}

// dispatchWebSocketEvent parses a raw JSON WebSocket message and routes it
// to the appropriate EventHandler method.
func dispatchWebSocketEvent(data []byte, handler EventHandler) {
	var evt wsEvent
	if err := json.Unmarshal(data, &evt); err != nil {
		return
	}

	switch evt.Type {
	case "message":
		var msg wsMessageEvent
		if err := json.Unmarshal(data, &msg); err != nil {
			return
		}
		if debuglog.Enabled() {
			debuglog.WS("message raw fields: %s", topLevelFields(data))
		}
		// A system notice is delivered like an ordinary message, with its
		// subtype preserved; fold it onto "" for the switch below.
		kind := msg.SubType
		if core.IsSystemNoticeSubtype(kind) {
			kind = ""
		}
		switch kind {
		case "", "bot_message", "thread_broadcast", "file_share", "me_message":
			if msg.IsEphemeral {
				// Only the user sees it and history never returns it, so
				// listen, which reports messages, leaves it out.
				debuglog.WS("ephemeral: channel=%s ts=%s decision=dropped", msg.Channel, msg.TS)
				break
			}
			// thread_broadcast is a thread reply that the author also
			// posted to the main channel; render it like a regular
			// message but with the subtype preserved so the reader can
			// tell it apart. file_share is a regular message that has one
			// or more files attached (Slack's V2 upload flow uses
			// this subtype). me_message is a /me line; the UI renders it
			// in italics. A system notice (see core.IsSystemNoticeSubtype) renders
			// as a muted line, keyed off subtype.
			debuglog.WS("message: channel=%s user=%s ts=%s subtype=%q thread_ts=%s files=%d",
				msg.Channel, msg.User, msg.TS, msg.SubType, msg.ThreadTS, len(msg.Files))
			handler.OnMessage(msg.Channel, msg.User, msg.TS, msg.Text, msg.ThreadTS, msg.SubType, false, false, msg.Files, msg.Blocks, msg.Attachments, msg.BotID, msg.Username)
		case "message_changed":
			if msg.Message == nil {
				break
			}
			if msg.IsEphemeral || msg.Message.IsEphemeral {
				// An app replacing its ephemeral (e.g. /giphy's Shuffle).
				// OnMessage would cache it; Part A has nowhere to apply
				// it, so it is dropped.
				debuglog.WS("message_changed: channel=%s ts=%s ephemeral=true decision=dropped",
					msg.Channel, msg.Message.TS)
				break
			}
			edited := msg.Message.Edited != nil
			debuglog.WS("message_changed: channel=%s user=%s ts=%s thread_ts=%s edited=%v",
				msg.Channel, msg.Message.User, msg.Message.TS, msg.Message.ThreadTS, edited)
			// An edited system notice (a huddle message is edited when the
			// huddle ends) keeps its subtype, or the cached row would turn
			// back into a chat bubble. Other edits keep reporting "".
			editSubtype := ""
			if core.IsSystemNoticeSubtype(msg.Message.SubType) {
				editSubtype = msg.Message.SubType
			}
			handler.OnMessage(msg.Channel, msg.Message.User, msg.Message.TS, msg.Message.Text, msg.Message.ThreadTS, editSubtype, true, edited, msg.Message.Files, msg.Message.Blocks, msg.Message.Attachments, msg.Message.BotID, msg.Message.Username)
		case "message_deleted":
			debuglog.WS("message_deleted: channel=%s deleted_ts=%s", msg.Channel, msg.DeletedTS)
			handler.OnMessageDeleted(msg.Channel, msg.DeletedTS)
		}

	case "reaction_added":
		var evt wsReactionEvent
		if err := json.Unmarshal(data, &evt); err != nil {
			return
		}
		debuglog.WS("reaction_added: channel=%s ts=%s user=%s emoji=%q",
			evt.Item.Channel, evt.Item.TS, evt.User, evt.Reaction)
		handler.OnReactionAdded(evt.Item.Channel, evt.Item.TS, evt.User, evt.Reaction)

	case "reaction_removed":
		var evt wsReactionEvent
		if err := json.Unmarshal(data, &evt); err != nil {
			return
		}
		debuglog.WS("reaction_removed: channel=%s ts=%s user=%s emoji=%q",
			evt.Item.Channel, evt.Item.TS, evt.User, evt.Reaction)
		handler.OnReactionRemoved(evt.Item.Channel, evt.Item.TS, evt.User, evt.Reaction)

	case "channel_marked", "im_marked", "group_marked", "mpim_marked":
		var evt wsChannelMarkedEvent
		if err := json.Unmarshal(data, &evt); err != nil {
			return
		}
		debuglog.WS("%s: channel=%s ts=%s", evt.Type, evt.Channel, evt.TS)
		handler.OnChannelMarked(evt.Channel, evt.TS)

	case "thread_marked":
		var evt wsThreadMarkedEvent
		if err := json.Unmarshal(data, &evt); err != nil {
			return
		}
		debuglog.WS("thread_marked: channel=%s thread_ts=%s last_read=%s",
			evt.Subscription.Channel, evt.Subscription.ThreadTS, evt.Subscription.LastRead)
		handler.OnThreadMarked(evt.Subscription.Channel, evt.Subscription.ThreadTS, evt.Subscription.LastRead)

	case "hello":
		debuglog.WS("hello: connected")
		handler.OnConnect()

	default:
		// Ignore other event types. When debug logging is on, dump them
		// to the [ws] category so we can reverse-engineer undocumented
		// events (e.g. sidebar-section updates).
		if debuglog.Enabled() {
			payload := data
			if len(payload) > 4096 {
				payload = payload[:4096]
			}
			debuglog.WS("unknown event type=%q raw=%s", evt.Type, string(payload))
		}
	}
}
