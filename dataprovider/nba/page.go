package nba

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/tidwall/gjson"
	"golang.org/x/net/html"
)

// nextJSBuildID is NBA.com's deployment identifier from __NEXT_DATA__.
// Concurrent scrapers share only this ID. Each request retrieves fresh feed data.
var nextJSBuildID atomic.Pointer[string]

type pageError struct {
	url        string
	status     int
	retryAfter time.Duration
}

func (e *pageError) Error() string {
	return fmt.Sprintf("NBA GET %s: %d %s", e.url, e.status, http.StatusText(e.status))
}

// retryDelay distinguishes transient failures from configuration and schema errors.
func retryDelay(err error, backoff time.Duration) (time.Duration, bool) {
	var response *pageError
	if errors.As(err, &response) {
		if response.status == http.StatusTooManyRequests {
			if response.retryAfter > 0 {
				return response.retryAfter, true
			}
			return backoff, true
		}
		return backoff, response.status >= 500 && response.status < 600
	}
	var networkErr net.Error
	return backoff, errors.Is(err, ErrBoxScoreStatsMissing) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkErr) && networkErr.Timeout()) || isConnectionError(err)
}

func isConnectionError(err error) bool {
	var op *net.OpError
	return errors.As(err, &op)
}

func parseRetryAfter(value string) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if until, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(until))
	}
	return 0
}

// fetchFeed decodes only the requested pageProps field. A box score page can
// contain hundreds of unrelated play-by-play actions, and vice versa.
func (s *Scraper) fetchFeed(page, key, statsKey string, dest any) error {
	if s.initErr != nil {
		return s.initErr
	}
	if s.client == nil {
		return errors.New("NBA scraper is not initialized")
	}
	attempts := s.FetchAttempts
	if attempts <= 0 {
		attempts = DefaultFetchAttempts
	}
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), s.Timeout)
		data, err := s.fetchPageData(ctx, page, key, statsKey)
		cancel()
		if err == nil {
			if err := json.Unmarshal(data, dest); err != nil {
				return fmt.Errorf("decode NBA %s from %s: %w", key, page, err)
			}
			return nil
		}
		delay, retry := retryDelay(err, s.FetchRetryBackoff)
		if !retry || attempt >= attempts {
			return fmt.Errorf("fetch NBA %s from %s: %w", key, page, err)
		}
		log.Printf("Attempt %d/%d fetching %s failed (%v); retrying in %s", attempt, attempts, page, err, delay)
		time.Sleep(delay)
	}
}

func (s *Scraper) fetchPageData(ctx context.Context, page, key, statsKey string) ([]byte, error) {
	id := nextJSBuildID.Load()
	if id != nil {
		endpoint, err := url.Parse(page)
		if err != nil {
			return nil, err
		}
		endpoint.Path = "/_next/data/" + *id + "/en" + endpoint.Path + ".json"
		endpoint.RawPath = ""
		body, err := s.getPage(ctx, endpoint.String(), true)
		if err == nil {
			return selectFeed(body, "pageProps."+key, statsKey)
		}
		var response *pageError
		if !errors.As(err, &response) || response.status != http.StatusNotFound {
			return nil, err
		}
	}
	// Use the HTML page's embedded data on first access or a stale deployment.
	// Discovery and the JSON request share the same deadline.
	body, err := s.getPage(ctx, page, false)
	if err != nil {
		return nil, err
	}
	data, err := selectFeed(body, "props.pageProps."+key, statsKey)
	if err != nil && !errors.Is(err, ErrBoxScoreStatsMissing) {
		return nil, err
	}
	if build := gjson.GetBytes(body, "buildId"); build.Type == gjson.String && build.Str != "" {
		// A slower worker must not overwrite another worker's refresh.
		nextJSBuildID.CompareAndSwap(id, &build.Str)
	}
	return data, err
}

func (s *Scraper) getPage(ctx context.Context, address string, data bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range s.NetworkHeaders {
		req.Header.Set(k, fmt.Sprint(v))
	}
	if data {
		req.Header.Set("Accept", "application/json")
	}
	if s.Debug {
		log.Printf("NBA GET %s", address)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &pageError{url: address, status: resp.StatusCode, retryAfter: parseRetryAfter(resp.Header.Get("Retry-After"))}
	}
	if data {
		return io.ReadAll(resp.Body)
	}
	return nextScript(resp.Body)
}

func nextScript(r io.Reader) ([]byte, error) {
	z := html.NewTokenizer(r)
	for {
		switch z.Next() {
		case html.ErrorToken:
			if err := z.Err(); err != io.EOF {
				return nil, err
			}
			return nil, errors.New("NBA page missing __NEXT_DATA__")
		case html.StartTagToken:
			name, more := z.TagName()
			if !bytes.Equal(name, []byte("script")) {
				continue
			}
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				if bytes.Equal(k, []byte("id")) && bytes.Equal(v, []byte("__NEXT_DATA__")) {
					if z.Next() != html.TextToken {
						return nil, errors.New("empty __NEXT_DATA__")
					}
					return z.Text(), nil
				}
			}
		}
	}
}

// selectFeed returns a slice of the original response for typed decoding.
func selectFeed(body []byte, path, statsKey string) ([]byte, error) {
	data := gjson.GetBytes(body, path)
	if !data.IsObject() {
		return nil, fmt.Errorf("missing NBA %s", path)
	}
	raw := body[data.Index : data.Index+len(data.Raw)]
	if statsKey == "" {
		return raw, nil
	}
	status := data.Get("gameStatus")
	if status.Type != gjson.Number {
		return nil, fmt.Errorf("missing or invalid NBA %s.gameStatus", path)
	}
	if status.Int() != 3 {
		return raw, nil
	}
	// A final game may contain player identities with no statistics. Check for
	// key presence without decoding every player twice or rejecting DNPs.
	var players, stats bool
	for _, team := range []string{"homeTeam.players", "awayTeam.players"} {
		data.Get(team).ForEach(func(_, player gjson.Result) bool {
			players = true
			stats = player.Get(statsKey).Type == gjson.JSON
			return !stats
		})
		if stats {
			return raw, nil
		}
	}
	if players {
		return nil, fmt.Errorf("%w: no player %s", ErrBoxScoreStatsMissing, statsKey)
	}
	return raw, nil
}
