package nba

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/util/request"
)

// NetworkHeaders provides default request headers. Clone it before customizing a scraper.
var NetworkHeaders = http.Header{
	"Accept":                    {"text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8"},
	"Accept-Language":           {"en-US,en;q=0.8"},
	"User-Agent":                {"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"},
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
	// FetchRetryBackoff sets the delay between retries. Box scores use it as
	// the initial delay with exponential backoff and jitter, capped at one minute.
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
		s.client.CheckRedirect = checkGameRedirect
	}
}

// Close releases the scraper's client reference. Go's default transport owns the shared connection pool.
func (s *Scraper) Close() {
	s.client = nil
	s.initErr = nil
}

// ErrGamePageUnavailable identifies an NBA game page redirected to the schedule.
var ErrGamePageUnavailable = errors.New("NBA.com game page unavailable")

var gamePage = regexp.MustCompile(`^/game/[^/]+/(box-score|play-by-play)$`)
var gameData = regexp.MustCompile(`^/_next/data/[^/]+/[^/]+/game/[^/]+/(box-score|play-by-play)\.json$`)

// checkGameRedirect stops unavailable game requests before fetching the schedule.
func checkGameRedirect(req *http.Request, via []*http.Request) error {
	original := via[0].URL
	if req.Response.StatusCode == http.StatusSeeOther && req.URL.Path == "/games" &&
		req.URL.Scheme == original.Scheme && strings.EqualFold(req.URL.Host, original.Host) &&
		(gamePage.MatchString(original.Path) || gameData.MatchString(original.Path)) {
		return ErrGamePageUnavailable
	}
	// Setting CheckRedirect replaces net/http's default limit.
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}
