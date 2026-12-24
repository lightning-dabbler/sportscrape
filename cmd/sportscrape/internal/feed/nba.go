package feed

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/cmd/sportscrape/internal/exporters"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/lightning-dabbler/sportscrape/runner"
	"github.com/lightning-dabbler/sportscrape/scraper"
)

var (
	NBAConcurrencyOptions string = strings.Join([]string{
		"'live-box-score'",
		"'advanced-box-score[-q1|-q2|-q3|-q4|-h1|-h2|-ot]'",
		"'traditional-box-score[-q1|-q2|-q3|-q4|-h1|-h2|-ot]'",
		"'scoring-box-score[-q1|-q2|-q3|-q4|-h1|-h2|-ot]'",
		"'usage-box-score[-q1|-q2|-q3|-q4|-h1|-h2|-ot]'",
		"'misc-box-score[-q1|-q2|-q3|-q4|-h1|-h2|-ot]'",
		"'four-factors-box-score[-q1|-q2|-q3|-q4|-h1|-h2|-ot]'",
		"'hustle-box-score'",
		"'matchups-box-score'",
		"'defense-box-score'",
		"'tracking-box-score'",
		"'play-by-play'",
	}, ", ")
	NBAOptions string = fmt.Sprintf("'matchup', 'matchup-periods', 'injuries', %s", NBAConcurrencyOptions)
	ErrNBA     error  = fmt.Errorf("invalid nba.com feed, valid options: %s", NBAOptions)
)

type NBAExtractor struct {
	Latest            bool
	EndDate           string
	Feed              string
	Date              string
	FetchAttempts     int
	FetchRetryBackoff time.Duration
	Timeout           time.Duration
	Concurrency       int
	OutputPath        string
	Format            string
	S3Config          exporters.S3Config
	ParquetOptions    []exporters.ParquetConfigOption
}

func (e *NBAExtractor) ValidateFeed() error {
	if err := exporters.ValidateFormat(e.Format); err != nil {
		return err
	}
	if e.Feed == "injuries" {
		return e.injuriesScraper().Validate()
	}
	if e.Latest || e.EndDate != "" {
		return errors.New("--latest and --end-date are only supported for NBA injuries")
	}
	switch e.Feed {
	case "matchup", "matchup-periods",
		"live-box-score",
		"advanced-box-score", "advanced-box-score-q1", "advanced-box-score-q2", "advanced-box-score-q3", "advanced-box-score-q4", "advanced-box-score-h1", "advanced-box-score-h2", "advanced-box-score-ot",
		"traditional-box-score", "traditional-box-score-q1", "traditional-box-score-q2", "traditional-box-score-q3", "traditional-box-score-q4", "traditional-box-score-h1", "traditional-box-score-h2", "traditional-box-score-ot",
		"scoring-box-score", "scoring-box-score-q1", "scoring-box-score-q2", "scoring-box-score-q3", "scoring-box-score-q4", "scoring-box-score-h1", "scoring-box-score-h2", "scoring-box-score-ot",
		"usage-box-score", "usage-box-score-q1", "usage-box-score-q2", "usage-box-score-q3", "usage-box-score-q4", "usage-box-score-h1", "usage-box-score-h2", "usage-box-score-ot",
		"misc-box-score", "misc-box-score-q1", "misc-box-score-q2", "misc-box-score-q3", "misc-box-score-q4", "misc-box-score-h1", "misc-box-score-h2", "misc-box-score-ot",
		"four-factors-box-score", "four-factors-box-score-q1", "four-factors-box-score-q2", "four-factors-box-score-q3", "four-factors-box-score-q4", "four-factors-box-score-h1", "four-factors-box-score-h2", "four-factors-box-score-ot",
		"hustle-box-score", "matchups-box-score", "defense-box-score", "tracking-box-score",
		"play-by-play":
		return nil
	default:
		return ErrNBA
	}
}

