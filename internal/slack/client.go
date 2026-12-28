package slackclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/luoxiu/slk/internal/blockkit"
	"github.com/luoxiu/slk/internal/debuglog"
	"github.com/luoxiu/slk/internal/slack/mrkdwn"
	"github.com/luoxiu/slk/internal/slackhttp"
	"github.com/slack-go/slack"
)

// SlackAPI defines the subset of the Slack API we use.
// This interface enables mocking in tests.
type SlackAPI interface {
	GetConversationsForUser(params *slack.GetConversationsForUserParameters) ([]slack.Channel, string, error)
	GetConversationHistory(params *slack.GetConversationHistoryParameters) (*slack.GetConversationHistoryResponse, error)
	GetConversationReplies(params *slack.GetConversationRepliesParameters) ([]slack.Message, bool, string, error)
	SearchMessagesContext(ctx context.Context, query string, params slack.SearchParameters) (*slack.SearchMessages, error)
	// Deliberately absent: GetConversations (conversations.list) and
	// GetUsersContext (users.list), which enumerate the whole workspace.
	// See TestSlackAPI_DeclaresNoWorkspaceEnumeration. Users arrive from
	// conversations.view's users array (the opened channel's authors),
	// edge.UsersInfo revalidation of the cache, and on-demand users.info
	// — fetched by GetUserProfile below, hand-rolled so it can decode
	// the huddle fields slack-go's UserProfile does not model.
	GetUserGroupsContext(ctx context.Context, options ...slack.GetUserGroupsOption) ([]slack.UserGroup, error)
	GetUsersInConversationContext(ctx context.Context, params *slack.GetUsersInConversationParameters) ([]string, string, error)
	GetBotInfoContext(ctx context.Context, parameters slack.GetBotInfoParameters) (*slack.Bot, error)
	GetEmojiContext(ctx context.Context) (map[string]string, error)
	PostMessage(channelID string, options ...slack.MsgOption) (string, string, error)
	PostMessageContext(ctx context.Context, channelID string, options ...slack.MsgOption) (string, string, error)
	UpdateMessage(channelID, timestamp string, options ...slack.MsgOption) (string, string, string, error)
	DeleteMessage(channelID, timestamp string) (string, string, error)
	AddReaction(name string, item slack.ItemRef) error
	RemoveReaction(name string, item slack.ItemRef) error
	GetPermalinkContext(ctx context.Context, params *slack.PermalinkParameters) (string, error)
	AuthTest() (*slack.AuthTestResponse, error)
	JoinConversation(channelID string) (*slack.Channel, string, []string, error)
	SetUserPresenceContext(ctx context.Context, presence string) error
	GetUserPresenceContext(ctx context.Context, user string) (*slack.UserPresence, error)
	SetUserCustomStatusContext(ctx context.Context, statusText, statusEmoji string, statusExpiration int64) error
	SetSnoozeContext(ctx context.Context, minutes int) (*slack.DNDStatus, error)
	EndSnoozeContext(ctx context.Context) (*slack.DNDStatus, error)
	EndDNDContext(ctx context.Context) error
	GetDNDInfoContext(ctx context.Context, user *string, options ...slack.ParamOption) (*slack.DNDStatus, error)
	// GetDNDTeamInfoContext is dnd.teamInfo. It is asked only about the
	// users slk renders a DND marker for, never the whole team.
	GetDNDTeamInfoContext(ctx context.Context, users []string, options ...slack.ParamOption) (map[string]slack.DNDStatus, error)
	// V2 external upload. Get a URL and upload the bytes for each file,
	// then complete every file ID in one call so Slack posts one message.
	GetUploadURLExternalContext(ctx context.Context, params slack.GetUploadURLExternalParameters) (*slack.GetUploadURLExternalResponse, error)
	UploadToURL(ctx context.Context, params slack.UploadToURLParameters) error
	CompleteUploadExternalContext(ctx context.Context, params slack.CompleteUploadExternalParameters) (*slack.CompleteUploadExternalResponse, error)
	OpenConversationContext(ctx context.Context, params *slack.OpenConversationParameters) (*slack.Channel, bool, bool, error)
	GetConversationInfoContext(ctx context.Context, input *slack.GetConversationInfoInput) (*slack.Channel, error)
}

// defaultAPIBaseURL is the canonical Slack Web API root used as a fallback
// before Connect() has run, when auth.test returns no usable URL, or when a
// caller never goes through NewClient (e.g., tests). It mirrors slack-go's
// internal default (slack.APIURL).
const defaultAPIBaseURL = "https://slack.com/api/"

// defaultWSBaseURL is the scheme+host slk opens its event WebSocket
// against, matching the official web client. Only the scheme and host
// live here; StartWebSocket owns the query string, which is part of the
// protocol fingerprint being impersonated.
const defaultWSBaseURL = "wss://wss-primary.slack.com"

// wsReadTimeout is how long a socket may go without a frame, a pong
// included, before it counts as dead. wsPingInterval is how often slk
// pings, short enough that one lost pong does not end the socket.
// Variables only so tests can shorten them; StartWebSocket reads them once.
var (
	wsReadTimeout  = 60 * time.Second
	wsPingInterval = 25 * time.Second
)

