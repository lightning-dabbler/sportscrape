//go:build unit

package feed

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
)

// cliCacheKey supplies the two ranges used by the export fixtures.
func cliCacheKey(id, resource, period string) string {
	span := `{"rangeType":0,"startPeriod":0,"endPeriod":0}`
	if period == "Q1" {
		span = `{"rangeType":1,"startPeriod":1,"endPeriod":1}`
	}
	return fmt.Sprintf(`{"gameId":%q,"resource":%q,"rangePeriod":%q}`, id, resource, span)
}

// TestWriteNBABoxScores checks which game results reach the exported file.
func TestWriteNBABoxScores(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		away := `{"statistics":{"minutes":"1","points":10}}`
		switch r.URL.Path {
		case "/fallback/box-score":
			const team = `{"players":[{"personId":1,"statistics":{"points":20,"fieldGoalsAttempted":14,"reboundsTotal":9}}]}`
			fmt.Fprintf(w, `<script id="__NEXT_DATA__">{"props":{"pageProps":{
				"view":{"id":"box-score"},
				"initialQueryParams":{"type":"traditional","period":"Q1"},
				"periodOptions":null,
				"boxscoreParams":{"initialBoxscoreCacheKey":null,"defaultRangeString":null},
				"game":{"gameId":"fallback","gameStatus":3,"whStatus":0,"period":4,"homeTeam":%s,"awayTeam":%s}
			}}}</script>`, team, team)
			return
		case "/missing/box-score":
			away = `{"personId":2}`
		case "/failed/box-score":
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case "/invalid/box-score":
			away = `{"statistics":{"points":"bad"}}`
		}
		id := strings.Split(r.URL.Path, "/")[1]
		key := cliCacheKey(id, "traditional", r.URL.Query().Get("period"))
		fmt.Fprintf(w, `<script id="__NEXT_DATA__">{"props":{"pageProps":{"boxscoreParams":{"initialBoxscoreCacheKey":%q},"game":{"gameId":%q,"gameStatus":3,"period":1,"gameLabel":"Rising Stars Semifinal","homeTeam":{"players":[{"statistics":{"minutes":"-77:0-7","points":6}},{"statistics":{"minutes":"95:09","points":8}}]},"awayTeam":{"players":[%s]}}}}}</script>`, key, id, away)
	}))
	defer server.Close()
	for _, tc := range []struct {
		name     string
		games    []string
		period   nba.Period
		failure  string
		wantFile bool
	}{
		{"valid", []string{"valid"}, nba.Full, "", true},
		{"mixed quarter", []string{"valid", "fallback"}, nba.Q1, "", true},
		{"unsupported quarter", []string{"fallback"}, nba.Q1, "", false},
		{"unresolved quarter", []string{"valid", "fallback", "missing"}, nba.Q1, "awayTeam", false},
		{"partial", []string{"valid", "missing"}, nba.Full, "awayTeam", false},
		{"missing", []string{"missing"}, nba.Full, "awayTeam", false},
		{"missing and failed", []string{"missing", "failed"}, nba.Full, "503", false},
		{"service", []string{"valid", "failed"}, nba.Full, "503", false},
		{"decode", []string{"valid", "invalid"}, nba.Full, "decode", false},
		{"regulation", []string{"missing"}, nba.AllOT, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var games []model.Matchup
			for _, id := range tc.games {
				games = append(games, model.Matchup{EventID: id, ShareURL: server.URL + "/" + id})
			}
			e := &NBAExtractor{OutputPath: filepath.Join(t.TempDir(), "games.jsonl"), Format: "jsonl", Concurrency: 2}
			s := nba.NewBoxScoreTraditionalScraper(nba.WithBoxScoreTraditionalTimeout(time.Second), nba.WithBoxScoreTraditionalPeriod(tc.period))
			s.FetchAttempts = 1
			err := writeNBABoxScores(t.Context(), e, games, s)
			if tc.failure != "" {
				require.ErrorContains(t, err, tc.failure)
			} else {
				require.NoError(t, err)
			}
			if !tc.wantFile {
				require.NoFileExists(t, e.OutputPath)
				return
			}
			body, err := os.ReadFile(e.OutputPath)
			require.NoError(t, err)
			lines := strings.Split(strings.TrimSpace(string(body)), "\n")
			require.Len(t, lines, 3)
			for i, line := range lines {
				var row model.BoxScoreTraditional
				require.NoError(t, json.Unmarshal([]byte(line), &row))
				require.Equal(t, "valid", row.EventID)
				require.EqualValues(t, []int{6, 8, 10}[i], row.Points)
				require.Equal(t, []float32{0, 95.15, 1}[i], row.Minutes)
			}
		})
	}
}

func TestWriteTrackingCoverage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.Split(r.URL.Path, "/")[1]
		key := cliCacheKey(id, "tracking", "")
		flag, touches := 1, 0
		switch id {
		case "gap":
			flag = 0
		case "valid":
			touches = 5
		}
		fmt.Fprintf(w, `<script id="__NEXT_DATA__">{"props":{"pageProps":{"boxscoreParams":{"initialBoxscoreCacheKey":%q},"game":{"gameId":%q,"gameStatus":3,"ptAvailable":%d,"homeTeam":{"players":[{"personId":1,"statistics":{"touches":%d}}]},"awayTeam":{"players":[{"personId":2,"statistics":{"touches":%d}}]}}}}}</script>`, key, id, flag, touches, touches)
	}))
	defer server.Close()
	for _, id := range []string{"gap", "missing"} {
		t.Run(id, func(t *testing.T) {
			e := &NBAExtractor{OutputPath: filepath.Join(t.TempDir(), "tracking.jsonl"), Format: "jsonl", Concurrency: 2}
			s := nba.NewBoxScoreTrackingScraper(nba.WithBoxScoreTrackingTimeout(time.Second))
			err := writeNBABoxScores(t.Context(), e, []model.Matchup{
				{EventID: "valid", ShareURL: server.URL + "/valid"},
				{EventID: id, ShareURL: server.URL + "/" + id},
			}, s)
			if id == "missing" {
				require.ErrorIs(t, err, nba.ErrBoxScoreStatsMissing)
				require.NoFileExists(t, e.OutputPath)
				return
			}
			require.NoError(t, err)
			data, err := os.ReadFile(e.OutputPath)
			require.NoError(t, err)
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			require.Len(t, lines, 2)
			for _, line := range lines {
				var row model.BoxScoreTracking
				require.NoError(t, json.Unmarshal([]byte(line), &row))
				require.Equal(t, "valid", row.EventID)
				require.Positive(t, row.Touches)
			}
		})
	}
}
