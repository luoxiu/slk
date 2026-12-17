package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// scheduleEcho answers drafts.create the way Slack confirms a schedule:
// the draft back with the date_scheduled and destination it was sent.
// ScheduleDraft accepts nothing less.
func scheduleEcho(t *testing.T) func(url.Values) string {
	return func(form url.Values) string {
		t.Helper()
		var dests []map[string]any
		if err := json.Unmarshal([]byte(form.Get("destinations")), &dests); err != nil {
			t.Errorf("destinations %q: %v", form.Get("destinations"), err)
		}
		destJSON, _ := json.Marshal(dests)
		return fmt.Sprintf(`{"ok":true,"draft":{"id":"Dr77","date_created":1700000000,"date_scheduled":%s,`+
			`"last_updated_ts":"1700000000.000100","is_from_composer":true,"is_deleted":false,"is_sent":false,"file_ids":[],`+
			`"destinations":%s,"blocks":%s}}`, form.Get("date_scheduled"), destJSON, form.Get("blocks"))
	}
}

func scheduleFake(t *testing.T, create func(url.Values) string) *fakeSlack {
	return newFormFake(t, map[string]func(url.Values) string{
		"/api/drafts.create": create,
		"/api/users.conversations": readFixed(`{"ok":true,"channels":[{"id":"C123","name":"general","is_channel":true}],` +
			`"response_metadata":{"next_cursor":""}}`),
	})
}

