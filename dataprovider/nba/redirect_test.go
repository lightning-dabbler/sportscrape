//go:build unit

package nba

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
)

func TestGameRedirect(t *testing.T) {
	const page = "/game/test/box-score"
	for _, tc := range []struct {
		from, to    string
		status      int
		unavailable bool
	}{
		{page, "/games", 303, true},
		{"/game/test/play-by-play", "/games?date=2025-11-19", 303, true},
		{"/_next/data/build/en/game/test/box-score.json", "/games", 303, true},
		{"/_next/data/build/en/game/test/play-by-play.json", "/games", 303, true},
		{page, "/games", 301, false},
		{page, "/games", 302, false},
		{page, "/games", 307, false},
		{page, "/games", 308, false},
		{page, "http://www.nba.com/games", 303, false},
		{page, "https://other.example/games", 303, false},
		{page, "/games/", 303, false},
		{page, "/login", 303, false},
		{page, "/game/canonical/box-score", 303, false},
		{"/games?date=2025-11-19", "/games", 303, false},
		{"/_next/data/build/en/games.json", "/games", 303, false},
		{"/game/test", "/games", 303, false},
		{"/other/box-score", "/games", 303, false},
	} {
		t.Run(fmt.Sprintf("%s-%d-%s", tc.from, tc.status, tc.to), func(t *testing.T) {
			original := httptest.NewRequest("GET", "https://www.nba.com"+tc.from, nil)
			dest, err := original.URL.Parse(tc.to)
			require.NoError(t, err)
			req := &http.Request{URL: dest, Response: &http.Response{StatusCode: tc.status}}
			err = checkGameRedirect(req, []*http.Request{original})
			if tc.unavailable {
				require.ErrorIs(t, err, ErrGamePageUnavailable)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestRedirectLimit(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "/login", 302)
	}))
	defer server.Close()
	s := Scraper{Timeout: time.Second}
	s.Init()
	defer s.Close()
	_, err := s.client.Get(server.URL + "/game/test/box-score")
	require.ErrorContains(t, err, "stopped after 10 redirects")
	require.EqualValues(t, 10, calls.Load())
}

func TestUnavailableGameRetrieval(t *testing.T) {
	isolatedSite(t)
	var calls atomic.Int32
	var requested atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/games" && r.URL.Query().Has("discover") {
			fmt.Fprint(w, `<script id="__NEXT_DATA__">{"buildId":"build","props":{"pageProps":{"gameCardFeed":{"cards":[]}}}}</script>`)
			return
		}
		calls.Add(1)
		requested.Store(r.URL.Path)
		http.Redirect(w, r, "/games", 303)
	}))
	defer server.Close()
	s := NewBoxScoreTraditionalScraper(WithBoxScoreTraditionalTimeout(time.Second))
	s.Init()
	defer s.Close()
	m := model.Matchup{EventID: "test", ShareURL: server.URL + "/game/test"}
	for _, path := range []string{"/game/test/box-score", "/_next/data/build/en/game/test/box-score.json"} {
		calls.Store(0)
		err := s.Scrape(m).Error
		require.ErrorIs(t, err, ErrGamePageUnavailable)
		require.Equal(t, path, requested.Load())
		require.EqualValues(t, 1, calls.Load())
		if path == "/game/test/box-score" {
			require.NoError(t, s.fetchFeed(server.URL+"/games?discover", "gameCardFeed", nil, &struct{}{}))
		}
	}
}
