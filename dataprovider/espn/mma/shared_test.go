//go:build unit

package mma

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/espn/mma/jsonresponse"
	"github.com/lightning-dabbler/sportscrape/dataprovider/espn/mma/model"
	"github.com/lightning-dabbler/sportscrape/runner"
	"github.com/stretchr/testify/require"
)

func TestPageContent(t *testing.T) {
	for _, tc := range []struct {
		status, calls int
		ok            bool
	}{
		{403, 1, false}, {404, 1, false}, {429, 2, true}, {503, 2, true},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("_xhr") != "pageContent" || r.Header.Get("Accept") != "application/json" {
					t.Errorf("wrong request %v", r)
				}
				if calls.Add(1) == 1 {
					w.WriteHeader(tc.status)
					return
				}
				fmt.Fprint(w, `{"schedule":{"league":{"id":"3321"},"events":{}}}`)
			}))
			defer server.Close()
			var c pageClient
			c.init(time.Second, nil, false)
			defer c.Close()
			body, err := c.fetch(server.URL, 2, 0)
			require.EqualValues(t, tc.calls, calls.Load())
			if tc.ok {
				require.NoError(t, err)
				var data jsonresponse.ESPNMMASchedule
				require.NoError(t, decodeSchedule(body, &data))
				require.Empty(t, data.GetScrapableMatchup())
			} else {
				require.ErrorContains(t, err, http.StatusText(tc.status))
			}
		})
	}
	require.Equal(t, 5*time.Second, retryAfter("5"))
	require.InDelta(t, 60, retryAfter(time.Now().UTC().Add(time.Minute).Format(http.TimeFormat)).Seconds(), 2)
	require.Zero(t, retryAfter("bad"))
}

func TestPageTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer server.Close()
	var c pageClient
	c.init(75*time.Millisecond, nil, false)
	defer c.Close()
	_, err := c.fetch(server.URL, 1, 0)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestMalformedContent(t *testing.T) {
	for _, body := range []string{"<html>", "{", "{}", `{"schedule":{"league":{"id":"3321"}}}`, `{"gamepackage":{"cardSegs":[]}}`, `{"gamepackage":{"cardSegs":[{"mtchs":[{}]}]}}`} {
		require.Error(t, decodeCard([]byte(body), new(jsonresponse.ESPNEventData)))
		require.Error(t, decodeSchedule([]byte(body), new(jsonresponse.ESPNMMASchedule)))
	}
}

func TestUFCContent(t *testing.T) {
	var data jsonresponse.ESPNMMASchedule
	require.NoError(t, decodeSchedule([]byte(`{"schedule":{"league":{"id":"3321"},"events":{"20240914":[{"id":"600039853","date":"2024-09-14T23:30Z","link":"/mma/fightcenter"},{"id":"no-link"}]}}}`), &data))
	records := data.GetScrapableMatchup()
	require.Len(t, records, 1)
	require.Equal(t, "600039853", records[0].EventID)
	var card jsonresponse.ESPNEventData
	require.NoError(t, decodeCard([]byte(`{"gamepackage":{"cardSegs":[{"mtchs":[{"id":"401630119","awy":{"id":"42"},"hme":{"id":"43"}}]}]}}`), &card))
	fights := card.GetFightDetails(records[0])
	require.Len(t, fights, 1)
	require.Equal(t, "401630119", fights[0].ID)
	require.Nil(t, fights[0].AwayStatsControlSeconds)
}

func TestDeprecatedFightDetails(t *testing.T) {
	s := &ESPNMMAFightDetailsScraper{League: "pfl", Timeout: time.Second}
	r := runner.NewEventDataRunner(runner.EventDataRunnerConfig[model.Matchup, model.FightDetails]{Scraper: s, KeepAlive: true})
	_, err := r.Run([]model.Matchup{{EventID: "1"}})
	require.ErrorContains(t, err, "deprecated")
	require.Nil(t, s.client)
}

func TestInvalidConfiguration(t *testing.T) {
	s := ESPNMMAMatchupScraper{League: "ufc"}
	s.Init()
	defer s.Close()
	require.Error(t, s.Scrape().Error)
	f := ESPNMMAFightDetailsScraper{League: "ufc"}
	f.Init()
	defer f.Close()
	require.Error(t, f.Scrape(model.Matchup{}).Error)
}

func TestCustomRequestHeaders(t *testing.T) {
	headers := http.Header{"X-Test": {"first", "second"}, "Accept": {"text/html"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if values := r.Header.Values("X-Test"); len(values) != 2 || values[0] != "first" || values[1] != "second" {
			t.Errorf("unexpected header values %v", values)
		}
		if got := r.Header.Get("Accept"); got != "text/html" {
			t.Errorf("unexpected Accept %q", got)
		}
		fmt.Fprint(w, "{}")
	}))
	defer server.Close()
	var c pageClient
	c.init(time.Second, headers, false)
	defer c.Close()
	_, err := c.fetch(server.URL, 1, 0)
	require.NoError(t, err)
	require.Equal(t, "text/html", headers.Get("Accept"))
}
