package slackclient

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/slack-go/slack"
)

// TestCheckAuth: one auth.test with the session's token in the form;
// Slack's refusal comes back as its code, an HTTP failure as an error
// that is not one, and the client's identity is left alone.
func TestCheckAuth(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		wantCode string // "" for no SlackErrorResponse
		wantErr  bool
	}{
		{"ok", http.StatusOK, `{"ok":true,"url":"https://acme.slack.com/","team_id":"T9","user_id":"U9"}`, "", false},
		{"dead token", http.StatusOK, `{"ok":false,"error":"invalid_auth"}`, "invalid_auth", true},
		{"revoked", http.StatusOK, `{"ok":false,"error":"token_revoked"}`, "token_revoked", true},
		{"edge failure", http.StatusBadGateway, `<html>bad gateway</html>`, "", true},
		{"not JSON", http.StatusOK, `<html>captive portal</html>`, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath string
			var gotForm url.Values
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				body, _ := io.ReadAll(r.Body)
				gotForm, _ = url.ParseQuery(string(body))
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := newTestClient(srv)
			c.teamID, c.userID = "T1", "U1"

			err := c.CheckAuth(context.Background())
			if (err != nil) != tc.wantErr {
				t.Fatalf("CheckAuth: %v, want error %v", err, tc.wantErr)
			}
			var refused slack.SlackErrorResponse
			gotCode := ""
			if errors.As(err, &refused) {
				gotCode = refused.Err
			}
			if gotCode != tc.wantCode {
				t.Errorf("Slack code %q, want %q (err %v)", gotCode, tc.wantCode, err)
			}
			if gotPath != "/api/auth.test" || gotForm.Get("token") != "xoxc-test" {
				t.Errorf("request %s token=%q, want /api/auth.test with the session token", gotPath, gotForm.Get("token"))
			}
			if c.teamID != "T1" || c.userID != "U1" {
				t.Errorf("identity changed to %s/%s", c.teamID, c.userID)
			}
		})
	}
}

// TestCheckAuthHonoursContext: unlike Connect, a caller can give up on
// it.
func TestCheckAuthHonoursContext(t *testing.T) {
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-hold
	}))
	defer srv.Close()
	defer close(hold)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := newTestClient(srv).CheckAuth(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("CheckAuth on a cancelled context: %v, want context.Canceled", err)
	}
}

// startQuietSocket starts a client against a server that sends first
// (nothing if empty), then no other data frame, and hands every ping it
// reads to onPing. The read timeout and ping interval are shortened for
// the test.
func startQuietSocket(t *testing.T, first string, timeout, interval time.Duration, onPing func(server *websocket.Conn, data string) error) *Client {
	t.Helper()
	oldTimeout, oldInterval := wsReadTimeout, wsPingInterval
	wsReadTimeout, wsPingInterval = timeout, interval
	t.Cleanup(func() { wsReadTimeout, wsPingInterval = oldTimeout, oldInterval })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		conn.SetPingHandler(func(data string) error { return onPing(conn, data) })
		if first != "" {
			if err := conn.WriteMessage(websocket.TextMessage, []byte(first)); err != nil {
				t.Errorf("first frame: %v", err)
			}
		}
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	c := newTestClient(srv)
	c.wsBaseURL = "ws" + strings.TrimPrefix(srv.URL, "http")
	if err := c.StartWebSocket(&mockEventHandler{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.StopWebSocket() })
	return c
}

func answerPing(server *websocket.Conn, data string) error {
	return server.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(time.Second))
}

// TestWebSocketQuietServerStaysUp: after hello Slack sends nothing on a
// quiet socket, pings included, so the client's own pings must keep it up.
func TestWebSocketQuietServerStaysUp(t *testing.T) {
	const timeout = 500 * time.Millisecond
	c := startQuietSocket(t, `{"type":"hello"}`, timeout, timeout/5, answerPing)
	select {
	case <-c.WsDone():
		t.Fatalf("a quiet socket whose server answers pings ended: %s", c.WebSocketEndReason())
	case <-time.After(3 * timeout):
	}
}

// TestWebSocketNoDataTimesOut: a socket that never delivers a first
// message is not kept up by pongs, so its owner can dial again.
func TestWebSocketNoDataTimesOut(t *testing.T) {
	const timeout = 500 * time.Millisecond
	c := startQuietSocket(t, "", timeout, timeout/5, answerPing)
	select {
	case <-c.WsDone():
	case <-time.After(10 * timeout):
		t.Fatal("a socket without a first message did not time out")
	}
	if reason := c.WebSocketEndReason(); !strings.HasPrefix(reason, "timed out waiting for a frame; no frame in ") {
		t.Errorf("reason %q, want the read timeout", reason)
	}
}

