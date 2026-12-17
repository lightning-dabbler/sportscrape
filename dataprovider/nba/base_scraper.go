package nba

import (
	"errors"
	"net/http"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/util/request"
)

var NetworkHeaders = network.Headers{
	"accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8",
	"accept-language":           "en-US,en;q=0.8",
	"user-agent":                "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36",
	"sec-ch-ua-mobile":          "?0",
	"sec-gpc":                   "1",
	"upgrade-insecure-requests": "1",
}

type Scraper struct {
	// Timeout covers all HTTP requests in one attempt, including deployment discovery.
	Timeout        time.Duration
	Debug          bool
	NetworkHeaders network.Headers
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
	return sportscrape.NBA
}

const DefaultFetchAttempts = 3

// Init prepares the HTTP client. Scrape reports configuration errors through its output.
func (s *Scraper) Init() {
	if s.Timeout <= 0 {
		s.initErr = errors.New("NBA timeout must be greater than zero")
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
