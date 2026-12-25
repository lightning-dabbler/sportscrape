package nba

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/lightning-dabbler/sportscrape/util"
)

const reportBase = "https://ak-static.cms.nba.com/referee/injury/"
const reportIndex = "https://www.nba.com/players/injury-report"

// The cells in this published PDF are shifted out of their columns, so its
// rows cannot be read reliably.
const garbledReport = reportBase + "Injury-Report_2019-11-13_03PM.pdf"

// InjuriesScraper returns all rows from official NBA reports in publication order.
type InjuriesScraper struct {
	Scraper
	// Date and EndDate are inclusive Eastern publication dates.
	Date, EndDate  string
	Latest         bool
	reportInterval time.Duration
}

type InjuriesScraperOption func(*InjuriesScraper)

func WithInjuriesDate(date string) InjuriesScraperOption {
	return func(s *InjuriesScraper) { s.Date = date }
}

func WithInjuriesEndDate(date string) InjuriesScraperOption {
	return func(s *InjuriesScraper) { s.EndDate = date }
}

func WithInjuriesLatest() InjuriesScraperOption { return func(s *InjuriesScraper) { s.Latest = true } }

func WithInjuriesTimeout(timeout time.Duration) InjuriesScraperOption {
	return func(s *InjuriesScraper) { s.Timeout = timeout }
}

// NewInjuriesScraper defaults to a two-minute timeout per request.
func NewInjuriesScraper(opts ...InjuriesScraperOption) *InjuriesScraper {
	s := &InjuriesScraper{Scraper: Scraper{Timeout: 2 * time.Minute}, reportInterval: 250 * time.Millisecond}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *InjuriesScraper) Feed() sportscrape.Feed { return sportscrape.NBAInjuries }

// Validate checks the date options without making any requests.
func (s *InjuriesScraper) Validate() error {
	if s.Latest {
		if s.Date != "" || s.EndDate != "" {
			return errors.New("NBA injuries cannot combine Latest with Date or EndDate")
		}
		return nil
	}
	_, _, err := s.dateRange()
	return err
}

// dateRange returns the inclusive [start, end] range (end == start if EndDate is unset).
// Future dates have no reports yet, so start must not be one and end stops at today.
func (s *InjuriesScraper) dateRange() (time.Time, time.Time, error) {
	if s.Date == "" {
		return time.Time{}, time.Time{}, errors.New("NBA injuries requires Date or Latest (EndDate requires Date)")
	}
	start, err := util.DateStrToTime(s.Date)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid Date: %w", err)
	}
	end := start
	if s.EndDate != "" {
		if end, err = util.DateStrToTime(s.EndDate); err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid EndDate: %w", err)
		}
		if end.Before(start) {
			return time.Time{}, time.Time{}, errors.New("EndDate must not be before Date")
		}
	}
	today, err := util.DateStrToTime(time.Now().In(eastern).Format(time.DateOnly))
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if start.After(today) {
		return time.Time{}, time.Time{}, fmt.Errorf("NBA injury reports are not published yet: Date %s is in the future", start.Format(time.DateOnly))
	}
	if end.After(today) {
		end = today
	}
	return start, end, nil
}

var reportFile = regexp.MustCompile(`Injury-Report_[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}(_[0-9]{2})?[AP]M\.pdf`)

// Index filenames order the links. Only PDF headers set report_timestamp.
func latestReportURL(index []byte) (string, error) {
	var latest time.Time
	var url string
	for _, file := range reportFile.FindAllString(string(index), -1) {
		stamp := strings.TrimSuffix(strings.TrimPrefix(file, "Injury-Report_"), ".pdf")
		layout := "2006-01-02_03_04PM"
		if strings.Count(stamp, "_") == 1 {
			stamp = stamp[:13] + "_00" + stamp[13:]
		}
		t, err := time.ParseInLocation(layout, stamp, eastern)
		if err == nil && t.After(latest) {
			latest = t
			url = reportBase + file
		}
	}
	if url == "" {
		return "", errors.New("NBA injury report index has no recognized PDF links")
	}
	return url, nil
}

func reportURLs(date time.Time) []string {
	day := date.Format(time.DateOnly)
	var urls []string
	// On Dec 22 the archive switched during the day. Midnight still used
	// _12AM, while late reports already used minute suffixes such as _11_45PM.
	const transition = "2025-12-22"
	for hour := 0; hour < 24; hour++ {
		stamp := date.Add(time.Duration(hour) * time.Hour)
		if day <= transition {
			urls = append(urls, reportBase+stamp.Format("Injury-Report_2006-01-02_03PM.pdf"))
		}
		if day >= transition {
			for minute := 0; minute < 60; minute += 15 {
				urls = append(urls, reportBase+stamp.Add(time.Duration(minute)*time.Minute).Format("Injury-Report_2006-01-02_03_04PM.pdf"))
			}
		}
	}
	return urls
}

// missingReportError holds the HTTP status of an archive URL with no report.
type missingReportError string

func (e missingReportError) Error() string { return "no report at archive URL: " + string(e) }

