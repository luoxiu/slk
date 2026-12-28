package main

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	slackclient "github.com/luoxiu/slk/internal/slack"
	"github.com/luoxiu/slk/internal/slackhttp"
)

// newTestClient returns a real *slackclient.Client whose every request
// lands on srv.
//
// srv must be a TLS server. The client's base URLs are https (the
// workspace API defaults to https://slack.com/api/, edge.Client is
// hardcoded to https://edgeapi.slack.com), and neither is settable from
// outside internal/slack — so the redirection happens at the transport,
// by replacing the BrowserTransport's Inner with one that dials srv
// whatever host it was asked for.
//
// Replacing Inner and not the whole Transport is the point: the
// BrowserTransport itself, with its Chrome header set and its telemetry
// envelope, is exactly what these tests are checking survives the
// wiring.
func newTestClient(t *testing.T, srv *httptest.Server) *slackclient.Client {
	t.Helper()
	c := slackclient.NewClient("xoxc-test", "d-cookie")
	bt, ok := c.HTTPClient().Transport.(*slackhttp.BrowserTransport)
	if !ok {
		t.Fatalf("client transport is %T; want *slackhttp.BrowserTransport", c.HTTPClient().Transport)
	}
	addr := srv.Listener.Addr().String()
	bt.Inner = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		//nolint:gosec // dialing a local httptest server with a self-signed cert
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	return c
}

// recordedRequest is one request the fake Slack captured.
type recordedRequest struct {
	path   string
	form   url.Values
	query  url.Values
	header http.Header
}

// fakeSlack is a TLS httptest server that answers a fixed body per path
// and records what it was asked.
type fakeSlack struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []recordedRequest
}

func newFakeSlack(t *testing.T, bodies map[string]string) *fakeSlack {
	t.Helper()
	f := &fakeSlack{}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		rec := recordedRequest{
			path:   r.URL.Path,
			form:   r.PostForm,
			query:  r.URL.Query(),
			header: r.Header.Clone(),
		}
		f.mu.Lock()
		f.reqs = append(f.reqs, rec)
		f.mu.Unlock()

		body, ok := bodies[r.URL.Path]
		if !ok {
			t.Errorf("fake Slack got an unexpected request to %s", r.URL.Path)
			http.Error(w, `{"ok":false,"error":"unexpected_path"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeSlack) requestTo(t *testing.T, path string) recordedRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.reqs {
		if r.path == path {
			return r
		}
	}
	var paths []string
	for _, r := range f.reqs {
		paths = append(paths, r.path)
	}
	t.Fatalf("no request to %s; got %v", path, paths)
	return recordedRequest{}
}
