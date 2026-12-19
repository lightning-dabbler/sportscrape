//go:build unit

package nextjs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPageDeploymentRefresh(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.URL.RawQuery != "period=Q1&type=advanced" || r.UserAgent() != "test" {
			t.Errorf("unexpected request %s %v", r.URL, r.Header)
		}
		switch r.URL.Path {
		case "/game/a/box-score":
			fmt.Fprintf(w, `<script>ignore</script><script type="application/json" id="__NEXT_DATA__">{"buildId":"build%d","props":{"pageProps":{"game":{"gameId":"html","gameStatus":3}}}}</script>`, n)
		case "/_next/data/build1/en/game/a/box-score.json":
			http.NotFound(w, r)
		case "/_next/data/build3/en/game/a/box-score.json":
			fmt.Fprint(w, `{"pageProps":{"game":{"gameId":"json","gameStatus":3}}}`)
		default:
			t.Errorf("unexpected URL %s", r.URL)
		}
	}))
	defer server.Close()
	s := testClient("")
	for _, want := range []string{"html", "html", "json"} {
		got, err := s.fetchPageData(t.Context(), server.URL+"/game/a/box-score?period=Q1&type=advanced", "game", nil)
		require.NoError(t, err)
		require.Equal(t, want, gjson.GetBytes(got, "gameId").String())
	}
	require.EqualValues(t, 4, calls.Load())
}

func TestConcurrentPageReads(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/_next/data/id/en/games.json?date=2025-06-11" {
			t.Errorf("unexpected URL %s", r.URL)
		}
		fmt.Fprint(w, `{"pageProps":{"gameCardFeed":{"modules":[]}}}`)
	}))
	defer server.Close()
	s := testClient("id")
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.fetchPageData(t.Context(), server.URL+"/games?date=2025-06-11", "gameCardFeed", nil)
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestPageErrors(t *testing.T) {
	for _, tc := range []struct {
		status, requests int
		message          string
	}{
		{403, 1, "403 Forbidden"},
		{429, 2, "429 Too Many Requests"},
		{503, 2, "503 Service Unavailable"},
		{200, 1, "missing Next.js pageProps.game"},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if !strings.HasPrefix(r.URL.Path, "/_next/data/") {
					t.Errorf("unexpected HTML request: %v", r.URL)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, `{"pageProps":{"unexpected":true}}`)
			}))
			defer server.Close()
			s := testClient("id")
			s.HTTP.Timeout = time.Second
			s.FetchAttempts = 2

			err := s.Fetch(server.URL+"/game", "game", nil, nil)
			require.ErrorContains(t, err, tc.message)
			require.EqualValues(t, tc.requests, calls.Load())
		})
	}
}

func TestRetryAfter(t *testing.T) {
	for _, value := range []string{"invalid", "-1", ""} {
		require.Zero(t, parseRetryAfter(value))
	}
	delay, ok := retryDelay(&pageError{status: 429, retryAfter: parseRetryAfter("7")}, time.Second)
	require.True(t, ok)
	require.Equal(t, 7*time.Second, delay)
	require.InDelta(t, 60, parseRetryAfter(time.Now().UTC().Add(time.Minute).Format(http.TimeFormat)).Seconds(), 2)
}

