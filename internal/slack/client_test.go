package slackclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/luoxiu/slk/internal/slackhttp"
	"github.com/slack-go/slack"
)

func TestNewClient(t *testing.T) {
	client := NewClient("xoxc-test", "test-cookie-value")
	if client == nil {
		t.Fatal("expected non-nil client")
	}
	if client.TeamID() != "" {
		t.Error("expected empty team ID before connecting")
	}
}

// newTestSlackAPI returns a real *slack.Client wired to a captured
// httptest.Server, plus a closure to inspect the most recent request's
// form values. Use this when tests need to verify the actual wire-form
// payload (especially blocks, which slack-go only serialises inside
// the request pipeline, NOT inside UnsafeApplyMsgOptions).
//
// The server returns a successful chat.postMessage response by default.
// Pass a non-empty resp to override the response body.
func newTestSlackAPI(t *testing.T, resp string) (*slack.Client, func() url.Values, func()) {
	t.Helper()
	if resp == "" {
		resp = `{"ok":true,"ts":"1700000000.000100","channel":"C1"}`
	}
	var lastForm url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			http.Error(w, err.Error(), 500)
			return
		}
		lastForm = r.Form
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, resp)
	}))
	api := slack.New("xoxc-test", slack.OptionAPIURL(srv.URL+"/"))
	return api, func() url.Values { return lastForm }, srv.Close
}

func TestSendMessage_BuildsRichTextBlock(t *testing.T) {
	api, getForm, closeFn := newTestSlackAPI(t, "")
	defer closeFn()
	c := &Client{api: api}

	ts, sentMrkdwn, err := c.SendMessage(context.Background(), "C1", "*hello* world")
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if ts != "1700000000.000100" {
		t.Errorf("ts = %q, want canned timestamp", ts)
	}
	if sentMrkdwn != "*hello* world" {
		t.Errorf("sentMrkdwn = %q, want %q", sentMrkdwn, "*hello* world")
	}
	form := getForm()
	if got := form.Get("channel"); got != "C1" {
		t.Errorf("channel = %q, want C1", got)
	}
	if got := form.Get("text"); got != "*hello* world" {
		t.Errorf("wire text = %q, want %q", got, "*hello* world")
	}
	blocksJSON := form.Get("blocks")
	if blocksJSON == "" {
		t.Fatal("blocks form value is empty; expected serialised rich_text block")
	}
	if !strings.Contains(blocksJSON, `"type":"rich_text"`) {
		t.Errorf("blocks JSON does not contain rich_text type: %s", blocksJSON)
	}
	// Loose check: the bold word should appear with bold style
	if !strings.Contains(blocksJSON, `"bold":true`) {
		t.Errorf("blocks JSON does not contain bold style: %s", blocksJSON)
	}
}

func TestSendMessage_PlainTextSendsBothTextAndBlocks(t *testing.T) {
	// Even plain text gets a rich_text block (uniform wire shape).
	api, getForm, closeFn := newTestSlackAPI(t, "")
	defer closeFn()
	c := &Client{api: api}

	_, mr, err := c.SendMessage(context.Background(), "C1", "hello")
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if mr != "hello" {
		t.Errorf("mrkdwn = %q", mr)
	}
	form := getForm()
	if form.Get("text") != "hello" {
		t.Errorf("wire text = %q", form.Get("text"))
	}
	if form.Get("blocks") == "" {
		t.Error("blocks form value empty; want a rich_text block even for plain text")
	}
}

func TestSendMessage_EmptyTextSendsNoBlocks(t *testing.T) {
	// Empty input should produce empty mrkdwn and no blocks.
	api, getForm, closeFn := newTestSlackAPI(t, "")
	defer closeFn()
	c := &Client{api: api}

	_, mr, _ := c.SendMessage(context.Background(), "C1", "")
	if mr != "" {
		t.Errorf("mrkdwn = %q, want empty", mr)
	}
	form := getForm()
	if form.Get("text") != "" {
		t.Errorf("text = %q, want empty", form.Get("text"))
	}
	if form.Get("blocks") != "" {
		t.Errorf("blocks = %q, want empty", form.Get("blocks"))
	}
}

// mockSlackAPI implements SlackAPI for testing.
// Function fields allow tests to override default behavior.
type mockSlackAPI struct {
	authTestFn                      func() (*slack.AuthTestResponse, error)
	getConversationHistoryFn        func(params *slack.GetConversationHistoryParameters) (*slack.GetConversationHistoryResponse, error)
	getConversationRepliesFn        func(params *slack.GetConversationRepliesParameters) ([]slack.Message, bool, string, error)
	getEmojiFn                      func() (map[string]string, error)
	getPermalinkContextFn           func(ctx context.Context, params *slack.PermalinkParameters) (string, error)
	setUserPresenceContextFn        func(ctx context.Context, presence string) error
	setUserCustomStatusContextFn    func(ctx context.Context, statusText, statusEmoji string, statusExpiration int64) error
	getUserPresenceContextFn        func(ctx context.Context, user string) (*slack.UserPresence, error)
	setSnoozeContextFn              func(ctx context.Context, minutes int) (*slack.DNDStatus, error)
	endSnoozeContextFn              func(ctx context.Context) (*slack.DNDStatus, error)
	endDNDContextFn                 func(ctx context.Context) error
	getDNDInfoContextFn             func(ctx context.Context, user *string, options ...slack.ParamOption) (*slack.DNDStatus, error)
	getDNDTeamInfoContextFn         func(ctx context.Context, users []string, options ...slack.ParamOption) (map[string]slack.DNDStatus, error)
	getUploadURLExternalContextFn   func(ctx context.Context, params slack.GetUploadURLExternalParameters) (*slack.GetUploadURLExternalResponse, error)
	uploadToURLFn                   func(ctx context.Context, params slack.UploadToURLParameters) error
	completeUploadExternalContextFn func(ctx context.Context, params slack.CompleteUploadExternalParameters) (*slack.CompleteUploadExternalResponse, error)
	getUsersInConversationContextFn func(ctx context.Context, params *slack.GetUsersInConversationParameters) ([]string, string, error)
	openConversationContextFn       func(ctx context.Context, params *slack.OpenConversationParameters) (*slack.Channel, bool, bool, error)
	searchMessagesFn                func(ctx context.Context, query string, params slack.SearchParameters) (*slack.SearchMessages, error)
	getUserGroupsContextFn          func(ctx context.Context, options ...slack.GetUserGroupsOption) ([]slack.UserGroup, error)
}

func (m *mockSlackAPI) GetUserGroupsContext(ctx context.Context, options ...slack.GetUserGroupsOption) ([]slack.UserGroup, error) {
	if m.getUserGroupsContextFn != nil {
		return m.getUserGroupsContextFn(ctx, options...)
	}
	return nil, nil
}