// Client wraps the slack-go library, providing RTM connectivity
// and a simplified Web API surface for the service layer.
// Uses browser cookie auth (xoxc token + d cookie).
type Client struct {
	api    SlackAPI
	wsConn *websocket.Conn
	wsMu   sync.Mutex
	wsDone chan struct{}
	teamID string
	userID string
	// userName is the authenticated user's handle (the Slack `name`
	// field, without an @), from auth.test.
	userName string
	// enterpriseID is the Enterprise Grid id auth.test reported, ""
	// off a grid. See IsGridMember for why it is kept.
	enterpriseID string
	token        string
	cookie       string

	// wsTrace records why and when the current socket ended, for
	// WebSocketEndReason (agentcmd_listen.go).
	wsTrace *wsTrace

	// apiBaseURL is the workspace-specific Web API root, e.g.
	// "https://slack.com/api/" for non-grid workspaces or
	// "https://hackclub.enterprise.slack.com/api/" for enterprise grids.
	// Always ends in "/" so it can be concatenated with method names.
	// Discovered from auth.test's URL field on Connect; defaults to
	// defaultAPIBaseURL until then.
	apiBaseURL string

	// wsBaseURL is the scheme+host StartWebSocket dials, e.g.
	// "wss://wss-primary.slack.com". Never ends in "/" — StartWebSocket
	// appends "/?..." itself. Set to defaultWSBaseURL by NewClient;
	// overridden by tests so the upgrade handshake can be exercised
	// against a local server, the same way apiBaseURL is.
	wsBaseURL string

	// teamURL is the raw workspace URL from auth.test's response
	// (e.g. "https://truelist-workspace.slack.com/"). Used to derive
	// the workspace subdomain for in-app permalink routing.
	teamURL string

	// teamName is the workspace's display name from auth.test's response.
	teamName string

	// httpClient is the cookie-bearing HTTP client used by both the
	// inner slack-go client and the four hand-rolled endpoint calls.
	// Stored so Connect() can rebuild the slack-go client with the
	// discovered apiBaseURL via slack.OptionAPIURL. Nil for clients
	// constructed directly in tests (e.g., &Client{api: mock}); in
	// that case Connect() leaves the existing api field alone.
	httpClient *http.Client

	// envelope carries the per-session telemetry identity Slack's web
	// client puts on every API request (_x_id, _x_csid, slack_route,
	// _x_version_ts, ...). It is owned by the Client because its
	// post-boot phase is keyed on the team id Connect discovers, and
	// because httpClient's BrowserTransport holds the same pointer —
	// so SetTeamID here changes what every subsequent request emits.
	//
	// Nil for clients constructed directly in tests
	// (e.g. &Client{api: mock}); BrowserTransport treats a nil Env as
	// "send no envelope params", so those clients still work.
	envelope *slackhttp.Envelope

	// wsLive is true while the WebSocket event owner runs. A send only
	// looks its links up for chips (link_chips.go) when it is, because
	// the answer comes over the socket.
	wsLive atomic.Bool

	// unfurls routes unfurl_preview_updated frames to those lookups.
	unfurls unfurlWaiters
}

// NewClient creates a new Slack client using browser cookie auth.
// xoxcToken is the xoxc-... token from the browser.
// dCookie is the value of the 'd' cookie from slack.com.
func NewClient(xoxcToken, dCookie string) *Client {
	env := slackhttp.NewEnvelope()
	httpClient := newCookieHTTPClient(dCookie, env)

	api := slack.New(
		xoxcToken,
		slack.OptionHTTPClient(httpClient),
	)

	return &Client{
		api:        api,
		token:      xoxcToken,
		cookie:     dCookie,
		apiBaseURL: defaultAPIBaseURL,
		wsBaseURL:  defaultWSBaseURL,
		httpClient: httpClient,
		envelope:   env,
	}
}

// newCookieJar creates a cookie jar with the Slack 'd' cookie set.
func newCookieJar(dCookie string) http.CookieJar {
	jar, _ := cookiejar.New(nil)

	slackURL, _ := url.Parse("https://slack.com")
	jar.SetCookies(slackURL, []*http.Cookie{
		{
			Name:   "d",
			Value:  dCookie,
			Domain: ".slack.com",
			Path:   "/",
			Secure: true,
		},
	})

	return jar
}

// newCookieHTTPClient creates an http.Client with the Slack 'd' cookie set
// and a BrowserTransport that injects Chrome-like headers on every request
// to *.slack.com hosts. This keeps Enterprise Grid anomaly detectors from
// flagging slk's traffic as non-browser. See internal/slackhttp.
//
// env supplies the telemetry envelope (_x_id, _x_csid, slack_route, ...)
// added to workspace API calls. Pass nil for clients that fetch pages or
// assets rather than calling /api/ — BrowserTransport scopes the envelope
// to /api/ paths anyway, but nil states the intent.
//
// slackhttp.NewBrowserHTTPClient is deliberately not used here: it builds
// a BrowserTransport with no Env, which is right for asset clients (see
// internal/image) and wrong for the API client.
func newCookieHTTPClient(dCookie string, env *slackhttp.Envelope) *http.Client {
	return &http.Client{
		Transport: &slackhttp.BrowserTransport{
			Inner: http.DefaultTransport,
			Env:   env,
			// This client carries the bulk of slk's API traffic, so
			// without this the per-boot tally Phase 2b's success
			// criteria are stated in would miss almost everything.
			// NewBrowserHTTPClient attaches the same counter to the
			// clients it builds; this literal has to opt in by hand.
			Counter: slackhttp.DefaultCounter,
		},
		Jar: newCookieJar(dCookie),
	}
}