func (e *NBAExtractor) Scrape(ctx context.Context) error {
	switch e.Feed {
	case "injuries":
		rows, err := runner.NewMatchupRunner(runner.MatchupRunnerConfig[model.Injury]{Scraper: e.injuriesScraper()}).Run()
		if err != nil {
			return err
		}
		return exporters.BuildAndWrite(ctx, e.OutputPath, e.Format, e.S3Config, rows, e.ParquetOptions...)
	case "matchup":
		return e.scrapeMatchup(ctx)
	case "matchup-periods":
		return e.scrapeMatchupPeriods(ctx)
	case "live-box-score":
		return e.scrapeLiveBoxScore(ctx)
	case "hustle-box-score":
		return e.scrapeHustleBoxScore(ctx)
	case "matchups-box-score":
		return e.scrapeMatchupsBoxScore(ctx)
	case "defense-box-score":
		return e.scrapeDefenseBoxScore(ctx)
	case "tracking-box-score":
		return e.scrapeTrackingBoxScore(ctx)
	case "play-by-play":
		return e.scrapePlayByPlay(ctx)
	case "advanced-box-score", "advanced-box-score-q1", "advanced-box-score-q2", "advanced-box-score-q3", "advanced-box-score-q4", "advanced-box-score-h1", "advanced-box-score-h2", "advanced-box-score-ot":
		return e.scrapeAdvancedBoxScore(ctx, e.period())
	case "traditional-box-score", "traditional-box-score-q1", "traditional-box-score-q2", "traditional-box-score-q3", "traditional-box-score-q4", "traditional-box-score-h1", "traditional-box-score-h2", "traditional-box-score-ot":
		return e.scrapeTraditionalBoxScore(ctx, e.period())
	case "scoring-box-score", "scoring-box-score-q1", "scoring-box-score-q2", "scoring-box-score-q3", "scoring-box-score-q4", "scoring-box-score-h1", "scoring-box-score-h2", "scoring-box-score-ot":
		return e.scrapeScoringBoxScore(ctx, e.period())
	case "usage-box-score", "usage-box-score-q1", "usage-box-score-q2", "usage-box-score-q3", "usage-box-score-q4", "usage-box-score-h1", "usage-box-score-h2", "usage-box-score-ot":
		return e.scrapeUsageBoxScore(ctx, e.period())
	case "misc-box-score", "misc-box-score-q1", "misc-box-score-q2", "misc-box-score-q3", "misc-box-score-q4", "misc-box-score-h1", "misc-box-score-h2", "misc-box-score-ot":
		return e.scrapeMiscBoxScore(ctx, e.period())
	case "four-factors-box-score", "four-factors-box-score-q1", "four-factors-box-score-q2", "four-factors-box-score-q3", "four-factors-box-score-q4", "four-factors-box-score-h1", "four-factors-box-score-h2", "four-factors-box-score-ot":
		return e.scrapeFourFactorsBoxScore(ctx, e.period())
	default:
		return fmt.Errorf("%w: %q", ErrUnsupportedFeed, e.Feed)
	}
}

// period derives the nba.Period from the feed suffix.
func (e *NBAExtractor) period() nba.Period {
	switch {
	case strings.HasSuffix(e.Feed, "-q1"):
		return nba.Q1
	case strings.HasSuffix(e.Feed, "-q2"):
		return nba.Q2
	case strings.HasSuffix(e.Feed, "-q3"):
		return nba.Q3
	case strings.HasSuffix(e.Feed, "-q4"):
		return nba.Q4
	case strings.HasSuffix(e.Feed, "-h1"):
		return nba.H1
	case strings.HasSuffix(e.Feed, "-h2"):
		return nba.H2
	case strings.HasSuffix(e.Feed, "-ot"):
		return nba.AllOT
	default:
		return nba.Full
	}
}

func (e *NBAExtractor) retrieveMatchup() ([]model.Matchup, error) {
	scraper := nba.NewMatchupScraper(
		nba.WithMatchupDate(e.Date),
		nba.WithMatchupTimeout(e.Timeout),
	)
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return runner.NewMatchupRunner(
		runner.MatchupRunnerConfig[model.Matchup]{
			Scraper: scraper,
		},
	).Run()
}

func (e *NBAExtractor) scrapeMatchup(ctx context.Context) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	return exporters.BuildAndWrite(ctx, e.OutputPath, e.Format, e.S3Config, matchups, e.ParquetOptions...)
}

func (e *NBAExtractor) scrapeMatchupPeriods(ctx context.Context) error {
	scraper := nba.NewMatchupPeriodsScraper(
		nba.WithMatchupPeriodsDate(e.Date),
		nba.WithMatchupPeriodsTimeout(e.Timeout),
	)
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	matchups, err := runner.NewMatchupRunner(
		runner.MatchupRunnerConfig[model.MatchupPeriods]{
			Scraper: scraper,
		},
	).Run()
	if err != nil {
		return err
	}
	return exporters.BuildAndWrite(ctx, e.OutputPath, e.Format, e.S3Config, matchups, e.ParquetOptions...)
}

func (e *NBAExtractor) scrapeLiveBoxScore(ctx context.Context) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreLiveScraper(nba.WithBoxScoreLiveTimeout(e.Timeout))
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

// nbaOutcomes distinguishes confirmed gaps from other empty results in one export.
type nbaOutcomes[E any] struct {
	scraper.EventDataScraper[model.Matchup, E]
	mu          sync.Mutex
	redirected  []string
	coverageGap bool
}

