package slackclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// assertDraftForm compares a draft form with a capture: same fields,
// same values, nothing extra. Fields in shapes are checked against
// their pattern instead (client_msg_id is random).
func assertDraftForm(t *testing.T, got url.Values, capture string, shapes map[string]*regexp.Regexp) {
	t.Helper()
	want := capturedForm(t, capture)
	for k := range want {
		if re, ok := shapes[k]; ok {
			if !re.MatchString(got.Get(k)) {
				t.Errorf("%s = %q, want shape %s", k, got.Get(k), re)
			}
			continue
		}
		if got.Get(k) != want.Get(k) {
			t.Errorf("%s =\n  %q\nwant\n  %q", k, got.Get(k), want.Get(k))
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected field %s=%q (not in %s)", k, got.Get(k), capture)
		}
	}
}

func TestDraftForms_MatchCaptures(t *testing.T) {
	w := DraftWrite{ChannelID: "C0EXAMPLE01", Text: "draft text 1", Edited: time.UnixMilli(1795617838196)}
	create, err := createDraftForm(w, newClientMsgID())
	if err != nil {
		t.Fatal(err)
	}
	assertDraftForm(t, create, "drafts_create_autosave.json", map[string]*regexp.Regexp{"client_msg_id": uuidRe})

	update, err := updateDraftForm("Dr0EXAMPLE01", w)
	if err != nil {
		t.Fatal(err)
	}
	assertDraftForm(t, update, "drafts_update_autosave.json", nil)
}

// A thread destination carries thread_ts and broadcast:false, in the
// order drafts.list reports them.
func TestDraftForms_ThreadDestination(t *testing.T) {
	f, err := createDraftForm(DraftWrite{ChannelID: "C1", ThreadTS: "10.5", Text: "x"}, "id")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := f.Get("destinations"), `[{"channel_id":"C1","thread_ts":"10.5","broadcast":false}]`; got != want {
		t.Errorf("destinations = %s, want %s", got, want)
	}
}

// draftServer answers drafts.* with the bodies given per method, in
// order, and records every form it received.
type draftServer struct {
	mu     sync.Mutex
	bodies map[string][]string
	forms  map[string][]url.Values
}