func TestSharedAttemptDeadline(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		select {
		case <-r.Context().Done():
			return
		case <-time.After(350 * time.Millisecond):
		}
		if n == 1 {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<script id="__NEXT_DATA__">{"props":{"pageProps":{"game":{"gameStatus":3}}}}</script>`)
	}))
	defer server.Close()
	s := testClient("old")
	s.HTTP.Timeout = 550 * time.Millisecond
	s.FetchAttempts = 1

	var game json.RawMessage
	err := s.Fetch(server.URL+"/game", "game", &game, nil)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.EqualValues(t, 2, calls.Load())
}

func TestConcurrentBuildRefresh(t *testing.T) {
	s := testClient("old")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_next/data/old/en/games.json":
			http.NotFound(w, r)
		case "/games":
			fmt.Fprint(w, `<script id="__NEXT_DATA__">{"buildId":"new","props":{"pageProps":{"gameCardFeed":{"modules":[]}}}}</script>`)
		case "/_next/data/new/en/games.json":
			fmt.Fprint(w, `{"pageProps":{"gameCardFeed":{"modules":[]}}}`)
		default:
			t.Errorf("unexpected URL %v", r.URL)
		}
	}))
	defer server.Close()

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var feed json.RawMessage
			if err := s.Fetch(server.URL+"/games", "gameCardFeed", &feed, nil); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, "new", s.Site.current.Load().buildID)
}

func testClient(build string) *Client {
	c := &Client{Site: &Site{}, HTTP: &http.Client{Timeout: 2 * time.Second}, NetworkHeaders: http.Header{"User-Agent": {"test"}}}
	if build != "" {
		c.Site.current.Store(&deployment{buildID: build, locale: "en"})
	}
	return c
}

func TestSiteIsolation(t *testing.T) {
	a, b := testClient(""), testClient("")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a", "/b":
			prefix, locale := "", "en"
			if r.URL.Path == "/b" {
				prefix = "/wnba-wl"
				locale = "fr"
			}
			fmt.Fprintf(w, `<script id="__NEXT_DATA__">{"buildId":"%s","assetPrefix":"%s","locale":"%s","props":{"pageProps":{"item":{"source":"html"}}}}</script>`, r.URL.Path[1:], prefix, locale)
		case "/_next/data/a/en/a.json", "/wnba-wl/_next/data/b/fr/b.json":
			fmt.Fprint(w, `{"pageProps":{"item":{"source":"json"}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	for _, want := range []string{"html", "json"} {
		for path, c := range map[string]*Client{"/a": a, "/b": b} {
			var item struct{ Source string }
			require.NoError(t, c.Fetch(server.URL+path, "item", &item, nil))
			require.Equal(t, want, item.Source)
		}
	}
}

func TestMissingScript(t *testing.T) {
	_, err := nextScript(strings.NewReader("<html>no script</html>"))
	require.Error(t, err)
}

func TestCustomRequestHeaders(t *testing.T) {
	headers := http.Header{"X-Test": {"first", "second"}, "Accept": {"text/html"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if values := r.Header.Values("X-Test"); len(values) != 2 || values[0] != "first" || values[1] != "second" {
			t.Errorf("unexpected header values %v", values)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("unexpected Accept %q", got)
		}
		fmt.Fprint(w, "{}")
	}))
	defer server.Close()
	c := testClient("build")
	c.NetworkHeaders = headers
	_, err := c.getPage(context.Background(), server.URL, true)
	require.NoError(t, err)
	require.Equal(t, "text/html", headers.Get("Accept"))
}

func TestMissingFeedClassification(t *testing.T) {
	for _, body := range []string{`{"pageProps":{}}`, `{"pageProps":{"game":null}}`} {
		_, err := SelectFeed([]byte(body), "pageProps.game", nil)
		require.ErrorIs(t, err, ErrFeedMissing)
	}
	for _, body := range []string{`{}`, `{"pageProps":null}`, `{"pageProps":[]}`, `{"pageProps":{"game":1}}`, `{"pageProps":{"game":null}`} {
		_, err := SelectFeed([]byte(body), "pageProps.game", nil)
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrFeedMissing)
	}
}

func TestMissingFeedDiagnostics(t *testing.T) {
	const body = `{"pageProps":{"scores":[],"date":"today"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	c := testClient("id")
	c.FetchAttempts = 1
	c.RetryMissingFeed = true
	err := c.Fetch(server.URL+"/game", "game", nil, nil)
	require.ErrorIs(t, err, ErrFeedMissing)
	for _, field := range []string{"attempt=1", "method=JSON", fmt.Sprintf("response_bytes=%d", len(body)), `content_type="application/json"`, server.URL + "/_next/data/id/en/game.json", `pageProps_keys=["scores" "date"]`} {
		require.ErrorContains(t, err, field)
	}
}