// apiHTTPClient returns the HTTP client every outbound request from
// this Client must go through.
//
// GetUnreadCounts, callChannelSectionsList and GetStarredConversations used
// to call newCookieHTTPClient directly instead. That was invisible in
// two ways. It made a dropped envelope argument undetectable — a
// mutation replacing their env argument with nil survived the whole
// suite — because no test could observe those three requests:
// pointClientAtTestServer redirects c.httpClient's transport, and a
// method that builds its own client ignores it and dials slack.com for
// real. It also built a fresh cookie jar per call.
//
// The nil branch exists only for Clients constructed directly in tests
// (&Client{api: mock}); NewClient always sets httpClient. It is pinned
// by TestAPIHTTPClient_FallbackCarriesEnvelope so it cannot lose the
// envelope either.
func (c *Client) apiHTTPClient() *http.Client {
	if c.httpClient != nil {
		return c.httpClient
	}
	return newCookieHTTPClient(c.cookie, c.envelope)
}

// HTTPClient returns the HTTP client this Client sends every request
// through — the same one apiHTTPClient hands the internal call sites.
//
// It exists for one caller: edge.New, which takes an *http.Client and
// documents that it must be one built with slackhttp.BrowserTransport.
// Handing it a plain &http.Client{} instead compiles, runs, and sends
// every edgeapi request with Go's default User-Agent, none of Chrome's
// header set and no _x_app_name/fp envelope — the exact divergence this
// phase exists to remove, visible nowhere in slk's own output. Routing
// through apiHTTPClient rather than returning c.httpClient directly
// also means a Client built as a literal in a test still gets an
// envelope-carrying client rather than nil.
//
// A second, wanted consequence: this client's transport holds
// slackhttp.DefaultCounter, so edgeapi calls appear in the shutdown
// request tally alongside the workspace API's.
func (c *Client) HTTPClient() *http.Client {
	return c.apiHTTPClient()
}

// PostForm is postForm, exported, for a caller that wants the raw answer.
func (c *Client) PostForm(ctx context.Context, method string, form url.Values) ([]byte, error) {
	return c.postForm(ctx, method, form)
}

// Envelope returns the client's Slack telemetry envelope, or nil for a
// Client constructed directly (tests). Callers use it to read or update
// session-scoped values such as the build timestamp; the same pointer is
// held by the HTTP transport, so updates take effect on the next request.
func (c *Client) Envelope() *slackhttp.Envelope {
	return c.envelope
}

// TeamID returns the authenticated workspace's team ID.
// Empty before Connect is called.
func (c *Client) TeamID() string {
	return c.teamID
}

// TeamName returns the authenticated workspace's display name.
// Empty before Connect is called.
func (c *Client) TeamName() string {
	return c.teamName
}

// UserID returns the authenticated user's ID.
// Empty before Connect is called.
func (c *Client) UserID() string {
	return c.userID
}

// UserName returns the authenticated user's handle (the Slack `name`
// field, without an @). Empty before Connect is called.
func (c *Client) UserName() string {
	return c.userName
}

// WsDone returns a channel closed after the WebSocket event owner exits,
// including the reader stopping and the last event being handled.
func (c *Client) WsDone() <-chan struct{} {
	return c.wsDone
}

// Connect authenticates with Slack, populates the team/user IDs, and
// discovers the workspace-specific API base URL from auth.test's response.
//
// On enterprise grid workspaces, every API request must hit the
// grid-prefixed host (e.g. "https://hackclub.enterprise.slack.com/api/...")
// rather than the canonical "https://slack.com/api/..." — otherwise the
// requests are routed to a different team or fail outright. The official
// browser client learns the right host the same way: the URL field on
// auth.test's response carries it.
//
// If we own the inner slack-go client (NewClient set httpClient), rebuild
// it with the discovered API URL via slack.OptionAPIURL so subsequent
// slack-go calls also target the workspace host. If a test injected a
// mock api directly, leave it alone.
func (c *Client) Connect(ctx context.Context) error {
	resp, err := c.api.AuthTest()
	if err != nil {
		return fmt.Errorf("auth test failed: %w", err)
	}
	c.teamID = resp.TeamID
	c.enterpriseID = resp.EnterpriseID
	// Moves the envelope into its post-boot phase: from here on every
	// request carries _x_csid and slack_route, as the official client's
	// do once it knows the workspace. Nil for Clients built directly in
	// tests, which have no transport to decorate either.
	if c.envelope != nil {
		c.envelope.SetTeamID(c.teamID)
	}
	c.userID = resp.UserID
	c.userName = resp.User
	c.apiBaseURL = deriveAPIBaseURL(resp.URL)
	c.teamURL = resp.URL
	c.teamName = resp.Team

	if c.httpClient != nil {
		c.api = slack.New(
			c.token,
			slack.OptionHTTPClient(c.httpClient),
			slack.OptionAPIURL(c.apiBaseURL),
		)
	}

	return nil
}

// deriveAPIBaseURL turns the team URL returned by auth.test (e.g.
// "https://hackclub.enterprise.slack.com/") into the API base URL slk
// should use for subsequent requests ("https://hackclub.enterprise.slack.com/api/").
//
// We only trust hosts under .slack.com — anything else (empty input, garbage,
// a non-Slack host) falls back to the canonical defaultAPIBaseURL. This
// keeps a malformed auth.test response from accidentally routing tokens to
// an unintended host.
func deriveAPIBaseURL(authTestURL string) string {
	if authTestURL == "" {
		return defaultAPIBaseURL
	}
	u, err := url.Parse(authTestURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return defaultAPIBaseURL
	}
	host := u.Host
	if host != "slack.com" && !strings.HasSuffix(host, ".slack.com") {
		return defaultAPIBaseURL
	}
	return "https://" + host + "/api/"
}