func (s *InjuriesScraper) download(url string) ([]byte, error) {
	attempts := s.FetchAttempts
	if attempts <= 0 {
		attempts = DefaultFetchAttempts
	}
	var err error
	delay := s.FetchRetryBackoff
	for i := 0; i < attempts; i++ {
		if i > 0 {
			time.Sleep(delay)
			delay = s.FetchRetryBackoff
		}
		req, e := http.NewRequest(http.MethodGet, url, nil)
		if e != nil {
			return nil, e
		}
		req.Header = s.NetworkHeaders.Clone()
		resp, e := s.client.Do(req)
		if e != nil {
			err = e
			continue
		}
		if resp.StatusCode != http.StatusOK {
			// Missing archive keys return XML 403s. An HTML 403 is a
			// site-wide access denial and must not become a partial success.
			content := strings.ToLower(resp.Header.Get("Content-Type"))
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			missing := resp.StatusCode == http.StatusNotFound || (resp.StatusCode == http.StatusForbidden && strings.Contains(content, "xml"))
			if strings.HasPrefix(url, reportBase) && missing {
				return nil, missingReportError(resp.Status)
			}
			err = errors.New(resp.Status)
			if strings.HasPrefix(url, reportBase) && resp.StatusCode == http.StatusForbidden {
				err = fmt.Errorf("NBA injury archive is blocking requests: %s", resp.Status)
			}
			if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				break
			}
			after := resp.Header.Get("Retry-After")
			if seconds, e := strconv.ParseUint(after, 10, 32); e == nil && seconds > 0 {
				delay = time.Duration(seconds) * time.Second
			} else if until, e := http.ParseTime(after); e == nil && until.After(time.Now()) {
				delay = time.Until(until)
			}
			continue
		}
		const limit = 16 << 20
		b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		_ = resp.Body.Close()
		if e != nil {
			err = e
			continue
		}
		if len(b) > limit {
			return nil, errors.New("response exceeds download limit")
		}
		return b, nil
	}
	return nil, err
}

// reports reads the available PDFs one at a time, in publication order. It also
// returns how many were retrieved and how many were skipped as garbled.
func (s *InjuriesScraper) reports(urls []string, day string) ([]model.Injury, int, int, error) {
	var rows []model.Injury
	retrieved, skipped := 0, 0
	for i, url := range urls {
		if url == garbledReport {
			slog.Warn("Skipping garbled NBA injury report", "url", url)
			skipped++
			continue
		}
		// The archive blocks clients that send requests too quickly.
		if i > 0 {
			time.Sleep(s.reportInterval)
		}
		pull := time.Now().UTC()
		data, err := s.download(url)
		var missing missingReportError
		if !s.Latest && errors.As(err, &missing) {
			slog.Debug("No NBA injury report at this time slot", "url", url, "status", string(missing))
			continue
		}
		if err != nil {
			return nil, 0, 0, fmt.Errorf("%s: %w", url, err)
		}
		report, err := parseReport(data, url, pull)
		if err != nil {
			return nil, 0, 0, err
		}
		if !s.Latest && report.timestamp.In(eastern).Format(time.DateOnly) != day {
			return nil, 0, 0, fmt.Errorf("unexpected publication date in %s", url)
		}
		slog.Debug("Retrieved NBA injury report", "url", url, "report_timestamp", report.timestamp, "players", len(report.players))
		rows = append(rows, report.players...)
		retrieved++
	}
	slog.Info("NBA injury reports", "date", day, "retrieved", retrieved, "skipped", skipped, "unavailable", len(urls)-retrieved-skipped, "players", len(rows))
	return rows, retrieved, skipped, nil
}

func (s *InjuriesScraper) Scrape() (out sportscrape.MatchupOutput[model.Injury]) {
	if out.Error = s.Validate(); out.Error != nil {
		return
	}
	if s.initErr != nil {
		out.Error = s.initErr
		return
	}
	if s.client == nil {
		out.Error = errors.New("NBA injuries scraper is not initialized")
		return
	}

	games := newInjuryGames(s)
	retrieved := 0
	collect := func(urls []string, day string) error {
		rows, n, skipped, err := s.reports(urls, day)
		if err != nil {
			return err
		}
		retrieved += n
		out.Context.Skips += skipped
		if n == 0 {
			slog.Warn("No accessible NBA injury reports", "date", day)
		}
		rows, err = games.match(rows)
		if err != nil {
			return err
		}
		out.Output = append(out.Output, rows...)
		return nil
	}
	if s.Latest {
		index, err := s.download(reportIndex)
		if err != nil {
			out.Error = fmt.Errorf("%s: %w", reportIndex, err)
			return
		}
		url, err := latestReportURL(index)
		if err != nil {
			out.Error = err
			return
		}
		if out.Error = collect([]string{url}, "latest"); out.Error != nil {
			return
		}
	} else {
		start, end, err := s.dateRange()
		if err != nil {
			out.Error = err
			return
		}
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			if out.Error = collect(reportURLs(d), d.Format(time.DateOnly)); out.Error != nil {
				return
			}
		}
		if retrieved == 0 {
			out.Error = s.checkNoReports(start, end)
			return
		}
	}
	for _, game := range slices.Sorted(maps.Keys(games.skipped)) {
		slog.Warn("Skipping NBA injuries for unscheduled game", "game", game, "rows", games.skipped[game])
	}
	out.Context.Skips += len(games.skipped)
	warnInjuryCollisions(out.Output)
	return
}
