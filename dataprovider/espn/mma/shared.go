package mma

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/espn/mma/jsonresponse"
	"github.com/lightning-dabbler/sportscrape/util/request"
)

const DefaultFetchAttempts = 3

// NetworkHeaders provides default request headers. Clone it before customizing a scraper.
var NetworkHeaders = http.Header{
	"Accept":          {"application/json"},
	"Accept-Language": {"en-US,en;q=0.8"},
	"User-Agent":      {"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"},
}

type pageClient struct {
	client  *http.Client
	headers http.Header
	debug   bool
}

func (c *pageClient) init(timeout time.Duration, headers http.Header, debug bool) {
	if headers == nil {
		headers = NetworkHeaders
	}
	c.headers = headers
	c.debug = debug
	c.client = request.NewClient(timeout)
}

func (c *pageClient) Close() { c.client = nil }

// fetch returns ESPN's pageContent JSON. Only transient transport and server
// errors are retryable. An unexpected response must not become an empty feed.
func (c *pageClient) fetch(page string, attempts int, backoff time.Duration) ([]byte, error) {
	if c.client == nil {
		return nil, errors.New("ESPN scraper is not initialized")
	}
	if attempts <= 0 {
		attempts = DefaultFetchAttempts
	}
	for attempt := 1; ; attempt++ {
		body, retry, delay, err := c.get(page)
		if err == nil {
			return body, nil
		}
		if !retry || attempt >= attempts {
			return nil, fmt.Errorf("ESPN GET %s: %w", page, err)
		}
		if delay <= 0 {
			delay = max(0, backoff)
		}
		log.Printf("ESPN request %d/%d failed for %s (%v), retrying in %s", attempt, attempts, page, err, delay)
		time.Sleep(delay)
	}
}

func (c *pageClient) get(page string) ([]byte, bool, time.Duration, error) {
	req, err := http.NewRequest(http.MethodGet, page, nil)
	if err != nil {
		return nil, false, 0, err
	}
	query := req.URL.Query()
	query.Set("_xhr", "pageContent")
	req.URL.RawQuery = query.Encode()
	for key, values := range c.headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if c.debug {
		log.Printf("ESPN GET %s", req.URL)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, transient(err), 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		limited := resp.StatusCode == http.StatusTooManyRequests
		var delay time.Duration
		if limited {
			delay = retryAfter(resp.Header.Get("Retry-After"))
		}
		return nil, limited || (resp.StatusCode >= 500 && resp.StatusCode < 600), delay, errors.New(resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, transient(err), 0, err
	}
	return body, false, 0, nil
}

func transient(err error) bool {
	var op *net.OpError
	var networkErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &op) || (errors.As(err, &networkErr) && networkErr.Timeout())
}

func retryAfter(value string) time.Duration {
	if n, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(n) * time.Second
	}
	if when, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(when))
	}
	return 0
}

func decodeSchedule(body []byte, data *jsonresponse.ESPNMMASchedule) error {
	var page struct {
		Schedule jsonresponse.ScheduleContent `json:"schedule"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return fmt.Errorf("decode ESPN schedule: %w", err)
	}
	data.Page.Content = page.Schedule
	if data.Page.Content.Events == nil || data.Page.Content.League.ID == "" {
		return errors.New("ESPN schedule missing events or league ID")
	}
	for _, events := range data.Page.Content.Events {
		for _, event := range events {
			if event.Link == "" {
				continue
			}
			if event.ID == "" {
				return errors.New("ESPN schedule event missing ID")
			}
			if _, err := time.Parse("2006-01-02T15:04Z", event.Date); err != nil {
				return fmt.Errorf("ESPN schedule event %s: %w", event.ID, err)
			}
		}
	}
	return nil
}

func decodeCard(body []byte, data *jsonresponse.ESPNEventData) error {
	if err := json.Unmarshal(body, &data.Page.Content); err != nil {
		return fmt.Errorf("decode ESPN gamepackage: %w", err)
	}
	count := 0
	for _, seg := range data.Page.Content.GamePackage.CardSegs {
		for _, match := range seg.Matches {
			if match.ID == "" {
				return errors.New("ESPN fight missing ID")
			}
			count++
		}
	}
	if count == 0 {
		return errors.New("ESPN gamepackage has no fights in cardSegs")
	}
	return nil
}