// TeamSubdomain returns the workspace's subdomain under .slack.com
// (e.g. "truelist-workspace" for truelist-workspace.slack.com), or ""
// before Connect or when the auth.test URL was not a *.slack.com host.
func (c *Client) TeamSubdomain() string {
	return subdomainFromTeamURL(c.teamURL)
}

// subdomainFromTeamURL extracts the subdomain from a workspace URL.
// Only hosts strictly under .slack.com produce a non-empty result.
func subdomainFromTeamURL(teamURL string) string {
	if teamURL == "" {
		return ""
	}
	u, err := url.Parse(teamURL)
	if err != nil || u.Host == "" {
		return ""
	}
	if !strings.HasSuffix(u.Host, ".slack.com") {
		return ""
	}
	return strings.TrimSuffix(u.Host, ".slack.com")
}

// wsUpgradeHeaders returns the HTTP headers slk attaches to the WebSocket
// upgrade request.
//
// This is NOT the same set BrowserTransport adds to ordinary HTTP
// requests. Chrome sends a smaller set on a WS handshake: no Accept, no
// Sec-Fetch-*, no sec-ch-ua* client hints, no Priority. An earlier
// version of this function set Sec-Fetch-Dest: websocket on the belief
// that browsers send it; the 2026-07-30 captures show they send no
// Sec-Fetch-* header at all on an upgrade.
//
// gorilla/websocket's Dialer.Dial accepts arbitrary headers (except the
// protocol-managed Sec-WebSocket-* set, which it owns), so this is the
// right injection point. We can't reuse BrowserTransport here because
// the dialer doesn't go through http.RoundTripper.
func wsUpgradeHeaders() http.Header {
	return slackhttp.WebSocketHeaders()
}

// StartWebSocket connects to Slack's internal WebSocket using the xoxc token
// and d cookie, matching the protocol used by the browser client.
// Events are dispatched to the provided handler in a goroutine.
// Call this after Connect.
func (c *Client) StartWebSocket(handler EventHandler) error {
	// start_args matches the official client's, key for key, from the
	// 2026-08-02 coldboot capture. slk used to send only
	// agent/connect_only/ms_latest, and at some point user_typing
	// frames stopped arriving — typing indicators silently disappeared
	// while everything else on the socket kept working. Which key
	// gates typing delivery is undocumented; the capture is the
	// contract, so all of them go out. agent_version is the same
	// version_ts the envelope carries (_x_version_ts); without an
	// envelope it is simply empty, matching the no-envelope clients
	// the envelope doc describes.
	agentVersion := ""
	if c.envelope != nil {
		agentVersion = c.envelope.VersionTS()
	}
	startArgs := fmt.Sprintf(
		"?agent=client&org_wide_aware=true&agent_version=%s&eac_cache_ts=true&cache_ts=0&name_tagging=true&only_self_subteams=true&connect_only=true&ms_latest=true",
		agentVersion,
	)
	wsURL := fmt.Sprintf(
		"%s/?token=%s&sync_desync=1&slack_client=desktop&start_args=%s&no_query_on_subscribe=1&flannel=3&lazy_channels=1&gateway_server=%s-1&batch_presence_aware=1",
		c.wsBaseURL,
		url.QueryEscape(c.token),
		url.QueryEscape(startArgs),
		c.teamID,
	)

	jar := newCookieJar(c.cookie)
	dialer := &websocket.Dialer{Jar: jar}

	conn, _, err := dialer.Dial(wsURL, wsUpgradeHeaders())
	if err != nil {
		return fmt.Errorf("websocket connect failed: %w", err)
	}
	c.wsConn = conn
	c.wsDone = make(chan struct{})
	trace := newWSTrace()
	c.wsTrace = trace

	// Detect dead connections: set a read deadline that resets on every
	// incoming message, ping or pong. Without this, ReadMessage blocks
	// forever on a silently-dropped TCP connection (e.g., wifi disconnect).
	// Slack does not ping, and sends nothing at all while the workspace is
	// quiet, so the pinger below asks for a pong well within the deadline.
	wsTimeout, pingInterval := wsReadTimeout, wsPingInterval
	conn.SetReadDeadline(time.Now().Add(wsTimeout))
	conn.SetPongHandler(func(string) error {
		trace.frame()
		conn.SetReadDeadline(time.Now().Add(wsTimeout))
		return nil
	})
	conn.SetPingHandler(func(msg string) error {
		trace.frame()
		conn.SetReadDeadline(time.Now().Add(wsTimeout))
		c.wsMu.Lock()
		defer c.wsMu.Unlock()
		return conn.WriteControl(websocket.PongMessage, []byte(msg), time.Now().Add(10*time.Second))
	})

	// Reading and dispatching are separate; the unbuffered channel keeps
	// frame delivery bounded, and only the dispatch goroutine calls the
	// handler.
	messages := make(chan []byte)
	readerDone := make(chan struct{})
	// The pinger writes to this conn, never c.wsConn, so it cannot reach a
	// later socket. A failed write is final for the conn; it just stops,
	// and the reader reports why the socket ended.
	ping := func() {
		tick := time.NewTicker(pingInterval)
		defer tick.Stop()
		for {
			select {
			case <-readerDone:
				return
			case <-tick.C:
			}
			c.wsMu.Lock()
			err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(10*time.Second))
			c.wsMu.Unlock()
			if err != nil {
				return
			}
		}
	}
	go func() {
		defer close(messages)
		defer close(readerDone)
		pinging := false
		for {
			_, message, err := conn.ReadMessage()
			if err != nil {
				trace.end(err)
				if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
					return
				}
				// Read error (timeout, connection closed, etc.) — exit loop
				return
			}
			trace.frame()
			// Reset deadline on every successful read
			conn.SetReadDeadline(time.Now().Add(wsTimeout))
			// Ping only once Slack has sent its first message, normally
			// hello: pongs from the start would keep up a socket that
			// never gets that far, which should time out and be redialled.
			if !pinging {
				pinging = true
				go ping()
			}
			messages <- message
		}
	}()
	c.wsLive.Store(true)
	go func() {
		defer close(c.wsDone)
		// Deferred last so it runs first: before wsDone closes, after which
		// the caller may reconnect, so it cannot clear the next socket's flag.
		defer c.wsLive.Store(false)
		for message := range messages {
			// unfurl_preview_updated answers a send that is waiting for
			// its link chip, and is nobody else's business.
			if c.unfurls.deliver(message) {
				continue
			}
			dispatchWebSocketEvent(message, handler)
		}
	}()

	return nil
}

