//go:build unit

package runner

import (
	"errors"
	"fmt"
	"testing"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/internal/mocks/scraper"
	"github.com/stretchr/testify/assert"
)

func TestMatchupRunner(t *testing.T) {
	mockscraper := scraper.NewMockMatchupScraper[any](t)
	dummyoutput := sportscrape.MatchupOutput[any]{
		Context: sportscrape.MatchupContext{},
	}
	mockscraper.EXPECT().Init().Return()
	mockscraper.EXPECT().Scrape().Return(dummyoutput).Once()
	mockscraper.EXPECT().Feed().Return(sportscrape.DummyFeed)
	mockscraper.EXPECT().Provider().Return(sportscrape.DummyProvider).Once()
	mockscraper.EXPECT().Close().Once()
	matchuprunner := NewMatchupRunner(
		MatchupRunnerConfig[any]{Scraper: mockscraper},
	)
	matchups, err := matchuprunner.Run()
	assert.NoError(t, err)
	assert.Nil(t, matchups)
}

func TestEventDataRunner(t *testing.T) {
	type fakeMatchup struct{}
	type fakeEvent struct{}
	mockscraper := scraper.NewMockEventDataScraper[fakeMatchup, fakeEvent](t)
	dummyoutput := sportscrape.EventDataOutput[fakeEvent]{
		Context: sportscrape.EventDataContext{},
	}
	mockscraper.EXPECT().Init().Return()
	mockscraper.EXPECT().Scrape(fakeMatchup{}).Return(dummyoutput).Once()
	mockscraper.EXPECT().Feed().Return(sportscrape.DummyFeed).Times(3)
	mockscraper.EXPECT().Provider().Return(sportscrape.DummyProvider).Once()
	mockscraper.EXPECT().Close().Once()
	eventDataRunner := NewEventDataRunner(
		EventDataRunnerConfig[fakeMatchup, fakeEvent]{
			Concurrency: 1,
			Scraper:     mockscraper,
		},
	)
	data, err := eventDataRunner.Run([]fakeMatchup{{}})
	assert.NoError(t, err)
	assert.Empty(t, data)
}

// TestSkipErrors checks that fatal causes and skips leaving no records still fail the run.
func TestSkipErrors(t *testing.T) {
	missing, unavailable, fatal := errors.New("missing"), errors.New("unavailable"), errors.New("fatal")
	targets := []error{nil, missing, unavailable}
	wrap := func(err error) error { return fmt.Errorf("game: %w", err) }
	for _, tc := range []struct {
		name    string
		skip    []error
		cause   error
		rows    []int
		wantErr error
	}{
		{"strict", nil, missing, []int{1}, missing},
		{"empty", []error{}, missing, []int{1}, missing},
		{"wrapped", targets, wrap(wrap(unavailable)), []int{1}, nil},
		{"joined", targets, wrap(errors.Join(missing, wrap(unavailable))), []int{1}, nil},
		{"mixed", targets, wrap(errors.Join(missing, wrap(errors.Join(fatal, unavailable)))), []int{1}, fatal},
		{"no records", targets, missing, nil, missing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := scraper.NewMockEventDataScraper[int, int](t)
			m.EXPECT().Init().Once()
			m.EXPECT().Close().Once()
			m.EXPECT().Provider().Return(sportscrape.DummyProvider)
			m.EXPECT().Feed().Return(sportscrape.DummyFeed)
			m.EXPECT().Scrape(1).Return(sportscrape.EventDataOutput[int]{Output: tc.rows}).Once()
			m.EXPECT().Scrape(2).Return(sportscrape.EventDataOutput[int]{Error: tc.cause, Output: []int{2}}).Once()
			r := NewEventDataRunner(EventDataRunnerConfig[int, int]{Concurrency: 2, Scraper: m, SkipErrors: tc.skip})
			rows, err := r.Run([]int{1, 2})
			if tc.wantErr != nil {
				assert.ErrorIs(t, err, tc.wantErr)
				assert.Nil(t, rows)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.rows, rows)
			}
		})
	}
}
