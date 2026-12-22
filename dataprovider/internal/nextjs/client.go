// Package nextjs retrieves server-rendered Next.js page data over HTTP.
package nextjs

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

	"github.com/tidwall/gjson"
)

// Client retrieves one pageProps object per call. Configure before concurrent use.
type Client struct {
	HTTP              *http.Client
	Site              *Site
	NetworkHeaders    http.Header
	Debug             bool
	FetchAttempts     int
	FetchRetryBackoff time.Duration
	// ValidatePageProps receives pageProps and the complete JSON document before feed selection.
	ValidatePageProps func(props gjson.Result, body []byte) error
	// RetryBackoff optionally adjusts the configured delay after a failed
	// attempt (numbered from one). A server-specified delay takes precedence.
	RetryBackoff func(base time.Duration, attempt int) time.Duration
	// Retryable identifies a provider validation failure that warrants another request.
	Retryable error
	// RetryWithHTML uses the original page for the last attempt following
	// a retryable validation error. It never adds an extra attempt.
	RetryWithHTML bool
}

type pageError struct {
	url        string
	status     int
	retryAfter time.Duration
}

func (e *pageError) Error() string {
	return fmt.Sprintf("GET %s: %d %s", e.url, e.status, http.StatusText(e.status))
}

// retryDelay distinguishes transient failures from configuration and schema errors.
func (s *Client) retryDelay(err error, attempt int) (time.Duration, bool) {
	var response *pageError
	if errors.As(err, &response) {
		throttled := response.status == http.StatusTooManyRequests
		if !throttled && (response.status < 500 || response.status >= 600) {
			return 0, false
		}
		if response.retryAfter > 0 && (throttled || s.RetryBackoff != nil) {
			return response.retryAfter, true
		}
	} else if !errors.Is(err, s.Retryable) && !isConnectionError(err) {
		return 0, false
	}
	if s.RetryBackoff != nil {
		return s.RetryBackoff(s.FetchRetryBackoff, attempt), true
	}
	return s.FetchRetryBackoff, true
}

func isConnectionError(err error) bool {
	var op *net.OpError
	var networkErr net.Error
	return errors.As(err, &op) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkErr) && networkErr.Timeout())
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

// Fetch decodes the selected object into dest after optional provider validation.
func (s *Client) Fetch(page, key string, dest any, validate func(gjson.Result) error) error {
	attempts := s.FetchAttempts
	if attempts <= 0 {
		attempts = 3
	}
	var retryHTML bool
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), s.HTTP.Timeout)
		var data []byte
		var err error
		if retryHTML && attempt == attempts {
			data, err = s.fetchHTML(ctx, page, key, validate, s.Site.current.Load())
		} else {
			data, err = s.fetchPageData(ctx, page, key, validate)
		}
		cancel()
		if err == nil {
			if err := json.Unmarshal(data, dest); err != nil {
				return fmt.Errorf("decode Next.js %s from %s: %w", key, page, err)
			}
			return nil
		}
		retryHTML = s.RetryWithHTML && errors.Is(err, s.Retryable)
		if attempt >= attempts {
			return fmt.Errorf("fetch Next.js %s from %s: %w", key, page, err)
		}
		delay, retry := s.retryDelay(err, attempt)
		if !retry {
			return fmt.Errorf("fetch Next.js %s from %s: %w", key, page, err)
		}
		log.Printf("Attempt %d/%d fetching %s failed (%v); retrying in %s", attempt, attempts, page, err, delay)
		time.Sleep(delay)
	}
}

func (s *Client) getPage(ctx context.Context, address string, data bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	for key, values := range s.NetworkHeaders {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if data {
		req.Header.Set("Accept", "application/json")
	}
	if s.Debug {
		log.Printf("GET %s", address)
	}
	resp, err := s.HTTP.Do(req)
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