// --at schedules the message: one drafts.create carrying the schedule
// (upstream's ScheduleDraft), nothing posted.
func TestScheduledSendAt(t *testing.T) {
	at := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	cases := []struct {
		name     string
		args     []string
		wantDest string
		wantOut  string
	}{
		{"channel, --at RFC 3339", []string{"C123", "hi *there*", "--at", at.Format(time.RFC3339)},
			`[{"channel_id":"C123"}]`, `"channel_id":"C123","text":"hi *there*"`},
		{"#name, --at Unix seconds first", []string{"--at", strconv.FormatInt(at.Unix(), 10), "#general", "hi *there*"},
			`[{"channel_id":"C123"}]`, `"channel_id":"C123","text":"hi *there*"`},
		{"link: a reply in its thread", []string{writeMsgLink, "hi *there*", "--at", at.Format(time.RFC3339)},
			`[{"channel_id":"C123","thread_ts":"1700000001.000200","broadcast":false}]`,
			`"channel_id":"C123","thread_ts":"1700000001.000200","text":"hi *there*"`},
		{"--thread-ts", []string{"C123", "hi *there*", "--thread-ts", "1700000002.000900", "--at", at.Format(time.RFC3339)},
			`[{"channel_id":"C123","thread_ts":"1700000002.000900","broadcast":false}]`,
			`"channel_id":"C123","thread_ts":"1700000002.000900","text":"hi *there*"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := scheduleFake(t, scheduleEcho(t))
			code, out, errOut := runRead(t, srv, append([]string{"message", "send"}, tc.args...)...)
			want := `{"ok":true,"scheduled_message":{"id":"Dr77",` + tc.wantOut +
				`,"date_scheduled":` + strconv.FormatInt(at.Unix(), 10) + `,"date_created":1700000000}}`
			wantOut(t, code, out, errOut, want)
			if n := len(srv.requestsTo("/api/chat.postMessage")); n != 0 {
				t.Errorf("chat.postMessage called %d times; a scheduled send posts nothing", n)
			}
			form := srv.requestTo(t, "/api/drafts.create").form
			for k, v := range map[string]string{
				"date_scheduled":   strconv.FormatInt(at.Unix(), 10),
				"is_from_composer": "true",
				"destinations":     tc.wantDest,
				"file_ids":         "[]",
			} {
				if form.Get(k) != v {
					t.Errorf("%s = %q, want %q", k, form.Get(k), v)
				}
			}
			if !strings.Contains(form.Get("blocks"), `"bold":true`) {
				t.Errorf("blocks = %s, want the mrkdwn converted", form.Get("blocks"))
			}
		})
	}
}

func TestScheduledSendIn(t *testing.T) {
	srv := scheduleFake(t, scheduleEcho(t))
	before := time.Now()
	code, _, errOut := runRead(t, srv, "message", "send", "C123", "hi", "--in", "2h")
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, errOut)
	}
	got, _ := strconv.ParseInt(srv.requestTo(t, "/api/drafts.create").form.Get("date_scheduled"), 10, 64)
	if lo, hi := before.Add(2*time.Hour).Unix(), time.Now().Add(2*time.Hour).Unix(); got < lo || got > hi {
		t.Errorf("date_scheduled = %d, want between %d and %d", got, lo, hi)
	}
}

func TestScheduledSendUsageErrorsBeforeConnecting(t *testing.T) {
	past := time.Now().Add(-time.Minute).Format(time.RFC3339)
	future := time.Now().Add(time.Hour).Format(time.RFC3339)
	for _, args := range [][]string{
		{"message", "send", "C123", "hi", "--at", past},
		{"message", "send", "C123", "hi", "--at", "tomorrow"},
		{"message", "send", "C123", "hi", "--at", future, "--in", "1h"},
		{"message", "send", "C123", "hi", "--in", "0m"},
		{"message", "send", "C123", "  ", "--at", future},
		{"message", "send", "C123", "hi", "--at", future, "--attach", "/nonexistent/a.txt"},
	} {
		env, stdout, stderr := agentTestEnv(nil, noOpener(t))
		code := runAgent(context.Background(), env, args)
		if code != 1 || stdout.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("%q: exit %d stdout %q stderr %q", args, code, stdout, stderr)
		}
	}
}

// An answer that does not confirm the schedule leaves it unknown whether
// Slack queued the message: the error says to look before retrying, and
// the command does not retry. A refusal queued nothing and says only
// Slack's code.
func TestScheduledSendFailures(t *testing.T) {
	future := time.Now().Add(time.Hour).Format(time.RFC3339)
	unconfirmed := scheduleFake(t, readFixed(`{"ok":true,"draft":`+draftChannelJSON+`}`))
	code, out, errOut := runRead(t, unconfirmed, "message", "send", "C123", "hi", "--at", future)
	wantFail(t, code, out, errOut, 1, "check 'slk message scheduled list' before retrying")
	if n := len(unconfirmed.requestsTo("/api/drafts.create")); n != 1 {
		t.Errorf("drafts.create %d times, want 1", n)
	}

	refused := scheduleFake(t, readFixed(`{"ok":false,"error":"invalid_date_scheduled"}`))
	code, out, errOut = runRead(t, refused, "message", "send", "C123", "hi", "--at", future)
	wantFail(t, code, out, errOut, 1, "invalid_date_scheduled")
	if strings.Contains(errOut, "may still") {
		t.Errorf("a refusal says the message may have been scheduled: %s", errOut)
	}

	auth := scheduleFake(t, readFixed(`{"ok":false,"error":"invalid_auth"}`))
	code, out, errOut = runRead(t, auth, "message", "send", "C123", "hi", "--at", future)
	wantFail(t, code, out, errOut, 2, "invalid_auth")
}

// Two scheduled messages besides a plain draft and a sent schedule.
var (
	scheduledSoonJSON = `{"id":"Dr10","date_created":1700000400,"date_scheduled":1700050000,"last_updated_ts":"1700000500.000001",` +
		`"is_from_composer":true,"is_deleted":false,"is_sent":false,"file_ids":[],` +
		`"destinations":[{"channel_id":"C123","thread_ts":"1700000001.000200","broadcast":false}],` +
		`"blocks":[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"soon"}]}]}]}`
	scheduledSentJSON = `{"id":"Dr11","date_created":1700000400,"date_scheduled":1700001000,"last_updated_ts":"1700001000.000001",` +
		`"is_from_composer":true,"is_deleted":false,"is_sent":true,"file_ids":[],"destinations":[{"channel_id":"C123"}],"blocks":[]}`

	scheduledSoonOut  = `{"id":"Dr10","channel_id":"C123","thread_ts":"1700000001.000200","text":"soon","date_scheduled":1700050000,"date_created":1700000400}`
	scheduledLaterOut = `{"id":"Dr03","channel_id":"D9","text":"later","date_scheduled":1700090000,"date_created":1700000400}`
)

func TestScheduledList(t *testing.T) {
	srv := newFormFake(t, map[string]func(url.Values) string{
		"/api/drafts.list": readFixed(draftsListBody(draftChannelJSON, draftScheduledJSON, scheduledSentJSON, scheduledSoonJSON)),
	})
	code, out, errOut := runRead(t, srv, "message", "scheduled", "list")
	// Only the ones still to be sent, soonest first.
	wantOut(t, code, out, errOut, `{"scheduled_messages":[`+scheduledSoonOut+`,`+scheduledLaterOut+`]}`)
	if form := srv.requestTo(t, "/api/drafts.list").form; form.Get("is_active") != "true" {
		t.Errorf("drafts.list form = %v, want is_active=true", form)
	}

	srv = newFormFake(t, map[string]func(url.Values) string{
		"/api/drafts.list": readFixed(draftsListBody(draftScheduledJSON, scheduledSoonJSON)),
	})
	code, out, errOut = runRead(t, srv, "message", "scheduled", "list", "--limit", "1")
	wantOut(t, code, out, errOut, `{"scheduled_messages":[`+scheduledSoonOut+`]}`)

	srv = newFormFake(t, map[string]func(url.Values) string{"/api/drafts.list": readFixed(draftsListBody(draftChannelJSON))})
	code, out, errOut = runRead(t, srv, "message", "scheduled", "list")
	wantOut(t, code, out, errOut, `{"scheduled_messages":[]}`)
}

func TestScheduledCancel(t *testing.T) {
	srv := newFormFake(t, map[string]func(url.Values) string{
		"/api/drafts.list":   readFixed(draftsListBody(draftChannelJSON, draftScheduledJSON)),
		"/api/drafts.delete": readFixed(`{"ok":true}`),
	})
	code, out, errOut := runRead(t, srv, "message", "scheduled", "cancel", "Dr03")
	wantOut(t, code, out, errOut, `{"ok":true,"id":"Dr03"}`)
	if form := srv.requestTo(t, "/api/drafts.delete").form; form.Get("draft_id") != "Dr03" {
		t.Errorf("drafts.delete form = %v", form)
	}
}

// Cancel deletes only a scheduled message still to be sent: an unknown
// or sent id, or a plain draft, is refused without drafts.delete (the
// fake has no handler for it, so a call fails the test).
func TestScheduledCancelRefusals(t *testing.T) {
	cases := []struct {
		id, want string
	}{
		{"Dr99", "scheduled_message_not_found"},
		{"Dr11", "scheduled_message_not_found"},
		{"Dr01", "not_scheduled"},
	}
	for _, tc := range cases {
		srv := newFormFake(t, map[string]func(url.Values) string{
			"/api/drafts.list": readFixed(draftsListBody(draftChannelJSON, scheduledSentJSON)),
		})
		code, out, errOut := runRead(t, srv, "message", "scheduled", "cancel", tc.id)
		wantFail(t, code, out, errOut, 1, tc.want)
	}
}

// Safe mode refuses a scheduled send and a cancel before any request; it
// allows listing.
func TestSafeModeAndScheduledMessages(t *testing.T) {
	safe := map[string]string{"SLK_SAFE_MODE": "1"}
	future := time.Now().Add(time.Hour).Format(time.RFC3339)
	for _, args := range [][]string{
		{"message", "send", "C123", "hi", "--at", future},
		{"message", "scheduled", "cancel", "Dr03"},
	} {
		env, stdout, stderr := agentTestEnv(safe, noOpener(t))
		code := runAgent(context.Background(), env, args)
		if code != 1 || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "safe mode:") {
			t.Errorf("%q: exit %d stdout %q stderr %q", args, code, stdout, stderr)
		}
	}
	srv := newFormFake(t, map[string]func(url.Values) string{
		"/api/drafts.list": readFixed(draftsListBody(draftScheduledJSON)),
	})
	if code, out, errOut := runAgentWith(t, srv, safe, "message", "scheduled", "list"); code != 0 || out == "" {
		t.Errorf("scheduled list in safe mode: exit %d stdout %q stderr %q", code, out, errOut)
	}
}

func TestScheduledHelp(t *testing.T) {
	env, stdout, _ := agentTestEnv(nil, noOpener(t))
	if code := runAgent(context.Background(), env, []string{"message", "scheduled", "--help"}); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	for _, want := range []string{
		"slk message scheduled list [--limit N]",
		"slk message scheduled cancel <id>",
		"--at RFC3339|UNIX | --in 30m|2h|3d",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("usage lacks %q:\n%s", want, stdout)
		}
	}
}
