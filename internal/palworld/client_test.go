package palworld

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStatusParsesBothEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "admin" || p != "testpw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/api/info":
			w.Write([]byte(`{"version":"v1.0.2.101103","servername":"Wild Nest"}`))
		case "/v1/api/metrics":
			w.Write([]byte(`{"serverfps":51,"currentplayernum":3,"maxplayernum":10,"uptime":24309,"serverframetime":19.5}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := New(Config{URL: srv.URL, Password: "testpw", Timeout: time.Second})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := c.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if got.Version != "v1.0.2.101103" || got.PlayersOnline != 3 || got.PlayersMax != 10 ||
		got.UptimeSeconds != 24309 || got.FPS != 51 || got.FrameTimeMS != 19.5 {
		t.Errorf("Status = %+v", got)
	}
	if got.LatencySeconds <= 0 {
		t.Error("LatencySeconds should be measured")
	}
}

// fakeServer answers the REST API and, separately, a pause endpoint. It
// counts REST calls: with AUTO_PAUSE a REST call is the knock that wakes the
// server, so a paused server must see none.
func fakeServer(t *testing.T, pauseBody string) (*httptest.Server, *int) {
	t.Helper()
	restCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/paused":
			if pauseBody == "" {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Write([]byte(pauseBody))
		case "/v1/api/info":
			restCalls++
			w.Write([]byte(`{"version":"v1.0.2.101103","servername":"Wild Nest"}`))
		case "/v1/api/metrics":
			restCalls++
			w.Write([]byte(`{"serverfps":51,"currentplayernum":0,"maxplayernum":10,"uptime":24309,"serverframetime":19.5}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &restCalls
}

func TestPausedServerGetsNoRESTCall(t *testing.T) {
	srv, rest := fakeServer(t, `{"paused":true}`)
	c, _ := New(Config{URL: srv.URL, Password: "pw", Timeout: time.Second, PauseURL: srv.URL + "/paused"})
	got, err := c.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !got.Paused || !got.PauseKnown || got.PlayersOnline != 0 {
		t.Errorf("Status = %+v, want paused with 0 players", got)
	}
	if *rest != 0 {
		t.Errorf("%d REST calls to a paused server, want 0", *rest)
	}
}

func TestAwakeServerIsReadAsBefore(t *testing.T) {
	srv, rest := fakeServer(t, `{"paused":false}`)
	c, _ := New(Config{URL: srv.URL, Password: "pw", Timeout: time.Second, PauseURL: srv.URL + "/paused"})
	got, err := c.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if got.Paused || !got.PauseKnown || got.FPS != 51 || *rest != 2 {
		t.Errorf("Status = %+v (REST calls %d), want awake, read over REST", got, *rest)
	}
}

func TestBrokenPauseEndpointFallsBackToREST(t *testing.T) {
	for name, body := range map[string]string{"error": "", "no field": `{}`, "not json": `paused`} {
		t.Run(name, func(t *testing.T) {
			srv, rest := fakeServer(t, body)
			c, _ := New(Config{URL: srv.URL, Password: "pw", Timeout: time.Second, PauseURL: srv.URL + "/paused"})
			got, err := c.Status(context.Background())
			if err != nil {
				t.Fatalf("Status: %v", err)
			}
			if got.PauseKnown || got.Paused || *rest != 2 {
				t.Errorf("Status = %+v (REST calls %d), want REST fallback, pause unknown", got, *rest)
			}
		})
	}
}
