//go:build integration

package nba

import (
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/lightning-dabbler/sportscrape/scraper"
	"github.com/stretchr/testify/require"
)

func TestOvertimeBoxScores(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test")
	}
	advanced := NewBoxScoreAdvancedScraper(WithBoxScoreAdvancedPeriod(AllOT), WithBoxScoreAdvancedTimeout(30*time.Second))
	advanced.FetchRetryBackoff = 3 * time.Second
	checkOvertime(t, advanced, func(row model.BoxScoreAdvanced) float32 { return row.Minutes })
	traditional := NewBoxScoreTraditionalScraper(WithBoxScoreTraditionalPeriod(AllOT), WithBoxScoreTraditionalTimeout(30*time.Second))
	traditional.FetchRetryBackoff = 3 * time.Second
	checkOvertime(t, traditional, func(row model.BoxScoreTraditional) float32 { return row.Minutes })
	misc := NewBoxScoreMiscScraper(WithBoxScoreMiscPeriod(AllOT), WithBoxScoreMiscTimeout(30*time.Second))
	misc.FetchRetryBackoff = 3 * time.Second
	checkOvertime(t, misc, func(row model.BoxScoreMisc) float32 { return row.Minutes })
	usage := NewBoxScoreUsageScraper(WithBoxScoreUsagePeriod(AllOT), WithBoxScoreUsageTimeout(30*time.Second))
	usage.FetchRetryBackoff = 3 * time.Second
	checkOvertime(t, usage, func(row model.BoxScoreUsage) float32 { return row.Minutes })
	scoring := NewBoxScoreScoringScraper(WithBoxScoreScoringPeriod(AllOT), WithBoxScoreScoringTimeout(30*time.Second))
	scoring.FetchRetryBackoff = 3 * time.Second
	checkOvertime(t, scoring, func(row model.BoxScoreScoring) float32 { return row.Minutes })
	fourFactors := NewBoxScoreFourFactorsScraper(WithBoxScoreFourFactorsPeriod(AllOT), WithBoxScoreFourFactorsTimeout(30*time.Second))
	fourFactors.FetchRetryBackoff = 3 * time.Second
	checkOvertime(t, fourFactors, func(row model.BoxScoreFourFactors) float32 { return row.Minutes })
}

func checkOvertime[T any](t *testing.T, s scraper.EventDataScraper[model.Matchup, T], minutes func(T) float32) {
	s.Init()
	defer s.Close()
	for _, tc := range []struct {
		slug, id, status, period string
		limit                    float32
	}{
		{"den-vs-gsw", "0021900617", "Final/OT", "OT1", 5},
		{"lal-vs-gsw", "0022300650", "Final/OT2", "AllOT", 10},
		{"sac-vs-lal", "0022100291", "Final/OT3", "AllOT", 15},
	} {
		t.Run(string(s.Feed())+"/"+tc.slug, func(t *testing.T) {
			out := s.Scrape(model.Matchup{EventID: tc.id, EventStatus: 3, EventStatusText: tc.status, ShareURL: "https://www.nba.com/game/" + tc.slug + "-" + tc.id})
			require.NoError(t, out.Error)
			require.Contains(t, out.Context.URL, "period="+tc.period+"&")
			require.NotEmpty(t, out.Output)
			var longest float32
			for _, row := range out.Output {
				longest = max(longest, minutes(row))
			}
			require.Positive(t, longest)
			require.LessOrEqual(t, longest, tc.limit)
		})
	}
}
