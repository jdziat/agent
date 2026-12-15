package receiver

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/grafana/agent/internal/component/common/loki"
	"github.com/grafana/agent/internal/component/otelcol"
	"github.com/grafana/agent/internal/flow/componenttest"
	"github.com/grafana/agent/internal/util"
	"github.com/phayes/freeport"
	"github.com/stretchr/testify/require"
)

// logSink collects every log line the component emits.
type logSink struct {
	ch    chan loki.Entry
	mu    sync.Mutex
	lines []string
}

func newLogSink(ctx context.Context) *logSink {
	s := &logSink{ch: make(chan loki.Entry, 16)}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-s.ch:
				s.mu.Lock()
				s.lines = append(s.lines, e.Line)
				s.mu.Unlock()
			}
		}
	}()
	return s
}

func (s *logSink) Chan() chan loki.Entry { return s.ch }

// lineFor returns the log line that mentions marker, if one has arrived.
func (s *logSink) lineFor(marker string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.lines {
		if strings.Contains(l, marker) {
			return l, true
		}
	}
	return "", false
}

// countingServer serves the sourcemap fixtures and counts requests.
type countingServer struct {
	*httptest.Server
	hits atomic.Int64
	// jsOverride maps a path to a script body, for cases that need their own.
	jsOverride map[string]string
	// redirects maps a path to the address it redirects to.
	redirects map[string]string
}

func newCountingServer(t *testing.T) *countingServer {
	t.Helper()
	cs := &countingServer{jsOverride: map[string]string{}, redirects: map[string]string{}}
	js, jsMap := string(loadTestData(t, "foo.js")), loadTestData(t, "foo.js.map")
	cs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cs.hits.Add(1)
		if to, ok := cs.redirects[r.URL.Path]; ok {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		if body, ok := cs.jsOverride[r.URL.Path]; ok {
			_, _ = w.Write([]byte(body))
			return
		}
		switch r.URL.Path {
		case "/foo.js":
			_, _ = w.Write([]byte(js))
		case "/foo.js.map":
			_, _ = w.Write(jsMap)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(cs.Close)
	return cs
}

// asHost returns the server's address with host in place of 127.0.0.1. The
// server listens on loopback, which "localhost" also reaches, so one machine
// can stand in for two hostnames.
func (cs *countingServer) asHost(t *testing.T, host string) string {
	t.Helper()
	u, err := url.Parse(cs.URL)
	require.NoError(t, err)
	return "http://" + host + ":" + u.Port()
}

// startFaro runs a faro.receiver component with sourcemap downloads on and
// returns a function that sends one exception and waits for its log line.
func startFaro(t *testing.T, allowedHosts []string) func(marker, filename string) string {
	t.Helper()
	ctx := componenttest.TestContext(t)
	ctrl, err := componenttest.NewControllerFromID(util.TestLogger(t), "faro.receiver")
	require.NoError(t, err)
	port, err := freeport.GetFreePort()
	require.NoError(t, err)
	sink := newLogSink(ctx)

	go func() {
		err := ctrl.Run(ctx, Arguments{
			Server: ServerArguments{Host: "127.0.0.1", Port: port},
			SourceMaps: SourceMapsArguments{
				Download:             true,
				DownloadFromOrigins:  []string{"*"},
				DownloadAllowedHosts: allowedHosts,
				DownloadTimeout:      2 * time.Second,
			},
			Output: OutputArguments{Logs: []loki.LogsReceiver{sink}, Traces: []otelcol.Consumer{}},
		})
		if err != nil && ctx.Err() == nil {
			t.Errorf("faro.receiver stopped: %v", err)
		}
	}()
	util.Eventually(t, func(t require.TestingT) {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/-/ready", port))
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
	})

	return func(marker, filename string) string {
		t.Helper()
		body := fmt.Sprintf(`{
			"logs": [], "measurements": [], "meta": {}, "traces": {"resourceSpans": []},
			"exceptions": [{
				"type": "Error", "value": %q, "timestamp": "2021-01-01T00:00:00Z",
				"stacktrace": {"frames": [{"filename": %q, "function": "eval", "lineno": 5, "colno": 6}]}
			}]}`, marker, filename)
		req, err := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/collect", port), strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Add("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusAccepted, resp.StatusCode)

		var line string
		util.Eventually(t, func(t require.TestingT) {
			l, ok := sink.lineFor(marker)
			require.True(t, ok, "no log line for %s yet", marker)
			line = l
		})
		return line
	}
}

// symbolicated is how the fixture's frame at foo.js:5:6 reads once the
// sourcemap has been applied. An unmapped frame keeps its minified location.
const symbolicated = "actions.ts:6:37"

// TestSourceMapDownloadAllowlistEndToEnd sends real payloads to a running
// faro.receiver whose scripts and sourcemaps come from real HTTP servers. It
// checks both what the receiver writes and what it asks the network for.
func TestSourceMapDownloadAllowlistEndToEnd(t *testing.T) {
	t.Run("allowlist set: downloads from allowed hosts and never contacts others", func(t *testing.T) {
		allowed, blocked := newCountingServer(t), newCountingServer(t)
		blockedBase := blocked.asHost(t, "localhost")
		allowed.jsOverride["/map-elsewhere.js"] = "console.log(1)\n//# sourceMappingURL=" + blockedBase + "/foo.js.map\n"
		allowed.redirects["/redirect.js"] = blockedBase + "/foo.js"
		send := startFaro(t, []string{"127.0.0.1"})

		// A script and sourcemap on an allowed host are downloaded and applied.
		line := send("allowed", allowed.asHost(t, "127.0.0.1")+"/foo.js")
		require.Contains(t, line, symbolicated)
		require.GreaterOrEqual(t, allowed.hits.Load(), int64(2), "script and sourcemap are both fetched")

		// A script on a host outside the list is not fetched, and its frame is left as sent.
		line = send("blocked-script", blockedBase+"/foo.js")
		require.NotContains(t, line, symbolicated)
		require.Contains(t, line, blockedBase[len("http://"):]+"/foo.js:5:6")

		// An allowed script that names a sourcemap on a host outside the list.
		line = send("blocked-map", allowed.asHost(t, "127.0.0.1")+"/map-elsewhere.js")
		require.NotContains(t, line, symbolicated)

		// An allowed script that redirects to a host outside the list.
		line = send("blocked-redirect", allowed.asHost(t, "127.0.0.1")+"/redirect.js")
		require.NotContains(t, line, symbolicated)

		require.Zero(t, blocked.hits.Load(), "the receiver contacted a host outside download_allowed_hosts")
	})

	// Control: with no allowlist the same kind of host is used. This shows the
	// zero above comes from the allowlist, not from a server the receiver could not reach.
	t.Run("no allowlist: any host is downloaded from", func(t *testing.T) {
		other := newCountingServer(t)
		send := startFaro(t, nil)

		line := send("control", other.asHost(t, "localhost")+"/foo.js")
		require.Contains(t, line, symbolicated)
		require.GreaterOrEqual(t, other.hits.Load(), int64(2))
	})
}
