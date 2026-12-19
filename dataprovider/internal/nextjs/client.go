// Package nextjs retrieves server-rendered Next.js page data over HTTP.
package nextjs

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
	// Retryable identifies a provider validation failure that warrants another request.
	Retryable error
	// RetryMissingFeed also retries absent or null feeds.
	RetryMissingFeed bool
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
	return backoff, errors.Is(err, io.ErrUnexpectedEOF) ||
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

func (s *Client) retryablePayload(err error) bool {
	return errors.Is(err, s.Retryable) || (s.RetryMissingFeed && errors.Is(err, ErrFeedMissing))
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
		if s.RetryMissingFeed && errors.Is(err, ErrFeedMissing) {
			err = fmt.Errorf("attempt=%d attempts=%d %w", attempt, attempts, err)
		}
		payloadRetry := s.retryablePayload(err)
		retryHTML = s.RetryWithHTML && (payloadRetry || retryHTML)
		delay, retry := retryDelay(err, s.FetchRetryBackoff)
		if attempt >= attempts || (!retry && !payloadRetry) {
			return fmt.Errorf("fetch Next.js %s from %s: %w", key, page, err)
		}
		log.Printf("Attempt %d/%d fetching %s failed (%v); retrying in %s", attempt, attempts, page, err, delay)
		time.Sleep(delay)
	}
}

type pageResponse struct {
	body                     []byte
	method, url, contentType string
	size                     int64
}

func (r pageResponse) selectFeed(path string, validate func(gjson.Result) error) ([]byte, error) {
	data, err := SelectFeed(r.body, path, validate)
	if r.method != "" && errors.Is(err, ErrFeedMissing) {
		return nil, fmt.Errorf("%w method=%s response_bytes=%d content_type=%q url=%q", err, r.method, r.size, r.contentType, r.url)
	}
	return data, err
}

func (s *Client) getPage(ctx context.Context, address string, data bool) (pageResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return pageResponse{}, err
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
		return pageResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return pageResponse{}, &pageError{url: address, status: resp.StatusCode, retryAfter: parseRetryAfter(resp.Header.Get("Retry-After"))}
	}
	result := pageResponse{url: address, contentType: resp.Header.Get("Content-Type")}
	if data {
		result.body, err = io.ReadAll(resp.Body)
		result.size = int64(len(result.body))
		if s.RetryMissingFeed {
			result.method = "JSON"
		}
		return result, err
	}
	var reader io.Reader = resp.Body
	if s.RetryMissingFeed {
		result.method = "HTML"
		result.size = resp.ContentLength
		// Compressed and chunked responses may have no declared size.
		if result.size < 0 {
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return pageResponse{}, err
			}
			result.size = int64(len(body))
			reader = bytes.NewReader(body)
		}
	}
	result.body, err = nextScript(reader)
	return result, err
}