func (m *mockSlackAPI) SearchMessagesContext(ctx context.Context, query string, params slack.SearchParameters) (*slack.SearchMessages, error) {
	if m.searchMessagesFn != nil {
		return m.searchMessagesFn(ctx, query, params)
	}
	return &slack.SearchMessages{}, nil
}

func (m *mockSlackAPI) GetConversationsForUser(params *slack.GetConversationsForUserParameters) ([]slack.Channel, string, error) {
	return nil, "", nil
}

func (m *mockSlackAPI) GetConversationHistory(params *slack.GetConversationHistoryParameters) (*slack.GetConversationHistoryResponse, error) {
	if m.getConversationHistoryFn != nil {
		return m.getConversationHistoryFn(params)
	}
	return nil, nil
}

func (m *mockSlackAPI) GetConversationReplies(params *slack.GetConversationRepliesParameters) ([]slack.Message, bool, string, error) {
	if m.getConversationRepliesFn != nil {
		return m.getConversationRepliesFn(params)
	}
	return []slack.Message{
		{Msg: slack.Msg{Timestamp: "1700000001.000000", Text: "parent msg", User: "U1"}},
		{Msg: slack.Msg{Timestamp: "1700000002.000000", Text: "reply 1", User: "U2"}},
	}, false, "", nil
}

func (m *mockSlackAPI) GetBotInfoContext(ctx context.Context, parameters slack.GetBotInfoParameters) (*slack.Bot, error) {
	return nil, fmt.Errorf("bot not found")
}

func (m *mockSlackAPI) GetEmojiContext(_ context.Context) (map[string]string, error) {
	if m.getEmojiFn != nil {
		return m.getEmojiFn()
	}
	return nil, nil
}

func (m *mockSlackAPI) PostMessage(channelID string, options ...slack.MsgOption) (string, string, error) {
	return "", "", nil
}

func (m *mockSlackAPI) PostMessageContext(ctx context.Context, channelID string, options ...slack.MsgOption) (string, string, error) {
	return "", "", nil
}

func (m *mockSlackAPI) UpdateMessage(channelID, timestamp string, options ...slack.MsgOption) (string, string, string, error) {
	return "", "", "", nil
}

func (m *mockSlackAPI) DeleteMessage(channelID, timestamp string) (string, string, error) {
	return "", "", nil
}

func (m *mockSlackAPI) AddReaction(name string, item slack.ItemRef) error {
	return nil
}

func (m *mockSlackAPI) RemoveReaction(name string, item slack.ItemRef) error {
	return nil
}

func (m *mockSlackAPI) AuthTest() (*slack.AuthTestResponse, error) {
	if m.authTestFn != nil {
		return m.authTestFn()
	}
	return nil, nil
}

func (m *mockSlackAPI) JoinConversation(channelID string) (*slack.Channel, string, []string, error) {
	return &slack.Channel{GroupConversation: slack.GroupConversation{Conversation: slack.Conversation{ID: channelID}}}, "", nil, nil
}

func (m *mockSlackAPI) GetPermalinkContext(ctx context.Context, params *slack.PermalinkParameters) (string, error) {
	if m.getPermalinkContextFn != nil {
		return m.getPermalinkContextFn(ctx, params)
	}
	return "", nil
}

func (m *mockSlackAPI) SetUserPresenceContext(ctx context.Context, presence string) error {
	if m.setUserPresenceContextFn != nil {
		return m.setUserPresenceContextFn(ctx, presence)
	}
	return nil
}

func (m *mockSlackAPI) SetUserCustomStatusContext(ctx context.Context, statusText, statusEmoji string, statusExpiration int64) error {
	if m.setUserCustomStatusContextFn != nil {
		return m.setUserCustomStatusContextFn(ctx, statusText, statusEmoji, statusExpiration)
	}
	return nil
}

func (m *mockSlackAPI) GetUserPresenceContext(ctx context.Context, user string) (*slack.UserPresence, error) {
	if m.getUserPresenceContextFn != nil {
		return m.getUserPresenceContextFn(ctx, user)
	}
	return &slack.UserPresence{}, nil
}

func (m *mockSlackAPI) SetSnoozeContext(ctx context.Context, minutes int) (*slack.DNDStatus, error) {
	if m.setSnoozeContextFn != nil {
		return m.setSnoozeContextFn(ctx, minutes)
	}
	return &slack.DNDStatus{}, nil
}

func (m *mockSlackAPI) EndSnoozeContext(ctx context.Context) (*slack.DNDStatus, error) {
	if m.endSnoozeContextFn != nil {
		return m.endSnoozeContextFn(ctx)
	}
	return &slack.DNDStatus{}, nil
}

func (m *mockSlackAPI) EndDNDContext(ctx context.Context) error {
	if m.endDNDContextFn != nil {
		return m.endDNDContextFn(ctx)
	}
	return nil
}

func (m *mockSlackAPI) GetDNDInfoContext(ctx context.Context, user *string, options ...slack.ParamOption) (*slack.DNDStatus, error) {
	if m.getDNDInfoContextFn != nil {
		return m.getDNDInfoContextFn(ctx, user, options...)
	}
	return &slack.DNDStatus{}, nil
}

func (m *mockSlackAPI) GetDNDTeamInfoContext(ctx context.Context, users []string, options ...slack.ParamOption) (map[string]slack.DNDStatus, error) {
	if m.getDNDTeamInfoContextFn != nil {
		return m.getDNDTeamInfoContextFn(ctx, users, options...)
	}
	return map[string]slack.DNDStatus{}, nil
}

func (m *mockSlackAPI) GetUploadURLExternalContext(ctx context.Context, params slack.GetUploadURLExternalParameters) (*slack.GetUploadURLExternalResponse, error) {
	if m.getUploadURLExternalContextFn != nil {
		return m.getUploadURLExternalContextFn(ctx, params)
	}
	return nil, nil
}

func (m *mockSlackAPI) UploadToURL(ctx context.Context, params slack.UploadToURLParameters) error {
	if m.uploadToURLFn != nil {
		return m.uploadToURLFn(ctx, params)
	}
	return nil
}

func (m *mockSlackAPI) CompleteUploadExternalContext(ctx context.Context, params slack.CompleteUploadExternalParameters) (*slack.CompleteUploadExternalResponse, error) {
	if m.completeUploadExternalContextFn != nil {
		return m.completeUploadExternalContextFn(ctx, params)
	}
	return nil, nil
}

func (m *mockSlackAPI) GetUsersInConversationContext(ctx context.Context, params *slack.GetUsersInConversationParameters) ([]string, string, error) {
	if m.getUsersInConversationContextFn != nil {
		return m.getUsersInConversationContextFn(ctx, params)
	}
	return nil, "", nil
}