func newDraftServer(t *testing.T, bodies map[string][]string) (*Client, *draftServer) {
	t.Helper()
	ds := &draftServer{bodies: bodies, forms: map[string][]url.Values{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		method := filepath.Base(r.URL.Path)
		ds.mu.Lock()
		defer ds.mu.Unlock()
		ds.forms[method] = append(ds.forms[method], r.PostForm)
		queue := ds.bodies[method]
		if len(queue) == 0 {
			t.Errorf("unexpected call to %s", method)
			_, _ = w.Write([]byte(`{"ok":false,"error":"unexpected"}`))
			return
		}
		body := queue[0]
		if len(queue) > 1 {
			ds.bodies[method] = queue[1:]
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return newTestClient(srv), ds
}

func TestListDrafts_PagesByNextTS(t *testing.T) {
	c, ds := newDraftServer(t, map[string][]string{"drafts.list": {
		`{"ok":true,"has_more":true,"drafts":[{"id":"Dr1","last_updated_ts":"3.0"},{"id":"Dr2","last_updated_ts":"2.0"}]}`,
		`{"ok":true,"has_more":false,"drafts":[{"id":"Dr2","last_updated_ts":"2.0"},{"id":"Dr3","last_updated_ts":"1.0"}]}`,
	}})
	got, err := c.ListDrafts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ID != "Dr1" || got[2].ID != "Dr3" {
		t.Fatalf("drafts = %+v, want Dr1 Dr2 Dr3 (Dr2 once)", got)
	}
	forms := ds.forms["drafts.list"]
	if len(forms) != 2 {
		t.Fatalf("%d list calls, want 2", len(forms))
	}
	if forms[0].Get("is_active") != "true" || forms[0].Get("limit") != "25" || forms[0].Has("next_ts") {
		t.Errorf("first page form = %v", forms[0])
	}
	if forms[1].Get("next_ts") != "2.0" {
		t.Errorf("second page next_ts = %q, want 2.0", forms[1].Get("next_ts"))
	}
}

// A server that keeps saying has_more without moving on ends the walk.
func TestListDrafts_StopsWithoutProgress(t *testing.T) {
	page := `{"ok":true,"has_more":true,"drafts":[{"id":"Dr1","last_updated_ts":"3.0"}]}`
	c, ds := newDraftServer(t, map[string][]string{"drafts.list": {page}})
	got, err := c.ListDrafts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(ds.forms["drafts.list"]) != 2 {
		t.Errorf("got %d drafts over %d calls, want 1 over 2", len(got), len(ds.forms["drafts.list"]))
	}
}

func TestScheduleDraftNeedsConfirmedMatchingResponse(t *testing.T) {
	for _, tt := range []struct {
		name, body, refusal string
	}{
		{"Slack refusal", `{"ok":false,"error":"time_too_far"}`, "time_too_far"},
		{"missing ok", `{"error":"time_too_far","draft":{"id":"Dr1","date_scheduled":1893528245,"destinations":[{"channel_id":"C1"}]}}`, ""},
		{"wrong second", `{"ok":true,"draft":{"id":"Dr1","date_scheduled":1893528246,"destinations":[{"channel_id":"C1"}]}}`, ""},
		{"wrong channel", `{"ok":true,"draft":{"id":"Dr1","date_scheduled":1893528245,"destinations":[{"channel_id":"C2"}]}}`, ""},
		{"wrong thread", `{"ok":true,"draft":{"id":"Dr1","date_scheduled":1893528245,"destinations":[{"channel_id":"C1","thread_ts":"10.5"}]}}`, ""},
		{"wrong broadcast", `{"ok":true,"draft":{"id":"Dr1","date_scheduled":1893528245,"destinations":[{"channel_id":"C1","broadcast":true}]}}`, ""},
		{"multiple destinations", `{"ok":true,"draft":{"id":"Dr1","date_scheduled":1893528245,"destinations":[{"channel_id":"C1"},{"channel_id":"C2"}]}}`, ""},
		{"no ID", `{"ok":true,"draft":{"date_scheduled":1893528245,"destinations":[{"channel_id":"C1"}]}}`, ""},
		{"sent", `{"ok":true,"draft":{"id":"Dr1","is_sent":true,"date_scheduled":1893528245,"destinations":[{"channel_id":"C1"}]}}`, ""},
		{"deleted", `{"ok":true,"draft":{"id":"Dr1","is_deleted":true,"date_scheduled":1893528245,"destinations":[{"channel_id":"C1"}]}}`, ""},
		{"malformed response", `not JSON`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, srv := newDraftServer(t, map[string][]string{"drafts.create": {tt.body}})
			d, err := c.ScheduleDraft(context.Background(), DraftWrite{ChannelID: "C1", Text: "hello"}, time.Unix(1893528245, 0), false)
			if err == nil || d.ID != "" || DraftRejectionCode(err) != tt.refusal {
				t.Fatalf("schedule = %+v, %v; want rejection code %q", d, err, tt.refusal)
			}
			if len(srv.forms["drafts.create"]) != 1 || len(srv.forms) != 1 {
				t.Errorf("failed schedule repeated or used another endpoint: %v", srv.forms)
			}
		})
	}
}

func TestScheduleDraftRefusesMissingDestinationOrBlankText(t *testing.T) {
	c, srv := newDraftServer(t, nil)
	for _, write := range []DraftWrite{{Text: "hello"}, {ChannelID: "C1", Text: " \n\t"}} {
		if _, err := c.ScheduleDraft(context.Background(), write, time.Unix(1893528245, 0), false); err == nil {
			t.Errorf("scheduled invalid draft: %+v", write)
		}
	}
	if len(srv.forms) != 0 {
		t.Errorf("invalid drafts made requests: %v", srv.forms)
	}
}

// drafts.delete is not captured: draft_id and client_last_updated_ts
// (now, unix ms) follow the clients that call it against live
// workspaces (see the spec's Evidence).
func TestDeleteDraft_Form(t *testing.T) {
	c, ds := newDraftServer(t, map[string][]string{"drafts.delete": {`{"ok":true}`}})
	before := time.Now().UnixMilli()
	if err := c.DeleteDraft(context.Background(), "Dr1"); err != nil {
		t.Fatal(err)
	}
	f := ds.forms["drafts.delete"][0]
	if f.Get("draft_id") != "Dr1" {
		t.Errorf("draft_id = %q", f.Get("draft_id"))
	}
	if ms, err := strconv.ParseInt(f.Get("client_last_updated_ts"), 10, 64); err != nil || ms < before {
		t.Errorf("client_last_updated_ts = %q, want now in unix ms", f.Get("client_last_updated_ts"))
	}
}

func TestScheduleDraftCreatesNativeScheduledMessage(t *testing.T) {
	const at = 1893528245
	for _, tt := range []struct {
		name, parent, destinations string
		broadcast                  bool
	}{
		{"channel", "", `[{"channel_id":"C1"}]`, false},
		{"reply", "10.5", `[{"channel_id":"C1","thread_ts":"10.5","broadcast":false}]`, false},
		{"broadcast reply", "10.5", `[{"channel_id":"C1","thread_ts":"10.5","broadcast":true}]`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, srv := newDraftServer(t, map[string][]string{"drafts.create": {
				`{"ok":true,"draft":{"id":"Dr1","is_from_composer":true,"date_scheduled":1893528245,"destinations":` + tt.destinations + `}}`,
			}})
			d, err := c.ScheduleDraft(context.Background(), DraftWrite{ChannelID: "C1", ThreadTS: tt.parent, Text: "hello"}, time.Unix(at, 0), tt.broadcast)
			if err != nil || d.ID != "Dr1" || d.DateScheduled != at {
				t.Fatalf("schedule returned %+v, %v", d, err)
			}
			forms := srv.forms["drafts.create"]
			if len(forms) != 1 || len(srv.forms) != 1 {
				t.Fatalf("calls = %v, want exactly one drafts.create", srv.forms)
			}
			f := forms[0]
			if f.Get("destinations") != tt.destinations || f.Get("is_from_composer") != "true" || f.Get("date_scheduled") != "1893528245" ||
				f.Get("attachments") != "[]" || f.Get("file_ids") != "[]" || !uuidRe.MatchString(f.Get("client_msg_id")) ||
				!strings.Contains(f.Get("blocks"), `"text":"hello"`) || f.Has("draft_id") {
				t.Errorf("schedule form = %v", f)
			}
		})
	}
}

func TestDraftCalls_RefusalIsDraftRejectedError(t *testing.T) {
	c, _ := newDraftServer(t, map[string][]string{
		"drafts.create": {`{"ok":false,"error":"attached_draft_exists"}`},
		"drafts.delete": {`{"ok":false,"error":"draft_delete_invalid"}`},
	})
	ctx := context.Background()
	w := DraftWrite{ChannelID: "C1", Text: "x"}
	if _, err := c.CreateDraft(ctx, w); DraftRejectionCode(err) != "attached_draft_exists" {
		t.Errorf("create err = %v", err)
	}
	if err := c.DeleteDraft(ctx, "Dr1"); DraftRejectionCode(err) != "draft_delete_invalid" {
		t.Errorf("delete err = %v", err)
	}
	if DraftRejectionCode(context.Canceled) != "" {
		t.Error("a transport error is not a rejection")
	}
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// capturedForm loads a scrubbed web-client capture and returns its form
// fields minus token and the _x_* envelope, which postForm and slackhttp
// own.
func capturedForm(t *testing.T, name string) url.Values {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Form [][2]string `json:"form"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	out := url.Values{}
	for _, kv := range c.Form {
		if kv[0] == "token" || strings.HasPrefix(kv[0], "_x_") {
			continue
		}
		out.Set(kv[0], kv[1])
	}
	return out
}
