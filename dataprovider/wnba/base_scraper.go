package wnba

import (
	"errors"
	"net/http"
	"time"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/util/request"
)

// UserAgent is shared by the schedule and event endpoints.
const UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"

// NetworkHeaders provides default request headers. Clone it before customizing a scraper.
var NetworkHeaders = http.Header{
	"Accept":                    {"text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8"},
	"Accept-Language":           {"en-US,en;q=0.8"},
	"User-Agent":                {UserAgent},
	"Sec-Ch-Ua-Mobile":          {"?0"},
	"Sec-Gpc":                   {"1"},
	"Upgrade-Insecure-Requests": {"1"},
}

type Scraper struct {
	// Timeout covers all HTTP requests in one attempt, including deployment discovery.
	Timeout        time.Duration
	Debug          bool
	NetworkHeaders http.Header
	// FetchAttempts is the maximum number of attempts, including the first.
	// <= 0 falls back to DefaultFetchAttempts.
	FetchAttempts int
	// FetchRetryBackoff is the delay between retry attempts.
	// <= 0 retries without a delay.
	FetchRetryBackoff time.Duration
	client            *http.Client
	initErr           error
}

func (s *Scraper) Provider() sportscrape.Provider {
	return sportscrape.WNBA
}

const DefaultFetchAttempts = 3

// Init prepares the HTTP client. Scrape reports configuration errors through its output.
func (s *Scraper) Init() {
	if s.Timeout <= 0 {
		s.initErr = errors.New("WNBA timeout must be greater than zero")
		return
	}
	s.initErr = nil
	if s.NetworkHeaders == nil {
		s.NetworkHeaders = NetworkHeaders
	}
	if s.client == nil || s.client.Timeout != s.Timeout {
		s.client = request.NewClient(s.Timeout)
	}
}

// Close releases the scraper's client reference. Go's default transport owns the shared connection pool.
func (s *Scraper) Close() {
	s.client = nil
	s.initErr = nil
}