func TestUploadFile_Success(t *testing.T) {
	rec := &uploadRecorder{}
	rec.install()
	c := &Client{api: rec}

	r := strings.NewReader("fake-png-bytes")
	f, err := c.UploadFile(context.Background(), "C1", "", "screenshot.png", r, 14, "look at this")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if f.ID != "F1" {
		t.Errorf("expected FileSummary ID F1, got %q", f.ID)
	}
	if len(rec.completes) != 1 {
		t.Fatalf("completeUploadExternal calls = %d, want 1", len(rec.completes))
	}
	got := rec.completes[0]
	if got.Channel != "C1" {
		t.Errorf("expected Channel=C1, got %q", got.Channel)
	}
	if len(got.Files) != 1 || got.Files[0].ID != "F1" {
		t.Errorf("complete files = %+v, want one file F1", got.Files)
	}
	if len(rec.gets) != 1 || rec.gets[0].FileName != "screenshot.png" || rec.gets[0].FileSize != 14 {
		t.Errorf("getUploadURL = %+v, want screenshot.png size 14", rec.gets)
	}
	if got.InitialComment != "look at this" {
		t.Errorf("expected InitialComment, got %q", got.InitialComment)
	}
	if got.ThreadTimestamp != "" {
		t.Errorf("expected empty ThreadTimestamp, got %q", got.ThreadTimestamp)
	}
	if len(rec.bodies) != 1 || rec.bodies[0] != "fake-png-bytes" {
		t.Errorf("uploaded body = %q, want fake-png-bytes", rec.bodies)
	}
}

func TestUploadFile_Thread(t *testing.T) {
	rec := &uploadRecorder{}
	rec.install()
	c := &Client{api: rec}

	_, err := c.UploadFile(context.Background(), "C1", "1700000000.000100", "x.png",
		strings.NewReader("x"), 1, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rec.completes) != 1 {
		t.Fatalf("completeUploadExternal calls = %d, want 1", len(rec.completes))
	}
	got := rec.completes[0]
	if got.ThreadTimestamp != "1700000000.000100" {
		t.Errorf("expected ThreadTimestamp set, got %q", got.ThreadTimestamp)
	}
	if got.InitialComment != "" {
		t.Errorf("expected empty InitialComment, got %q", got.InitialComment)
	}
	if len(got.Files) != 1 {
		t.Errorf("complete files = %d, want 1", len(got.Files))
	}
}

func TestUploadFile_ErrorWraps(t *testing.T) {
	rec := &uploadRecorder{getErr: errors.New("not_authorized"), getErrOn: 1}
	rec.install()
	c := &Client{api: rec}

	_, err := c.UploadFile(context.Background(), "C1", "", "x.png",
		strings.NewReader("x"), 1, "")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "x.png") {
		t.Errorf("expected error to mention filename, got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "not_authorized") {
		t.Errorf("expected error to wrap underlying, got %q", err.Error())
	}
	if len(rec.completes) != 0 {
		t.Errorf("completeUploadExternal calls = %d, want 0", len(rec.completes))
	}
}

