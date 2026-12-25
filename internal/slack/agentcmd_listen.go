package slackclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"github.com/slack-go/slack"
)

// This file holds what `slk listen` (cmd/slk/agentcmd_listen.go) needs
// from the client beyond StartWebSocket, StopWebSocket and WsDone: an
// auth check it can bound and abandon, why a socket ended, and the two
// seams its tests use to reach the WebSocket path from outside this
// package.

// CheckAuth asks Slack whether the session still works: one auth.test.
// Slack's refusal comes back as slack.SlackErrorResponse with its code
// ("invalid_auth", "token_revoked", ...); a transport failure as the
// transport's error.
//
// It is not Connect: Connect ignores ctx (slack-go's AuthTest takes
// none) and rewrites the client's identity and API client, so a caller
// can neither cancel it nor walk away from it while the client is in
// use. listen runs this after a connection attempt that never reached
// Slack's hello, to tell a dead token from a network that is down.
func (c *Client) CheckAuth(ctx context.Context) error {
	raw, err := c.postForm(ctx, "auth.test", nil)
	if err != nil {
		return err
	}
	var resp struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("auth.test: decoding response: %w", err)
	}
	if !resp.OK {
		return slack.SlackErrorResponse{Err: resp.Error}
	}
	return nil
}

// wsTrace is one socket's record for WebSocketEndReason. Only the
// socket's reader goroutine writes it (gorilla/websocket runs the ping
// and pong handlers inside ReadMessage); others read it after WsDone.
type wsTrace struct {
	started, last, ended time.Time // last is zero until the first frame
	err                  error
}

func newWSTrace() *wsTrace { return &wsTrace{started: wsTraceNow()} }

func (t *wsTrace) frame()        { t.last = wsTraceNow() }
func (t *wsTrace) end(err error) { t.err, t.ended = err, wsTraceNow() }

// wsTraceNow is the wall clock alone: the monotonic clock stops while
// the machine sleeps, which would hide the very gap being reported.
func wsTraceNow() time.Time { return time.Now().Round(0) }

// WebSocketEndReason says why the last socket ended and how long before
// that its last frame (a ping or pong counts) arrived, such as "connection
// reset; last frame 12s ago". It holds no address, URL or token. Call it
// after WsDone has closed.
func (c *Client) WebSocketEndReason() string {
	t := c.wsTrace
	if t.last.IsZero() {
		return fmt.Sprintf("%s; no frame in %.0fs", wsEndCause(t.err), t.ended.Sub(t.started).Seconds())
	}
	return fmt.Sprintf("%s; last frame %.0fs ago", wsEndCause(t.err), t.ended.Sub(t.last).Seconds())
}

// wsEndCause names what ReadMessage's error means. The error's own text
// is not used for a network error: it spells out both IP addresses.
func wsEndCause(err error) string {
	var closed *websocket.CloseError
	var netErr net.Error
	var opErr *net.OpError
	switch {
	// 1006 never travels in a close frame; gorilla/websocket makes it up
	// for a stream that ended without one.
	case errors.As(err, &closed) && closed.Code != websocket.CloseAbnormalClosure:
		return fmt.Sprintf("closed by the server (close code %d)", closed.Code)
	case closed != nil, errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "EOF without a close frame"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	// gorilla/websocket flattens a timeout to its text, so the system's
	// own (sent data or keepalives nobody acknowledged) is told from the
	// read deadline by that.
	case errors.Is(err, syscall.ETIMEDOUT), strings.HasSuffix(err.Error(), syscall.ETIMEDOUT.Error()):
		return "connection timed out by the system (ETIMEDOUT)"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timed out waiting for a frame"
	case errors.As(err, &opErr):
		return "read error: " + opErr.Err.Error()
	}
	return fmt.Sprintf("read error: %v", err)
}

// DispatchWebSocketEventForTest routes one raw WebSocket frame to
// handler exactly as a live socket's event owner does
// (dispatchWebSocketEvent). For tests outside this package that feed
// captured frames to their own EventHandler; live frames only ever
// arrive through StartWebSocket.
func DispatchWebSocketEventForTest(frame []byte, handler EventHandler) {
	dispatchWebSocketEvent(frame, handler)
}

// SetWebSocketBaseURLForTest points StartWebSocket at base (scheme and
// host, e.g. "ws://127.0.0.1:4321") instead of Slack, so a test outside
// this package can run a real Client against a local WebSocket server,
// as tests inside it do by setting wsBaseURL. Call it before
// StartWebSocket.
func (c *Client) SetWebSocketBaseURLForTest(base string) {
	c.wsBaseURL = base
}