// Scrape records only the final outcome after any provider retries.
func (o *nbaOutcomes[E]) Scrape(m model.Matchup) sportscrape.EventDataOutput[E] {
	result := o.EventDataScraper.Scrape(m)
	if result.Error != nil {
		o.mu.Lock()
		defer o.mu.Unlock()
		switch {
		case errors.Is(result.Error, nba.ErrGamePageUnavailable):
			o.redirected = append(o.redirected, m.EventID)
		case errors.Is(result.Error, nba.ErrBoxScoreStatsUnavailable):
			o.coverageGap = true
		}
	}
	return result
}

// writeNBAEventData guards against silently losing a whole export to redirects.
func writeNBAEventData[E any](ctx context.Context, e *NBAExtractor, matchups []model.Matchup, source scraper.EventDataScraper[model.Matchup, E]) error {
	outcomes := &nbaOutcomes[E]{EventDataScraper: source}
	skip := []error{nba.ErrGamePageUnavailable}
	if source.Feed() != sportscrape.NBAPlayByPlay {
		skip = append(skip, nba.ErrBoxScoreStatsUnavailable)
	}
	records, err := runner.NewEventDataRunner(runner.EventDataRunnerConfig[model.Matchup, E]{
		Concurrency: e.Concurrency,
		Scraper:     outcomes,
		SkipErrors:  skip,
	}).Run(matchups)
	if err != nil {
		return err
	}
	// Run has joined all workers, so the recorded outcomes are now stable.
	if ids := outcomes.redirected; len(ids) > 0 && len(records) == 0 && !outcomes.coverageGap {
		slices.Sort(ids)
		pages := "game pages"
		if len(ids) == 1 {
			pages = "game page"
		}
		return fmt.Errorf("%s: no records or confirmed coverage gaps; %d %s redirected to /games (%s)", source.Feed(), len(ids), pages, strings.Join(ids, ", "))
	}
	return exporters.BuildAndWrite(ctx, e.OutputPath, e.Format, e.S3Config, records, e.ParquetOptions...)
}

func (e *NBAExtractor) scrapeAdvancedBoxScore(ctx context.Context, period nba.Period) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreAdvancedScraper(
		nba.WithBoxScoreAdvancedPeriod(period),
		nba.WithBoxScoreAdvancedTimeout(e.Timeout),
	)
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapeTraditionalBoxScore(ctx context.Context, period nba.Period) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreTraditionalScraper(
		nba.WithBoxScoreTraditionalPeriod(period),
		nba.WithBoxScoreTraditionalTimeout(e.Timeout),
	)
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapeScoringBoxScore(ctx context.Context, period nba.Period) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreScoringScraper(
		nba.WithBoxScoreScoringPeriod(period),
		nba.WithBoxScoreScoringTimeout(e.Timeout),
	)
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapeUsageBoxScore(ctx context.Context, period nba.Period) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreUsageScraper(
		nba.WithBoxScoreUsagePeriod(period),
		nba.WithBoxScoreUsageTimeout(e.Timeout),
	)
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapeMiscBoxScore(ctx context.Context, period nba.Period) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreMiscScraper(
		nba.WithBoxScoreMiscPeriod(period),
		nba.WithBoxScoreMiscTimeout(e.Timeout),
	)
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapeFourFactorsBoxScore(ctx context.Context, period nba.Period) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreFourFactorsScraper(
		nba.WithBoxScoreFourFactorsPeriod(period),
		nba.WithBoxScoreFourFactorsTimeout(e.Timeout),
	)
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapeHustleBoxScore(ctx context.Context) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreHustleScraper(nba.WithBoxScoreHustleTimeout(e.Timeout))
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapeMatchupsBoxScore(ctx context.Context) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreMatchupsScraper(nba.WithBoxScoreMatchupsTimeout(e.Timeout))
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapeDefenseBoxScore(ctx context.Context) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreDefenseScraper(nba.WithBoxScoreDefenseTimeout(e.Timeout))
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapeTrackingBoxScore(ctx context.Context) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewBoxScoreTrackingScraper(nba.WithBoxScoreTrackingTimeout(e.Timeout))
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) scrapePlayByPlay(ctx context.Context) error {
	matchups, err := e.retrieveMatchup()
	if err != nil {
		return err
	}
	scraper := nba.NewPlayByPlayScraper(nba.WithPlayByPlayTimeout(e.Timeout))
	scraper.FetchAttempts = e.FetchAttempts
	scraper.FetchRetryBackoff = e.FetchRetryBackoff
	return writeNBAEventData(ctx, e, matchups, scraper)
}

func (e *NBAExtractor) injuriesScraper() *nba.InjuriesScraper {
	s := nba.NewInjuriesScraper(nba.WithInjuriesTimeout(e.Timeout), nba.WithInjuriesDate(e.Date), nba.WithInjuriesEndDate(e.EndDate))
	s.Latest = e.Latest
	s.FetchAttempts = e.FetchAttempts
	s.FetchRetryBackoff = e.FetchRetryBackoff
	return s
}