// deriveAPIBaseURL turns the team URL returned by auth.test (e.g.
// "https://hackclub.enterprise.slack.com/") into the API base URL we send
// requests to ("https://hackclub.enterprise.slack.com/api/"). Empty or
// malformed input falls back to the canonical "https://slack.com/api/".
func TestDeriveAPIBaseURL(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "enterprise grid URL",
			in:   "https://hackclub.enterprise.slack.com/",
			want: "https://hackclub.enterprise.slack.com/api/",
		},
		{
			name: "standard workspace URL",
			in:   "https://myteam.slack.com/",
			want: "https://myteam.slack.com/api/",
		},
		{
			name: "URL without trailing slash",
			in:   "https://myteam.slack.com",
			want: "https://myteam.slack.com/api/",
		},
		{
			name: "empty string falls back",
			in:   "",
			want: "https://slack.com/api/",
		},
		{
			name: "non-slack host falls back",
			in:   "https://evil.example.com/",
			want: "https://slack.com/api/",
		},
		{
			name: "garbage input falls back",
			in:   "not a url",
			want: "https://slack.com/api/",
		},
		{
			name: "missing scheme falls back",
			in:   "myteam.slack.com",
			want: "https://slack.com/api/",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := deriveAPIBaseURL(tc.in)
			if got != tc.want {
				t.Errorf("deriveAPIBaseURL(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestConnect_DiscoversEnterpriseAPIBaseURL(t *testing.T) {
	mock := &mockSlackAPI{
		authTestFn: func() (*slack.AuthTestResponse, error) {
			return &slack.AuthTestResponse{
				URL:    "https://hackclub.enterprise.slack.com/",
				TeamID: "T1",
				UserID: "U1",
			}, nil
		},
	}
	c := &Client{api: mock}
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	want := "https://hackclub.enterprise.slack.com/api/"
	if c.apiBaseURL != want {
		t.Errorf("apiBaseURL = %q, want %q", c.apiBaseURL, want)
	}
	if c.teamID != "T1" {
		t.Errorf("teamID = %q, want %q", c.teamID, "T1")
	}
}

func TestConnect_DiscoversStandardWorkspaceAPIBaseURL(t *testing.T) {
	mock := &mockSlackAPI{
		authTestFn: func() (*slack.AuthTestResponse, error) {
			return &slack.AuthTestResponse{
				URL:    "https://myteam.slack.com/",
				Team:   "My Team",
				TeamID: "T1",
				UserID: "U1",
				User:   "grant",
			}, nil
		},
	}
	c := &Client{api: mock}
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	want := "https://myteam.slack.com/api/"
	if c.apiBaseURL != want {
		t.Errorf("apiBaseURL = %q, want %q", c.apiBaseURL, want)
	}
	if got := c.TeamName(); got != "My Team" {
		t.Errorf("TeamName() = %q, want %q", got, "My Team")
	}
	if got := c.TeamSubdomain(); got != "myteam" {
		t.Errorf("TeamSubdomain() = %q, want %q", got, "myteam")
	}
	if got := c.UserName(); got != "grant" {
		t.Errorf("UserName() = %q, want %q", got, "grant")
	}
}

func TestConnect_FallsBackWhenAuthTestURLIsEmpty(t *testing.T) {
	mock := &mockSlackAPI{
		authTestFn: func() (*slack.AuthTestResponse, error) {
			return &slack.AuthTestResponse{
				URL:    "",
				TeamID: "T1",
				UserID: "U1",
			}, nil
		},
	}
	c := &Client{api: mock}
	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	want := "https://slack.com/api/"
	if c.apiBaseURL != want {
		t.Errorf("apiBaseURL = %q, want %q", c.apiBaseURL, want)
	}
}

// MarkChannel must POST to the workspace-specific API host so it works on
// enterprise grid workspaces, not just to slack.com.
func TestMarkChannel_UsesAPIBaseURL(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := &Client{
		token:      "xoxc-test",
		cookie:     "d-cookie",
		apiBaseURL: srv.URL + "/api/",
		httpClient: srv.Client(),
	}
	if err := c.MarkChannel(context.Background(), "C1", "1700000000.000100"); err != nil {
		t.Fatalf("MarkChannel: %v", err)
	}
	if gotPath != "/api/conversations.mark" {
		t.Errorf("path = %q, want %q", gotPath, "/api/conversations.mark")
	}
}

func TestMarkThread_UsesAPIBaseURL(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := &Client{
		token:      "xoxc-test",
		cookie:     "d-cookie",
		apiBaseURL: srv.URL + "/api/",
		httpClient: srv.Client(),
	}
	if err := c.MarkThread(context.Background(), "C1", "1700000000.000100", "1700000001.000200"); err != nil {
		t.Fatalf("MarkThread: %v", err)
	}
	if gotPath != "/api/subscriptions.thread.mark" {
		t.Errorf("path = %q, want %q", gotPath, "/api/subscriptions.thread.mark")
	}
}

// NewClient must give the resulting Client a non-empty apiBaseURL so that
// methods called before Connect() (or in tests that bypass Connect) still
// produce well-formed URLs. The default is the canonical slack.com host.
func TestNewClient_HasDefaultAPIBaseURL(t *testing.T) {
	c := NewClient("xoxc-test", "d-cookie")
	if c.apiBaseURL != "https://slack.com/api/" {
		t.Errorf("apiBaseURL = %q, want %q", c.apiBaseURL, "https://slack.com/api/")
	}
}

// NewClient must likewise give the Client a wsBaseURL, since StartWebSocket
// builds its URL from that field alone. The value is pinned literally rather
// than compared against defaultWSBaseURL: the host is the one the official
// web client dials, and changing it silently would move slk's event socket
// off the browser's path.
func TestNewClient_HasDefaultWSBaseURL(t *testing.T) {
	c := NewClient("xoxc-test", "d-cookie")
	if c.wsBaseURL != "wss://wss-primary.slack.com" {
		t.Errorf("wsBaseURL = %q, want %q", c.wsBaseURL, "wss://wss-primary.slack.com")
	}
}

// newTestClient returns a *Client wired to point at the given test server.
// Internal helpers like markChannel use c.httpClient (set here) and
// c.apiBaseURL (which defaults to https://slack.com/api/ in production).
// We deliberately reuse the existing apiBaseURL field rather than introducing
// a parallel markBaseURL so that mark endpoints continue to honor enterprise
// grid host discovery (see TestMarkChannel_UsesAPIBaseURL).
func newTestClient(server *httptest.Server) *Client {
	return &Client{
		token:      "xoxc-test",
		cookie:     "test-cookie",
		httpClient: server.Client(),
		apiBaseURL: server.URL + "/api/",
	}
}

func TestMarkChannel_PostsCorrectForm(t *testing.T) {
	var gotPath, gotAuth, gotContentType, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.MarkChannel(context.Background(), "C123", "1700000000.000100"); err != nil {
		t.Fatalf("MarkChannel: %v", err)
	}

	if !strings.HasSuffix(gotPath, "/conversations.mark") {
		t.Errorf("path: got %q, want suffix /conversations.mark", gotPath)
	}
	// The hand-rolled endpoints used to send Authorization: Bearer; that's
	// an OAuth/server-side pattern browsers never use against app.slack.com.
	// Combined with the browser-shaped headers BrowserTransport injects it
	// looks contradictory to Slack's anomaly detector and was logging
	// Enterprise Grid users out (issue #5). Token now goes in the form body.
	if gotAuth != "" {
		t.Errorf("auth: got %q, want empty (token belongs in form body)", gotAuth)
	}
	if gotContentType != "application/x-www-form-urlencoded" {
		t.Errorf("content-type: got %q", gotContentType)
	}
	form, _ := url.ParseQuery(gotBody)
	if form.Get("token") != "xoxc-test" {
		t.Errorf("token: got %q, want xoxc-test", form.Get("token"))
	}
	if form.Get("channel") != "C123" {
		t.Errorf("channel: got %q", form.Get("channel"))
	}
	if form.Get("ts") != "1700000000.000100" {
		t.Errorf("ts: got %q", form.Get("ts"))
	}
}

func TestMarkThread_PostsReadOne(t *testing.T) {
	var gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.MarkThread(context.Background(), "C1", "P1", "R5"); err != nil {
		t.Fatalf("MarkThread: %v", err)
	}

	if !strings.HasSuffix(gotPath, "/subscriptions.thread.mark") {
		t.Errorf("path: got %q", gotPath)
	}
	form, _ := url.ParseQuery(gotBody)
	if form.Get("channel") != "C1" || form.Get("thread_ts") != "P1" || form.Get("ts") != "R5" {
		t.Errorf("form: %v", form)
	}
	if form.Get("read") != "1" {
		t.Errorf("expected read=1, got %q", form.Get("read"))
	}
}

func TestMarkThread_EmptyArgs_NoOp(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if err := c.MarkThread(context.Background(), "", "P1", "R5"); err != nil {
		t.Errorf("expected nil err on empty channelID, got %v", err)
	}
	if err := c.MarkThread(context.Background(), "C1", "", "R5"); err != nil {
		t.Errorf("expected nil err on empty threadTS, got %v", err)
	}
	if called {
		t.Error("expected no HTTP call when args are empty")
	}
}

func TestSendReply_BuildsRichTextBlock(t *testing.T) {
	api, getForm, closeFn := newTestSlackAPI(t, `{"ok":true,"ts":"1700000000.000200","channel":"C1"}`)
	defer closeFn()
	c := &Client{api: api}

	ts, sentMrkdwn, err := c.SendReply(context.Background(), "C1", "1700000000.000100", "see [docs](https://x.com)", false)
	if err != nil {
		t.Fatalf("SendReply: %v", err)
	}
	if ts != "1700000000.000200" {
		t.Errorf("ts = %q", ts)
	}
	if sentMrkdwn != "see <https://x.com|docs>" {
		t.Errorf("sentMrkdwn = %q", sentMrkdwn)
	}
	form := getForm()
	if form.Get("text") != "see <https://x.com|docs>" {
		t.Errorf("wire text = %q", form.Get("text"))
	}
	if form.Get("blocks") == "" {
		t.Error("blocks form value empty; expected rich_text block")
	}
	if form.Get("thread_ts") != "1700000000.000100" {
		t.Errorf("thread_ts = %q, want parent ts", form.Get("thread_ts"))
	}
	if form.Get("reply_broadcast") != "" {
		t.Errorf("reply_broadcast = %q, want unset for plain reply", form.Get("reply_broadcast"))
	}
}

func TestSendReply_BroadcastSetsReplyBroadcast(t *testing.T) {
	// A broadcast reply (Slack's "Also send to #channel") must carry
	// reply_broadcast=true on the wire so Slack surfaces it in the
	// parent channel feed with the thread_broadcast subtype.
	api, getForm, closeFn := newTestSlackAPI(t, `{"ok":true,"ts":"1700000000.000300","channel":"C1"}`)
	defer closeFn()
	c := &Client{api: api}

	_, _, err := c.SendReply(context.Background(), "C1", "1700000000.000100", "heads up", true)
	if err != nil {
		t.Fatalf("SendReply(broadcast): %v", err)
	}
	form := getForm()
	if got := form.Get("reply_broadcast"); got != "true" {
		t.Errorf("reply_broadcast = %q, want %q", got, "true")
	}
	if form.Get("thread_ts") != "1700000000.000100" {
		t.Errorf("thread_ts = %q, want parent ts", form.Get("thread_ts"))
	}
}

func TestEditMessage_BuildsRichTextBlock(t *testing.T) {
	api, getForm, closeFn := newTestSlackAPI(t, `{"ok":true,"channel":"C1","ts":"1700000000.000100","text":"_old_ text"}`)
	defer closeFn()
	c := &Client{api: api}

	sentMrkdwn, err := c.EditMessage(context.Background(), "C1", "1700000000.000100", "*new* text")
	if err != nil {
		t.Fatalf("EditMessage: %v", err)
	}
	if sentMrkdwn != "*new* text" {
		t.Errorf("sentMrkdwn = %q", sentMrkdwn)
	}
	form := getForm()
	if form.Get("text") != "*new* text" {
		t.Errorf("wire text = %q", form.Get("text"))
	}
	if form.Get("ts") != "1700000000.000100" {
		t.Errorf("ts = %q", form.Get("ts"))
	}
	if form.Get("channel") != "C1" {
		t.Errorf("channel = %q", form.Get("channel"))
	}
	if form.Get("blocks") == "" {
		t.Error("blocks form value empty; expected rich_text block")
	}
}

func TestNewClient_UsesBrowserTransport(t *testing.T) {
	var gotHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true,"team_id":"T1","user_id":"U1","url":"https://example.slack.com/"}`)
	}))
	defer srv.Close()

	// Build a Client via NewClient, then point its slack-go api at our
	// httptest server. Use slack.OptionAPIURL on a fresh slack-go client
	// that shares the SAME http.Client we built — so the BrowserTransport
	// is exercised.
	c := NewClient("xoxc-test", "test-cookie")
	c.api = slack.New(
		c.token,
		slack.OptionHTTPClient(c.httpClient),
		slack.OptionAPIURL(srv.URL+"/"),
	)

	// BrowserTransport only injects headers on *.slack.com hosts. httptest
	// binds to 127.0.0.1 so the headers won't appear on the wire here —
	// header-injection coverage lives in internal/slackhttp/transport_test.go.
	// This test only verifies the wiring contract.
	if _, ok := c.httpClient.Transport.(*slackhttp.BrowserTransport); !ok {
		t.Fatalf("c.httpClient.Transport = %T; want *slackhttp.BrowserTransport", c.httpClient.Transport)
	}

	// Sanity check: a real call goes through and reaches the server.
	if _, err := c.api.AuthTest(); err != nil {
		t.Fatalf("AuthTest: %v", err)
	}
	if gotHeaders == nil {
		t.Fatal("server never received a request")
	}
}

// TestStartWebSocket_SendsChromeUpgradeHeaders checks what actually
// reaches the wire on an upgrade, as opposed to
// TestWSUpgradeHeaders_OmitsXHROnlyHeaders, which only inspects the map.
// The name deliberately says "ChromeUpgrade" rather than "Browser": the
// WS handshake carries a different, smaller set than the browser headers
// BrowserTransport puts on ordinary HTTP requests.
//
// This drives StartWebSocket end-to-end rather than dialing with
// wsUpgradeHeaders() directly, so that severing the two — passing nil
// headers to dialer.Dial, say — fails here instead of silently turning
// wsUpgradeHeaders into dead code that the rest of the suite still
// happily exercises.
func TestStartWebSocket_SendsChromeUpgradeHeaders(t *testing.T) {
	// Spin up an httptest server that completes the WS upgrade and
	// reports the upgrade request's headers back over a channel (rather
	// than a shared var, which the race detector would flag).
	gotCh := make(chan http.Header, 1)
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			select {
			case gotCh <- r.Header.Clone():
			default:
			}
			return true
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Logf("upgrade failed: %v", err)
			return
		}
		conn.Close()
	}))
	defer srv.Close()

	// wsBaseURL is the seam: in production it is defaultWSBaseURL, here
	// it points at the test server. Everything else about the URL —
	// every query parameter — is StartWebSocket's own, and is part of
	// the protocol fingerprint we are impersonating.
	c := &Client{
		token:     "xoxc-test",
		cookie:    "d-cookie",
		teamID:    "T12345",
		wsBaseURL: "ws://" + srv.Listener.Addr().String(),
	}
	if err := c.StartWebSocket(&mockEventHandler{}); err != nil {
		t.Fatalf("StartWebSocket: %v", err)
	}
	// The server hangs up immediately; wait for the read loop to notice
	// so the goroutine doesn't outlive the test.
	defer func() { <-c.WsDone() }()

	var gotHeaders http.Header
	select {
	case gotHeaders = <-gotCh:
	case <-time.After(5 * time.Second):
		t.Fatal("server never received an upgrade request")
	}

	// The five headers real Chrome sends on a WS upgrade.
	wantPresent := map[string]string{
		"User-Agent":      slackhttp.UserAgent(),
		"Accept-Language": "en-US,en;q=0.9",
		"Cache-Control":   "no-cache",
		"Pragma":          "no-cache",
		"Origin":          "https://app.slack.com",
	}
	for k, want := range wantPresent {
		if got := gotHeaders.Get(k); got != want {
			t.Errorf("upgrade header %s = %q; want %q", k, got, want)
		}
	}

	// Real Chrome sends none of these on a WS upgrade — verified against
	// the status-101 upgrades in the 2026-07-30 captures. An earlier
	// version of slk sent Sec-Fetch-Dest: websocket on the mistaken
	// belief that browsers do; that made slk separable.
	for _, k := range []string{
		"Accept", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest",
		"Sec-Ch-Ua", "Sec-Ch-Ua-Mobile", "Sec-Ch-Ua-Platform", "Priority", "Referer",
	} {
		if got := gotHeaders.Get(k); got != "" {
			t.Errorf("upgrade header %s = %q; want absent (real Chrome omits it)", k, got)
		}
	}
}

func (m *mockSlackAPI) OpenConversationContext(ctx context.Context, params *slack.OpenConversationParameters) (*slack.Channel, bool, bool, error) {
	if m.openConversationContextFn != nil {
		return m.openConversationContextFn(ctx, params)
	}
	return nil, false, false, nil
}

func (m *mockSlackAPI) GetConversationInfoContext(ctx context.Context, input *slack.GetConversationInfoInput) (*slack.Channel, error) {
	return nil, nil
}

func TestWSUpgradeHeaders_OmitsXHROnlyHeaders(t *testing.T) {
	h := wsUpgradeHeaders()
	// Real Chrome omits all of these on a WebSocket upgrade. slk
	// previously sent Sec-Fetch-Dest: websocket on the mistaken belief
	// that browsers do; the 2026-07-30 captures show they send no
	// Sec-Fetch-* header at all.
	for _, k := range []string{
		"Accept", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest",
		"Sec-Ch-Ua", "Sec-Ch-Ua-Mobile", "Sec-Ch-Ua-Platform", "Priority", "Referer",
	} {
		if got := h.Get(k); got != "" {
			t.Errorf("wsUpgradeHeaders()[%s] = %q; want absent", k, got)
		}
	}
	if h.Get("User-Agent") == "" {
		t.Error("wsUpgradeHeaders() missing User-Agent")
	}
	if h.Get("Origin") != "https://app.slack.com" {
		t.Errorf("wsUpgradeHeaders() Origin = %q; want https://app.slack.com", h.Get("Origin"))
	}
}

// --- Envelope wiring (Task 7) ---------------------------------------

// pointClientAtTestServer makes the client's requests to slack.com land
// on srv without changing the URL the client builds.
//
// BrowserTransport only decorates *.slack.com hosts, so a test that
// pointed apiBaseURL straight at the 127.0.0.1 httptest address would
// silently skip every envelope param and every browser header — and
// would then "pass" only if we weakened it to assert struct fields
// instead of wire bytes. Redirecting inside the dialer instead keeps
// req.URL.Host genuinely "slack.com" (exactly as in production) while
// the bytes go to the test server, so the production decoration path
// runs for real.
//
// It deliberately reaches through c.httpClient.Transport rather than
// replacing it: swapping only BrowserTransport.Inner leaves the Env
// NewClient installed in place, so the test fails if NewClient stops
// wiring it.
func pointClientAtTestServer(t *testing.T, c *Client, srv *httptest.Server) {
	t.Helper()
	bt, ok := c.httpClient.Transport.(*slackhttp.BrowserTransport)
	if !ok {
		t.Fatalf("client transport is %T; want *slackhttp.BrowserTransport", c.httpClient.Transport)
	}
	addr := srv.Listener.Addr().String()
	bt.Inner = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}
	c.apiBaseURL = "http://slack.com/api/"
}

func TestClient_EnvelopeExistsAndIsPreBoot(t *testing.T) {
	c := NewClient("xoxc-test", "d-cookie")
	if c.Envelope() == nil {
		t.Fatal("Envelope() is nil; want a non-nil envelope")
	}
	if got := c.Envelope().TeamID(); got != "" {
		t.Errorf("TeamID() = %q before Connect; want empty (pre-boot phase)", got)
	}
}

func TestClient_ConnectSetsEnvelopeTeamID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"url":"https://acme.slack.com/","team":"Acme","user":"grant","team_id":"T04T4TH8W","user_id":"U123"}`))
	}))
	defer srv.Close()

	c := NewClient("xoxc-test", "d-cookie")
	c.apiBaseURL = srv.URL + "/api/"
	c.api = slack.New("xoxc-test",
		slack.OptionHTTPClient(c.httpClient),
		slack.OptionAPIURL(c.apiBaseURL))

	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if got := c.Envelope().TeamID(); got != "T04T4TH8W" {
		t.Errorf("Envelope().TeamID() = %q after Connect; want T04T4TH8W", got)
	}
}