// StopWebSocket disconnects the WebSocket connection.
func (c *Client) StopWebSocket() error {
	if c.wsConn != nil {
		return c.wsConn.Close()
	}
	return nil
}

// GetChannels retrieves conversations the user is a member of (channels, DMs,
// group DMs), paginating automatically. Uses users.conversations which returns
// only joined channels — much faster than conversations.list for large workspaces.
func (c *Client) GetChannels(ctx context.Context) ([]slack.Channel, error) {
	var allChannels []slack.Channel
	cursor := ""

	for {
		params := &slack.GetConversationsForUserParameters{
			Types:           []string{"public_channel", "private_channel", "mpim", "im"},
			Limit:           200,
			Cursor:          cursor,
			ExcludeArchived: true,
		}

		channels, nextCursor, err := c.api.GetConversationsForUser(params)
		if err != nil {
			// Handle rate limits gracefully
			if rlErr, ok := err.(*slack.RateLimitedError); ok {
				wait := rlErr.RetryAfter
				if wait == 0 {
					wait = 30 * time.Second
				}
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(wait):
				}
				continue // retry same page
			}
			return nil, fmt.Errorf("getting user conversations: %w", err)
		}

		allChannels = append(allChannels, channels...)

		if nextCursor == "" {
			break
		}
		cursor = nextCursor
	}

	return allChannels, nil
}

// GetConversationInfo fetches one conversation (conversations.info).
func (c *Client) GetConversationInfo(ctx context.Context, channelID string) (*slack.Channel, error) {
	return c.getConversationInfo(ctx, channelID, false)
}

func (c *Client) getConversationInfo(ctx context.Context, channelID string, members bool) (*slack.Channel, error) {
	ch, err := c.api.GetConversationInfoContext(ctx, &slack.GetConversationInfoInput{ChannelID: channelID, IncludeNumMembers: members})
	if err != nil {
		return nil, fmt.Errorf("getting conversation %s: %w", channelID, err)
	}
	return ch, nil
}

// UserProfile is a users.info result: slack-go's User with the huddle
// fields Slack sends in the profile that slack-go's UserProfile struct
// does not model (v0.23.0 stops at huddle_state and
// huddle_state_expiration_ts). Embedding keeps every field access on
// the embedded User unchanged.
type UserProfile struct {
	*slack.User
	// HuddleStateChannelID is profile.huddle_state_channel_id, the
	// conversation the user's huddle is in. Empty when they are not in
	// a huddle — the key is absent from profiles with
	// huddle_state "default_unset" — or when Slack did not send it,
	// which is why empty means "no huddle link to build" and never
	// "the user left their huddle": huddle_state itself is that signal.
	// A capture with an active huddle should pin this field the way
	// HuddleState was pinned (see the edge users/info fixture).
	HuddleStateChannelID string
}

// APIError is Slack answering a hand-rolled call with
// {"ok":false,"error":code}. Code is Slack's lower_snake_case string.
// Callers that retry can tell a definitive answer from a transport
// failure with errors.As.
type APIError struct {
	Method string
	Code   string
}

func (e *APIError) Error() string { return e.Method + ": " + e.Code }