// TestWebSocketUnansweredPingsTimeOut: pings nobody answers do not keep
// a dead socket up, and they stop once it has ended. The connection
// itself is still open then, so a leaked pinger would reach the server.
func TestWebSocketUnansweredPingsTimeOut(t *testing.T) {
	const timeout = 500 * time.Millisecond
	const interval = timeout / 5
	var pings atomic.Int32
	c := startQuietSocket(t, `{"type":"hello"}`, timeout, interval, func(*websocket.Conn, string) error {
		pings.Add(1)
		return nil
	})
	select {
	case <-c.WsDone():
	case <-time.After(10 * timeout):
		t.Fatal("a socket whose server answers nothing did not time out")
	}
	if reason := c.WebSocketEndReason(); !strings.HasPrefix(reason, "timed out waiting for a frame; last frame ") {
		t.Errorf("reason %q, want the read timeout", reason)
	}
	time.Sleep(interval) // a ping already on its way
	sent := pings.Load()
	if sent == 0 {
		t.Error("the client sent no ping")
	}
	time.Sleep(4 * interval)
	if now := pings.Load(); now != sent {
		t.Errorf("%d more pings after the socket ended", now-sent)
	}
}

// etimedoutConn fails every read, once fail is closed, as a socket whose
// system gave up on it.
type etimedoutConn struct {
	net.Conn
	fail chan struct{}
}

func (c etimedoutConn) Read(b []byte) (int, error) {
	select {
	case <-c.fail:
		return 0, &net.OpError{Op: "read", Net: "tcp", Source: c.LocalAddr(), Addr: c.RemoteAddr(), Err: os.NewSyscallError("read", syscall.ETIMEDOUT)}
	default:
		return c.Conn.Read(b)
	}
}

// TestWebSocketEndReasonSystemTimeout: the system's ETIMEDOUT is not the
// read deadline, though both are timeouts to gorilla/websocket.
func TestWebSocketEndReasonSystemTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil); err == nil {
			defer conn.Close()
			_, _, _ = conn.ReadMessage()
		}
	}))
	defer srv.Close()
	fail := make(chan struct{})
	dialer := websocket.Dialer{NetDial: func(network, addr string) (net.Conn, error) {
		conn, err := net.Dial(network, addr)
		return etimedoutConn{conn, fail}, err
	}}
	conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	close(fail)
	_, _, err = conn.ReadMessage()
	if got, want := wsEndCause(err), "connection timed out by the system (ETIMEDOUT)"; got != want {
		t.Errorf("wsEndCause(%v) = %q, want %q", err, got, want)
	}
}

// helloHandler says when the socket's hello has been read.
type helloHandler struct {
	mockEventHandler
	got chan struct{}
}

func (h *helloHandler) OnConnect() { h.got <- struct{}{} }

// TestWebSocketEndReason ends a live socket in each way listen tells
// apart; none of the reasons may name an address.
func TestWebSocketEndReason(t *testing.T) {
	cases := []struct {
		name string
		end  func(server *websocket.Conn, c *Client)
		want string
	}{
		{"close frame", func(s *websocket.Conn, _ *Client) {
			_ = s.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "secret"), time.Now().Add(time.Second))
		}, "closed by the server (close code 1001); last frame 0s ago"},
		{"reset", func(s *websocket.Conn, _ *Client) {
			_ = s.NetConn().(*net.TCPConn).SetLinger(0)
			_ = s.Close()
		}, "connection reset; last frame 0s ago"},
		{"EOF", func(s *websocket.Conn, _ *Client) { _ = s.Close() }, "EOF without a close frame; last frame 0s ago"},
		{"silence", func(_ *websocket.Conn, c *Client) {
			// What the 60s deadline does, without the 60s.
			_ = c.wsConn.SetReadDeadline(time.Now())
		}, "timed out waiting for a frame; last frame 0s ago"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conns := make(chan *websocket.Conn, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
				if err != nil {
					t.Errorf("upgrade: %v", err)
					return
				}
				conns <- conn
			}))
			defer srv.Close()
			c := newTestClient(srv)
			c.wsBaseURL = "ws" + strings.TrimPrefix(srv.URL, "http")
			got := make(chan struct{}, 1)
			if err := c.StartWebSocket(&helloHandler{got: got}); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.StopWebSocket() }()
			server := <-conns
			defer server.Close()
			if err := server.WriteMessage(websocket.TextMessage, []byte(`{"type":"hello"}`)); err != nil {
				t.Fatal(err)
			}
			<-got

			tc.end(server, c)
			select {
			case <-c.WsDone():
			case <-time.After(5 * time.Second):
				t.Fatal("the socket did not end")
			}
			if reason := c.WebSocketEndReason(); reason != tc.want {
				t.Errorf("reason %q, want %q", reason, tc.want)
			}
		})
	}
}