func TestClient_RequestsCarryEnvelopeParams(t *testing.T) {
	// End-to-end: a real call through the client's http.Client must
	// arrive with the envelope on it. This is the test that proves the
	// wiring, not just that the field exists.
	var gotQuery url.Values
	var gotUA, gotSecCHUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		gotUA = r.Header.Get("User-Agent")
		gotSecCHUA = r.Header.Get("Sec-Ch-Ua")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := NewClient("xoxc-test", "d-cookie")
	pointClientAtTestServer(t, c, srv)
	c.Envelope().SetTeamID("T04T4TH8W")

	if _, err := c.postForm(context.Background(), "conversations.mark", url.Values{"channel": {"C123"}}); err != nil {
		t.Fatalf("postForm: %v", err)
	}

	for _, k := range []string{"_x_id", "_x_version_ts", "slack_route", "_x_csid", "fp", "_x_num_retries"} {
		if gotQuery.Get(k) == "" {
			t.Errorf("request missing envelope param %s (query: %v)", k, gotQuery)
		}
	}
	if gotQuery.Get("slack_route") != "T04T4TH8W" {
		t.Errorf("slack_route = %q; want T04T4TH8W", gotQuery.Get("slack_route"))
	}
	if gotUA == "" || gotSecCHUA == "" {
		t.Errorf("browser headers missing: UA=%q sec-ch-ua=%q", gotUA, gotSecCHUA)
	}
}

