package runner

import (
	"errors"
	"fmt"
	"log"
	"log/slog"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/scraper"
)

// EventDataRunnerConfig

type EventDataRunnerConfig[M, E any] struct {
	// SkipErrors allows an event to be omitted when every cause matches a
	// configured error. If skips leave no records, Run still returns an error.
	SkipErrors  []error
	Concurrency int
	Scraper     scraper.EventDataScraper[M, E]
	// KeepAlive, when true, skips calling Close() after Run() — the caller is
	// responsible for closing the scraper. Default false = runner closes automatically.
	KeepAlive bool
}

func NewEventDataRunner[M, E any](config EventDataRunnerConfig[M, E]) *EventDataRunner[M, E] {
	if config.Concurrency <= 0 {
		config.Concurrency = 1
	}
	r := &EventDataRunner[M, E]{
		Concurrency: config.Concurrency,
		SkipErrors:  slices.Clone(config.SkipErrors),
		Scraper:     config.Scraper,
		KeepAlive:   config.KeepAlive,
	}
	return r
}

type EventDataRunner[M, E any] struct {
	// SkipErrors allows an event to be omitted when every cause matches a
	// configured error. If skips leave no records, Run still returns an error.
	SkipErrors  []error
	Concurrency int
	Scraper     scraper.EventDataScraper[M, E]
	KeepAlive   bool
}

// Deprecated is a deprecation check for the feed/provider
func (t *EventDataRunner[M, E]) Deprecated() bool {
	provider := t.Scraper.Provider()
	feed := t.Scraper.Feed()
	if provider.Deprecated() {
		return true
	}
	return feed.Deprecated()
}

// shouldSkip requires every cause of a wrapped or joined error to match a configured target.
func shouldSkip(err error, targets []error) bool {
	if len(targets) == 0 || err == nil {
		return false
	}
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		if joined, ok := cause.(interface{ Unwrap() []error }); ok {
			children := joined.Unwrap()
			for _, child := range children {
				if !shouldSkip(child, targets) {
					return false
				}
			}
			return len(children) > 0
		}
	}
	return slices.ContainsFunc(targets, func(target error) bool { return target != nil && errors.Is(err, target) })
}

func (t *EventDataRunner[M, E]) Run(matchups []M) ([]E, error) {
	if t.Deprecated() {
		return nil, t.Scraper.Feed().Deprecation()
	}
	t.Scraper.Init()
	if !t.KeepAlive {
		defer t.Scraper.Close()
	}
	start := time.Now().UTC()
	concurrency := t.Concurrency
	if concurrency <= 0 {
		concurrency = runtime.NumCPU()
	}

	var wg sync.WaitGroup
	workerMatchups := make(chan M, concurrency)
	eventData := make(chan sportscrape.EventDataOutput[E], len(matchups))

	// Start worker goroutines
	for i := 0; i < cap(workerMatchups); i++ {
		go t.Worker(&wg, workerMatchups, eventData)
	}

	// Send matchups to workers
	matchupsCount := len(matchups)
	log.Printf("Processing %d matchup(s)", matchupsCount)
	for _, matchup := range matchups {
		wg.Add(1)
		workerMatchups <- matchup
	}

	wg.Wait()
	close(workerMatchups)
	close(eventData)

	// Collect results
	var errCnt, skipped, successful int
	var output []E
	var outputErr, skippedErr error
	for ow := range eventData {
		if ow.Error != nil {
			eventErr := fmt.Errorf("issue Scraping %v (%s vs %s) at url: '%s': %w", ow.Context.EventID, ow.Context.AwayTeam, ow.Context.HomeTeam, ow.Context.URL, ow.Error)
			if shouldSkip(ow.Error, t.SkipErrors) {
				skipped++
				skippedErr = errors.Join(skippedErr, eventErr)
				slog.Warn("Skipping event", "feed", t.Scraper.Feed(), "event_id", ow.Context.EventID, "away", ow.Context.AwayTeam, "home", ow.Context.HomeTeam, "url", ow.Context.URL, "error", ow.Error)
				continue
			}
			errCnt++
			outputErr = errors.Join(outputErr, eventErr)
			continue
		} else {
			log.Printf("%v (%s vs %s) scraped for %v record(s) for %s at url: %s\n", ow.Context.EventID, ow.Context.AwayTeam, ow.Context.HomeTeam, len(ow.Output), t.Scraper.Feed(), ow.Context.URL)
		}
		if len(ow.Output) > 0 {
			successful++
		}
		output = append(output, ow.Output...)
	}
	outputCount := len(output)
	if len(t.SkipErrors) > 0 {
		slog.Info("Event results", "feed", t.Scraper.Feed(), "successful", successful, "empty", matchupsCount-successful-skipped-errCnt, "skipped", skipped, "failed", errCnt)
	}
	if skipped > 0 && outputCount == 0 {
		return nil, errors.Join(outputErr, fmt.Errorf("no records after skipping %d events: %w", skipped, skippedErr))
	}
	if errCnt != 0 {
		log.Printf("error: %d/%d events errored out\n", errCnt, matchupsCount)
		return nil, outputErr
	}
	diff := time.Now().UTC().Sub(start)
	log.Printf("Scraping of %s with %d record(s) completed in %s\n", t.Scraper.Feed(), outputCount, diff)

	return output, nil
}