// decodeUserProfile parses a users.info response body. The user record
// is decoded twice on purpose: once wholesale into slack-go's User, and
// once into the small huddle struct that picks the profile field
// slack-go's struct does not hold. Both reads see the same bytes, so
// they cannot disagree.
func decodeUserProfile(raw []byte) (*UserProfile, error) {
	var resp struct {
		Ok    bool        `json:"ok"`
		Error string      `json:"error"`
		User  *slack.User `json:"user"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decoding users.info response: %w", err)
	}
	if !resp.Ok {
		code := resp.Error
		if code == "" {
			code = "unknown_error"
		}
		return nil, &APIError{Method: "users.info", Code: code}
	}
	if resp.User == nil {
		return nil, fmt.Errorf("users.info: response carried no user")
	}
	var huddle struct {
		User struct {
			Profile huddleProfileFields `json:"profile"`
		} `json:"user"`
	}
	// Absent or malformed huddle fields are not an error: the caller
	// renders the profile without a huddle link.
	if err := json.Unmarshal(raw, &huddle); err != nil {
		return &UserProfile{User: resp.User}, nil
	}
	return &UserProfile{
		User:                 resp.User,
		HuddleStateChannelID: huddle.User.Profile.HuddleStateChannelID,
	}, nil
}

// huddleProfileFields is the slice of a users.info profile that
// slack-go's UserProfile struct does not model.
type huddleProfileFields struct {
	HuddleStateChannelID string `json:"huddle_state_channel_id"`
}

// SendMessage posts a new message to the specified channel. Returns
// the timestamp and the converted mrkdwn text actually sent (callers
// use this for optimistic display so it matches what other Slack
// clients will render). Links an app publishes a Work Object for go out
// as chips; see link_chips.go.
func (c *Client) SendMessage(ctx context.Context, channelID, text string) (string, string, error) {
	ts, mr, err := c.postMessage(ctx, channelID, "", text, false, nil)
	if err != nil {
		return "", "", fmt.Errorf("sending message: %w", err)
	}
	return ts, mr, nil
}

// postMessage is SendMessage, SendReply and SendDraft: chat.postMessage
// with the text converted to mrkdwn and a rich_text block, chips first.
// ref, when not nil, names the draft the message is sent from; slack-go
// has no option for the draft fields, so a draft's post skips slack-go
// and goes out as the hand-rolled form the chips path already sends.
func (c *Client) postMessage(ctx context.Context, channelID, threadTS, text string, broadcast bool, ref *DraftRef) (string, string, error) {
	block := mrkdwn.Convert(text)
	if block == nil {
		return "", "", fmt.Errorf("could not convert mrkdwn to block")
	}
	mr := blockkit.RichTextToMrkdwn(blockkit.RichTextBlock{Elements: block.Elements})
	extra := ref.fields()
	if ts, sentMr, sent, err := c.sendWithChips(ctx, channelID, threadTS, text, broadcast, block, extra); sent {
		return ts, sentMr, err
	}
	if ref != nil {
		form, err := plainPostForm(channelID, threadTS, broadcast, mr, block, newClientMsgID())
		if err != nil {
			return "", "", err
		}
		for k, v := range extra {
			form[k] = v
		}
		ts, err := c.postChips(ctx, form)
		return ts, mr, err
	}
	opts := []slack.MsgOption{slack.MsgOptionText(mr, false)}
	if threadTS != "" {
		opts = append(opts, slack.MsgOptionTS(threadTS))
	}
	opts = append(opts, slack.MsgOptionBlocks(block))
	if broadcast {
		opts = append(opts, slack.MsgOptionBroadcast())
	}
	_, ts, err := c.api.PostMessage(channelID, opts...)
	if err != nil {
		return "", "", err
	}
	return ts, mr, nil
}

// UploadFile uploads one file and shares it as a Slack message. It is
// the single-file case of UploadFiles: one files.completeUploadExternal
// carrying that file's ID, the channel, threadTS when this is a reply,
// and caption as initial_comment.
//
// size is int64 (matching os.FileInfo.Size()) and is narrowed to int
// for slack-go. Callers must enforce a reasonable upper bound; this
// wrapper does not.
func (c *Client) UploadFile(
	ctx context.Context,
	channelID, threadTS, filename string,
	r io.Reader,
	size int64,
	caption string,
) (*slack.FileSummary, error) {
	files, err := c.shareFiles(ctx, channelID, threadTS, caption, []FileUpload{{
		Filename: filename,
		Reader:   r,
		Size:     size,
	}}, nil)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return &slack.FileSummary{}, nil
	}
	out := files[0]
	return &out, nil
}

// SendReply posts a threaded reply to the specified message. When
// broadcast is true, the reply is also posted to the parent channel
// feed (chat.postMessage reply_broadcast=true, Slack's "Also send to
// #channel" checkbox); Slack surfaces such replies with the
// thread_broadcast subtype. Returns the timestamp and the converted
// mrkdwn text actually sent.
func (c *Client) SendReply(ctx context.Context, channelID, threadTS, text string, broadcast bool) (string, string, error) {
	ts, mr, err := c.postMessage(ctx, channelID, threadTS, text, broadcast, nil)
	if err != nil {
		return "", "", fmt.Errorf("sending reply: %w", err)
	}
	return ts, mr, nil
}

// EditMessage updates an existing message's text. Returns the
// converted mrkdwn text that was sent (callers may use it for
// optimistic display, but the message-changed WS echo is the
// authoritative source of truth for the displayed body).
func (c *Client) EditMessage(ctx context.Context, channelID, ts, text string) (string, error) {
	block := mrkdwn.Convert(text)
	if block == nil {
		return "", fmt.Errorf("could not convert mrkdwn to block")
	}
	mr := blockkit.RichTextToMrkdwn(blockkit.RichTextBlock{Elements: block.Elements})
	opts := []slack.MsgOption{slack.MsgOptionText(mr, false)}
	opts = append(opts, slack.MsgOptionBlocks(block))
	_, _, _, err := c.api.UpdateMessage(channelID, ts, opts...)
	if err != nil {
		return "", fmt.Errorf("editing message: %w", err)
	}
	return mr, nil
}

// RemoveMessage deletes a message from the channel.
func (c *Client) RemoveMessage(ctx context.Context, channelID, ts string) error {
	_, _, err := c.api.DeleteMessage(channelID, ts)
	if err != nil {
		return fmt.Errorf("deleting message: %w", err)
	}
	return nil
}

// AddReaction adds an emoji reaction to a message.
func (c *Client) AddReaction(ctx context.Context, channelID, ts, emoji string) error {
	return c.api.AddReaction(emoji, slack.ItemRef{Channel: channelID, Timestamp: ts})
}

// RemoveReaction removes an emoji reaction from a message.
func (c *Client) RemoveReaction(ctx context.Context, channelID, ts, emoji string) error {
	return c.api.RemoveReaction(emoji, slack.ItemRef{Channel: channelID, Timestamp: ts})
}

// parseOKResponse checks a Slack Web API response envelope. Slack
// answers HTTP 200 even for failures, so the {"ok":false,"error":...}
// body is the only signal that a call was rejected.
func parseOKResponse(method string, raw []byte) error {
	var resp struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("parsing %s: %w (body=%s)", method, err, truncateForLog(raw))
	}
	if !resp.OK {
		return fmt.Errorf("%s: %s (body=%s)", method, resp.Error, truncateForLog(raw))
	}
	return nil
}

// markChannel posts to conversations.mark. Used by both MarkChannel
// (read up to ts) and MarkChannelUnread (roll the watermark backward to
// ts). Routed through postForm so HTTP status, 429, and the Slack
// {"ok":false} envelope are all surfaced as errors — read state must
// never be persisted locally for a mark Slack rejected.
func (c *Client) markChannel(ctx context.Context, channelID, ts string) error {
	raw, err := c.postForm(ctx, "conversations.mark", url.Values{
		"channel": {channelID},
		"ts":      {ts},
	})
	if err != nil {
		return err
	}
	return parseOKResponse("conversations.mark", raw)
}

// markThread posts to subscriptions.thread.mark. Used by both MarkThread
// (read=true => "1") and MarkThreadUnread (read=false => "0").
// channelID/threadTS empty is a no-op. ts defaults to threadTS when empty
// (parent has no replies yet). Error handling mirrors markChannel.
func (c *Client) markThread(ctx context.Context, channelID, threadTS, ts string, read bool) error {
	if channelID == "" || threadTS == "" {
		return nil
	}
	if ts == "" {
		ts = threadTS
	}
	readVal := "0"
	if read {
		readVal = "1"
	}
	raw, err := c.postForm(ctx, "subscriptions.thread.mark", url.Values{
		"channel":   {channelID},
		"thread_ts": {threadTS},
		"ts":        {ts},
		"read":      {readVal},
	})
	if err != nil {
		return err
	}
	return parseOKResponse("subscriptions.thread.mark", raw)
}

// MarkChannel marks a channel as read up to the given timestamp.
func (c *Client) MarkChannel(ctx context.Context, channelID, ts string) error {
	return c.markChannel(ctx, channelID, ts)
}

// MarkThread marks a thread as read up to the given timestamp using Slack's
// undocumented subscriptions.thread.mark endpoint (the same call the official
// web client makes when you view a thread). channelID is the parent channel,
// threadTS is the parent message ts, and ts is the latest reply ts the user
// has now seen (use threadTS itself when there are no replies). Best-effort:
// the endpoint is undocumented and may break if Slack changes its API.
func (c *Client) MarkThread(ctx context.Context, channelID, threadTS, ts string) error {
	return c.markThread(ctx, channelID, threadTS, ts, true)
}

// rateLimitError is what postForm returns on HTTP 429, carrying the
// server-advised Retry-After so callers can sleep and retry the same
// page instead of failing the whole sweep. Slack's internal endpoints
// answer 429 (not ok=false ratelimited) when a paginated loop outruns
// the limiter.
type rateLimitError struct {
	method     string
	retryAfter time.Duration
	// advised is Slack's own Retry-After, which retryAfter caps at 10s;
	// 0 when it gave none. The agent commands wait this long.
	advised time.Duration
}

func (e *rateLimitError) Error() string {
	return fmt.Sprintf("calling %s: rate limited (HTTP 429), retry after %s", e.method, e.retryAfter)
}

// postForm performs a cookie-aware POST to an endpoint under
// c.apiBaseURL with form values. The xoxc token is injected into the
// form body — the same convention slack-go and the official browser
// client use. Returns the raw response body. Shared by hand-rolled
// undocumented endpoints.
func (c *Client) postForm(ctx context.Context, method string, form url.Values) ([]byte, error) {
	// Inject the xoxc token into the form body — the same convention
	// slack-go and the official browser client use. Using
	// Authorization: Bearer here is an OAuth/server-side pattern that
	// browsers never send to app.slack.com; combined with our browser-
	// shaped headers it forms a contradictory signature that triggers
	// Enterprise Grid anomaly detection (issue #5).
	//
	// Copy the caller's map so we don't mutate it across retries or
	// concurrent calls.
	body := url.Values{"token": {c.token}}
	for k, vs := range form {
		body[k] = vs
	}

	req, err := http.NewRequestWithContext(ctx, "POST", c.apiBaseURL+method, strings.NewReader(body.Encode()))
	if err != nil {
		return nil, fmt.Errorf("creating %s request: %w", method, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.apiHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("calling %s: %w", method, err)
	}
	defer resp.Body.Close()

	raw, readErr := io.ReadAll(resp.Body)
	// Status is checked before the read error so a truncated body on a
	// 500 reports the 500, which is the useful half of the diagnosis.
	// Slack's Web API answers 200 even for {"ok":false,...}, so any
	// non-2xx here is a transport/proxy/edge failure whose body is HTML
	// at best: reporting it as a JSON parse failure at the call site
	// (as this used to) hides what actually happened.
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &rateLimitError{
			method:     method,
			retryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), 5*time.Second),
			advised:    advisedRetryAfter(resp.Header.Get("Retry-After")),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("calling %s: HTTP %s: %s", method, resp.Status, truncateForLog(raw))
	}
	if readErr != nil {
		return nil, fmt.Errorf("reading %s response: %w", method, readErr)
	}
	return raw, nil
}

// truncateForLog clips a response body to a length safe to splat into
// an error message or log line. Hand-rolled endpoints occasionally
// return multi-KB HTML error pages; without truncation those would
// blow out a single log line.
func truncateForLog(b []byte) string {
	const max = 512
	if len(b) <= max {
		return string(b)
	}
	return string(b[:max]) + "...(truncated)"
}

// ThreadSubscription is the slk-side projection of one subscribed
// thread returned by subscriptions.thread.getView. The five fields
// here are what `slk thread list` needs.
type ThreadSubscription struct {
	ChannelID string
	ThreadTS  string
	LastRead  string
	Active    bool
}

// ThreadSubscriptionView is one item from subscriptions.thread.getView.
// It carries both the subscription-state projection (Subscription) and
// the full parent message Slack ships inside root_msg
// (RootMessage). The subscription-phase backfiller uses Subscription
// to upsert the thread_subscriptions row and RootMessage to upsert
// the parent into the messages cache, eliminating the need for a
// follow-up conversations.replies fetch when the parent isn't
// already cached.
type ThreadSubscriptionView struct {
	Subscription ThreadSubscription
	RootMessage  slack.Message
	// LatestReply is root_msg.latest_reply, the Threads view's sort
	// key; "" when the thread has no replies.
	LatestReply string
	// ReplyCount is root_msg.reply_count, there even when RootMessage
	// could not be decoded.
	ReplyCount int
}

// listThreadSubscriptionsResponse decodes one page of
// subscriptions.thread.getView.
type listThreadSubscriptionsResponse struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error"`
	Threads []struct {
		// RootMsg is decoded twice: once into the typed
		// slackThreadRootMsg shape for the channel/last_read/subscribed
		// fields we need, and once into a slack.Message via json.RawMessage
		// so the caller gets the whole message.
		RootMsg json.RawMessage `json:"root_msg"`
	} `json:"threads"`
	HasMore bool   `json:"has_more"`
	MaxTS   string `json:"max_ts"`
}

// slackThreadRootMsg is the subset of root_msg fields the
// subscription-phase reconcile needs. The rest of root_msg flows
// through as slack.Message via the raw JSON re-parse.
type slackThreadRootMsg struct {
	Channel    string `json:"channel"`
	TS         string `json:"ts"`
	ThreadTS   string `json:"thread_ts"`
	LastRead   string `json:"last_read"`
	Subscribed bool   `json:"subscribed"`
	// LatestReply is the sort key of the Threads view and therefore
	// the pagination cursor; see ListThreadSubscriptions.
	LatestReply string  `json:"latest_reply"`
	ReplyCount  flexInt `json:"reply_count"`
}

// threadSubscriptionsPage is one page of subscriptions.thread.getView:
// every item in Slack's order, unsubscribed ones (Subscription.Active
// false) included. malformed is the first item left out because its
// root_msg could not be decoded, nil when none was.
type threadSubscriptionsPage struct {
	items     []ThreadSubscriptionView
	hasMore   bool
	malformed error
}

// readThreadSubscriptionsPage fetches and decodes one page, for
// ListThreadSubscriptions and ReadThreadSubscriptions (agentcmd_read.go).
// A 429 is a *rateLimitError.
func (c *Client) readThreadSubscriptionsPage(ctx context.Context, currentTS string) (threadSubscriptionsPage, error) {
	body, err := c.callListThreadSubscriptions(ctx, currentTS)
	if err != nil {
		return threadSubscriptionsPage{}, err
	}
	var resp listThreadSubscriptionsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return threadSubscriptionsPage{}, fmt.Errorf("parsing subscriptions.thread.getView: %w (body=%s)", err, truncateForLog(body))
	}
	if !resp.OK {
		return threadSubscriptionsPage{}, fmt.Errorf("subscriptions.thread.getView: %s (body=%s)", resp.Error, truncateForLog(body))
	}
	page := threadSubscriptionsPage{hasMore: resp.HasMore}
	for _, item := range resp.Threads {
		var sm slackThreadRootMsg
		if err := json.Unmarshal(item.RootMsg, &sm); err != nil {
			// Skip malformed items but keep paginating.
			debuglog.Backfill("ListThreadSubscriptions: skipping malformed root_msg: %v", err)
			if page.malformed == nil {
				page.malformed = err
			}
			continue
		}
		var raw slack.Message
		if err := json.Unmarshal(item.RootMsg, &raw); err != nil {
			// Couldn't decode the rich message; skip so we don't
			// corrupt the messages cache, but the subscription row
			// is still useful — fall back to a synthetic empty
			// slack.Message so the caller can still record the row.
			debuglog.Backfill("ListThreadSubscriptions: root_msg slack.Message decode err=%v; subscription kept without RootMessage", err)
			raw = slack.Message{}
		}
		page.items = append(page.items, ThreadSubscriptionView{
			Subscription: ThreadSubscription{
				ChannelID: sm.Channel,
				ThreadTS:  sm.ThreadTS,
				LastRead:  sm.LastRead,
				Active:    sm.Subscribed,
			},
			RootMessage: raw,
			LatestReply: sm.LatestReply,
			ReplyCount:  int(sm.ReplyCount),
		})
	}
	return page, nil
}

func (c *Client) callListThreadSubscriptions(ctx context.Context, currentTS string) ([]byte, error) {
	form := url.Values{}
	form.Set("limit", "100")
	form.Set("fetch_threads_state", "true")
	form.Set("priority_mode", "all")
	if currentTS != "" {
		form.Set("current_ts", currentTS)
	}
	return c.postForm(ctx, "subscriptions.thread.getView", form)
}