// --- client.shouldReload (Task 8) -----------------------------------

// postForm must treat a non-2xx as a failure rather than handing the
// caller whatever bytes came back. Slack's Web API answers 200 even for
// {"ok":false}, so a 5xx here is a proxy/edge failure — and it can
// still carry a body that parses cleanly, which is how it used to slip
// through as an apparent success.
func TestPostForm_NonOKStatusIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := NewClient("xoxc-test", "d-cookie")
	pointClientAtTestServer(t, c, srv)

	body, err := c.postForm(context.Background(), "users.prefs.get", nil)
	if err == nil {
		t.Fatalf("postForm returned nil error on HTTP 502 (body: %s)", body)
	}
	if !strings.Contains(err.Error(), "502") {
		t.Errorf("error = %v; want it to mention the 502 status", err)
	}
}

// TestAPIHTTPClient_FallbackCarriesEnvelope pins the one remaining
// newCookieHTTPClient call site inside Client. It is reached only by
// Clients constructed directly in tests (NewClient always sets
// httpClient), so no wire-level test exercises it — and without this,
// dropping the envelope there would again be a silent mutation.
func TestAPIHTTPClient_FallbackCarriesEnvelope(t *testing.T) {
	env := slackhttp.NewEnvelope()
	c := &Client{cookie: "d-cookie", envelope: env}

	got := c.apiHTTPClient()
	bt, ok := got.Transport.(*slackhttp.BrowserTransport)
	if !ok {
		t.Fatalf("fallback transport is %T; want *slackhttp.BrowserTransport", got.Transport)
	}
	if bt.Env != env {
		t.Errorf("fallback transport Env = %p; want the client's envelope %p", bt.Env, env)
	}
	if got.Jar == nil {
		t.Error("fallback client has no cookie jar; the d cookie would not be sent")
	}

	// And when httpClient is set, that exact client is returned —
	// never a fresh one, which is what made the three endpoints above
	// unreachable from the test harness.
	shared := &http.Client{}
	c.httpClient = shared
	if c.apiHTTPClient() != shared {
		t.Error("apiHTTPClient() built a new client while c.httpClient was set")
	}
}