func (t *EventDataRunner[M, E]) Worker(wg *sync.WaitGroup, workerMatchups <-chan M, eventData chan<- sportscrape.EventDataOutput[E]) {
	for matchup := range workerMatchups {
		ow := t.Scraper.Scrape(matchup)
		eventData <- ow
		wg.Done()
	}
}

// MatchupRunnerConfig
type MatchupRunnerConfig[M any] struct {
	Scraper scraper.MatchupScraper[M]
	// KeepAlive, when true, skips calling Close() after Run() — the caller is
	// responsible for closing the scraper. Default false = runner closes automatically.
	KeepAlive bool
}

// NewMatchupRunner Instantiates a new MatchupRunner
func NewMatchupRunner[M any](config MatchupRunnerConfig[M]) *MatchupRunner[M] {
	r := &MatchupRunner[M]{
		Scraper:   config.Scraper,
		KeepAlive: config.KeepAlive,
	}
	return r
}

// MatchupRunner is a general matchup runner for scraping NBA, MLB, NCAAB, etc. matchup data.
type MatchupRunner[M any] struct {
	// Scraper
	Scraper   scraper.MatchupScraper[M]
	KeepAlive bool
}

// Deprecated is a deprecation check for the feed/provider
func (r *MatchupRunner[M]) Deprecated() bool {
	provider := r.Scraper.Provider()
	feed := r.Scraper.Feed()
	if provider.Deprecated() {
		return true
	}
	return feed.Deprecated()
}

// Run gets all matchups
func (r *MatchupRunner[M]) Run() ([]M, error) {
	if r.Deprecated() {
		return nil, r.Scraper.Feed().Deprecation()
	}
	r.Scraper.Init()
	if !r.KeepAlive {
		defer r.Scraper.Close()
	}
	start := time.Now().UTC()
	ou := r.Scraper.Scrape()
	if ou.Context.Errors != 0 {
		log.Printf("error: %d event(s) errored out\n", ou.Context.Errors)
	}
	if ou.Error != nil {
		return nil, ou.Error
	}
	diff := time.Now().UTC().Sub(start)
	log.Printf("Scraping of %s with %d record(s) completed in %s\n", r.Scraper.Feed(), len(ou.Output), diff)
	if ou.Context.Skips != 0 {
		log.Printf("WARNING: %d event(s) skipped\n", ou.Context.Skips)
	}
	return ou.Output, nil
}