// TestPostForm_BodyFieldOrderIsAlphabeticalThenEnvelope pins what
// postForm actually puts on the wire. It is a characterization test:
// the alphabetical lead it asserts is a known, deliberate residual
// divergence, not the shape the official client emits.
//
// postForm builds its body with url.Values.Encode(), which SORTS keys.
// So slk emits `channel=…&include_all_metadata=0&inclusive=0&limit=50&
// token=…` — perfectly alphabetized — and only the four-field _x_*
// envelope the transport appends is in the client's captured order.
//
// It is not fixed here because the fix would be partial and would make
// things worse rather than better. slack-go builds its own bodies with
// the same url.Values.Encode() (misc.go postForm) and is out of reach
// from this package, so ordering postForm's handful of hand-rolled
// endpoints would give slk TWO distinguishable body shapes — hand-
// ordered on ~6 endpoints, sorted on ~50 — where the official client
// has one. The real fix is the deferred multipart conversion, which
// rebuilds every body at the transport chokepoint and can impose one
// order on all of them; see the residual-divergence table in
// gammons/slk/docs/superpowers/plans/2026-07-30-grid-parity-phase1-outcomes.md.
//
// The golden fixture test cannot cover this: it hands the transport a
// hand-written literal body, so it only proves appendQuery does not
// reorder its input. This test drives the real production body
// builder.
func TestPostForm_BodyFieldOrderIsAlphabeticalThenEnvelope(t *testing.T) {
	var raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		raw = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := NewClient("xoxc-test", "d-cookie")
	pointClientAtTestServer(t, c, srv)
	c.Envelope().SetTeamID("T04T4TH8W")

	// Deliberately supplied out of alphabetical order, so a body that
	// came back sorted can only have been sorted by postForm.
	if _, err := c.postForm(context.Background(), "conversations.history", url.Values{
		"limit":                {"50"},
		"channel":              {"C123"},
		"inclusive":            {"0"},
		"include_all_metadata": {"0"},
	}); err != nil {
		t.Fatalf("postForm: %v", err)
	}

	const want = "channel=C123&include_all_metadata=0&inclusive=0&limit=50&token=xoxc-test" +
		"&_x_reason=message-pane%2FrequestHistory&_x_mode=online&_x_sonic=true&_x_app_name=client"
	if raw != want {
		t.Errorf("postForm body =\n  %s\nwant\n  %s\n\n"+
			"If the lead is no longer alphabetical, postForm stopped using url.Values.Encode(): "+
			"that is an improvement only if slack-go's bodies were fixed too, otherwise slk now "+
			"emits two different body shapes. Update the residual-divergence table either way.", raw, want)
	}
}

func TestMarkChannel_NotOK_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_auth"}`))
	}))
	defer srv.Close()

	err := newTestClient(srv).MarkChannel(context.Background(), "C123", "1700000000.000100")
	if err == nil {
		t.Fatal("MarkChannel: want error for ok:false, got nil")
	}
	if !strings.Contains(err.Error(), "invalid_auth") {
		t.Errorf("error should name the Slack error code, got %q", err)
	}
}

func TestMarkChannel_HTTP500_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`<html>nope</html>`))
	}))
	defer srv.Close()

	if err := newTestClient(srv).MarkChannel(context.Background(), "C123", "1700000000.000100"); err == nil {
		t.Fatal("MarkChannel: want error for HTTP 500, got nil")
	}
}

func TestMarkThread_NotOK_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":false,"error":"thread_not_found"}`))
	}))
	defer srv.Close()

	err := newTestClient(srv).MarkThread(context.Background(), "C1", "P1", "R5")
	if err == nil {
		t.Fatal("MarkThread: want error for ok:false, got nil")
	}
	if !strings.Contains(err.Error(), "thread_not_found") {
		t.Errorf("error should name the Slack error code, got %q", err)
	}
}

// The mark helpers must reject a 200 with an empty body. Slack always
// returns a JSON envelope, so an empty 200 is a proxy/edge failure, not a
// successful mark. Treating it as success would silently drop read state —
// the failure mode issue #159 exists to eliminate. Pinned explicitly
// because every other mark stub in this file now returns {"ok":true}, so
// nothing else would catch a regression here.
func TestMarkChannel_EmptyBody_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := newTestClient(srv).MarkChannel(context.Background(), "C123", "1700000000.000100"); err == nil {
		t.Fatal("MarkChannel: want error for empty 200 body, got nil")
	}
}

// Same constraint on the thread path: parseOKResponse is shared, but
// markChannel and markThread call it independently.
func TestMarkThread_EmptyBody_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := newTestClient(srv).MarkThread(context.Background(), "C1", "P1", "R5"); err == nil {
		t.Fatal("MarkThread: want error for empty 200 body, got nil")
	}
}

// A 200 carrying an HTML error page (captive portal, gateway, edge node)
// is not a successful mark either.
func TestMarkChannel_NonJSONBody_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<html>gateway</html>`))
	}))
	defer srv.Close()

	if err := newTestClient(srv).MarkChannel(context.Background(), "C123", "1700000000.000100"); err == nil {
		t.Fatal("MarkChannel: want error for non-JSON 200 body, got nil")
	}
}

// TestHandRolledEndpoints_FormBodyTokenNoBearer verifies that every
// undocumented endpoint slk calls directly sends the xoxc token in the
// form body (the browser-client convention) rather than as Authorization:
// Bearer (an OAuth pattern). Mixing Bearer with the browser-like headers
// BrowserTransport injects is a contradictory request signature that
// triggers Enterprise Grid anomaly detection (issue #5).
//
// One test, multiple endpoints — each subtest is one hand-rolled endpoint.
func TestHandRolledEndpoints_FormBodyTokenNoBearer(t *testing.T) {
	type capture struct {
		auth    string
		bodyTok string
		path    string
	}

	cases := []struct {
		name string
		// Body the test server returns. Must be valid for the parser
		// inside the endpoint we're calling, otherwise the call errors
		// before our assertions run.
		respBody string
		// Drive the endpoint through Client.
		call func(t *testing.T, c *Client)
	}{
		{
			name:     "MarkChannel",
			respBody: `{"ok":true}`,
			call: func(t *testing.T, c *Client) {
				if err := c.MarkChannel(context.Background(), "C1", "1700000000.000100"); err != nil {
					t.Fatalf("MarkChannel: %v", err)
				}
			},
		},
		{
			name:     "MarkThread",
			respBody: `{"ok":true}`,
			call: func(t *testing.T, c *Client) {
				if err := c.MarkThread(context.Background(), "C1", "1700000000.000100", "1700000001.000200"); err != nil {
					t.Fatalf("MarkThread: %v", err)
				}
			},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			var got capture
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got.auth = r.Header.Get("Authorization")
				got.path = r.URL.Path
				if err := r.ParseForm(); err != nil {
					t.Errorf("ParseForm: %v", err)
				}
				got.bodyTok = r.PostForm.Get("token")
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.respBody))
			}))
			defer srv.Close()

			c := &Client{
				token:      "xoxc-test",
				cookie:     "d-cookie",
				apiBaseURL: srv.URL + "/api/",
				httpClient: srv.Client(),
			}
			tc.call(t, c)

			if got.auth != "" {
				t.Errorf("Authorization header present: %q; want empty (browser clients don't send Bearer to app.slack.com)", got.auth)
			}
			if got.bodyTok != "xoxc-test" {
				t.Errorf("form body token = %q; want xoxc-test (token must be in form body, not Authorization header)", got.bodyTok)
			}
		})
	}
}

// TestHandRolledEndpoints_RouteThroughSharedClient guards the endpoints that
// used to build their own http.Client via newCookieHTTPClient instead of
// reusing c.httpClient: client.counts and users.channelSections.list.
//
// Two things were wrong with that, and this test fails on both:
//
//   - Envelope loss was undetectable. Passing nil where c.envelope
//     belongs stripped every _x_* param from three of slk's
//     highest-traffic calls (client.counts runs on every boot and every
//     reconnect) and no test in the suite noticed.
//   - They were unreachable from the harness. pointClientAtTestServer
//     redirects c.httpClient's transport; a method that ignores
//     c.httpClient dials slack.com for real, so these endpoints made
//     live outbound connections during `go test`.
//
// Driving them through pointClientAtTestServer covers both: a method
// that bypasses c.httpClient never reaches this handler, so its
// response never parses and the subtest fails before the param
// assertions run.
func TestHandRolledEndpoints_RouteThroughSharedClient(t *testing.T) {
	cases := []struct {
		name     string
		respBody string
		call     func(t *testing.T, c *Client)
	}{
		{
			name:     "MarkChannel",
			respBody: `{"ok":true}`,
			call: func(t *testing.T, c *Client) {
				if err := c.MarkChannel(context.Background(), "C1", "1700000000.000100"); err != nil {
					t.Fatalf("MarkChannel: %v", err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotQuery url.Values
			var gotHost, gotUA string
			var served bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				served = true
				gotQuery = r.URL.Query()
				gotHost = r.Host
				gotUA = r.Header.Get("User-Agent")
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.respBody))
			}))
			defer srv.Close()

			c := NewClient("xoxc-test", "d-cookie")
			pointClientAtTestServer(t, c, srv)
			c.Envelope().SetTeamID("T04T4TH8W")

			tc.call(t, c)

			if !served {
				t.Fatal("request never reached the test server; the endpoint bypassed c.httpClient " +
					"and dialed the network for real")
			}
			// req.URL.Host stays "slack.com" (only the dialer is
			// redirected), so BrowserTransport's Slack-host gate runs
			// exactly as it does in production.
			if gotHost != "slack.com" {
				t.Errorf("Host = %q; want slack.com — the request must look identical to production", gotHost)
			}
			for _, k := range []string{"_x_id", "_x_csid", "slack_route", "_x_version_ts", "fp", "_x_num_retries"} {
				if gotQuery.Get(k) == "" {
					t.Errorf("request missing envelope param %s (query: %v)", k, gotQuery)
				}
			}
			if gotQuery.Get("slack_route") != "T04T4TH8W" {
				t.Errorf("slack_route = %q; want T04T4TH8W", gotQuery.Get("slack_route"))
			}
			if gotUA == "" {
				t.Error("request carries no browser User-Agent")
			}
		})
	}
}

// TestStartWebSocket_StartArgsMatchTheCapture pins the start_args
// query param against the official client's, from the 2026-08-02
// coldboot capture:
//
//	start_args = ?agent=client&org_wide_aware=true&agent_version=1785403654
//	             &eac_cache_ts=true&cache_ts=0&name_tagging=true
//	             &only_self_subteams=true&connect_only=true&ms_latest=true
//
// slk sent only agent/connect_only/ms_latest, and at some point
// user_typing frames stopped arriving — the visible symptom was typing
// indicators silently disappearing while everything else on the socket
// kept working. Which of the missing keys gates typing delivery is not
// documented anywhere; the fix is the project's standing rule — match
// the capture, don't invent — applied in full.
func TestStartWebSocket_StartArgsMatchTheCapture(t *testing.T) {
	gotCh := make(chan url.Values, 1)
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			select {
			case gotCh <- r.URL.Query():
			default:
			}
			return true
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Logf("upgrade failed: %v", err)
			return
		}
		conn.Close()
	}))
	defer srv.Close()

	c := &Client{
		token:     "xoxc-test",
		cookie:    "d-cookie",
		teamID:    "T12345",
		wsBaseURL: "ws://" + srv.Listener.Addr().String(),
		envelope:  slackhttp.NewEnvelope(),
	}
	if err := c.StartWebSocket(&mockEventHandler{}); err != nil {
		t.Fatalf("StartWebSocket: %v", err)
	}
	defer func() { <-c.WsDone() }()

	var q url.Values
	select {
	case q = <-gotCh:
	case <-time.After(5 * time.Second):
		t.Fatal("server never received an upgrade request")
	}

	raw := q.Get("start_args")
	if raw == "" {
		t.Fatalf("no start_args in dialed URL: %v", q)
	}
	args, err := url.ParseQuery(strings.TrimPrefix(raw, "?"))
	if err != nil {
		t.Fatalf("start_args is not a query string: %q (%v)", raw, err)
	}
	want := map[string]string{
		"agent":              "client",
		"org_wide_aware":     "true",
		"agent_version":      slackhttp.DefaultVersionTS,
		"eac_cache_ts":       "true",
		"cache_ts":           "0",
		"name_tagging":       "true",
		"only_self_subteams": "true",
		"connect_only":       "true",
		"ms_latest":          "true",
	}
	for k, v := range want {
		if got := args.Get(k); got != v {
			t.Errorf("start_args[%s] = %q; want %q (from the capture)", k, got, v)
		}
	}
}
