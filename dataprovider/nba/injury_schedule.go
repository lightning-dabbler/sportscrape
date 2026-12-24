package nba

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
)

// schedule holds one date's games by matchup as printed in reports (AWY@HOM).
type schedule map[string]model.Matchup

// injuryGames matches report rows to the matchup feed. Repeated reports list
// the same games, so each date's schedule is only requested once.
type injuryGames struct {
	scraper   *InjuriesScraper
	schedules map[string]schedule
	// skipped counts the rows dropped for each unscheduled game.
	skipped map[string]int
}

func newInjuryGames(s *InjuriesScraper) *injuryGames {
	return &injuryGames{scraper: s, schedules: map[string]schedule{}, skipped: map[string]int{}}
}

// An incomplete schedule must fail. Otherwise a scheduled game would look
// postponed and its rows would be dropped.
func (s *InjuriesScraper) schedule(day string) (schedule, error) {
	ms := NewMatchupScraper(WithMatchupDate(day))
	ms.Scraper = s.Scraper
	ms.Init()
	defer ms.Close()
	result := ms.Scrape()
	err := result.Error
	if err == nil && result.Context.Errors > 0 {
		err = fmt.Errorf("%d unreadable game(s)", result.Context.Errors)
	}
	games := schedule{}
	for _, m := range result.Output {
		key := m.AwayTeamAbbreviation + "@" + m.HomeTeamAbbreviation
		if _, exists := games[key]; exists {
			err = errors.Join(err, fmt.Errorf("duplicate game %s", key))
		}
		if m.EventID == "" {
			err = errors.Join(err, fmt.Errorf("missing event ID for %s", key))
		}
		games[key] = m
	}
	if err != nil {
		return nil, fmt.Errorf("NBA schedule for %s: %w", day, err)
	}
	return games, nil
}

// match returns the rows of scheduled games. The matchup feed removes a
// postponed game from its original date, so that game's rows are dropped.
func (g *injuryGames) match(rows []model.Injury) ([]model.Injury, error) {
	matched := make([]model.Injury, 0, len(rows))
	for _, a := range rows {
		games, ok := g.schedules[a.GameDate]
		if !ok {
			var err error
			if games, err = g.scraper.schedule(a.GameDate); err != nil {
				return nil, err
			}
			g.schedules[a.GameDate] = games
		}
		m, ok := games[a.Matchup]
		if !ok {
			g.skipped[a.GameDate+" "+a.Matchup]++
			continue
		}
		matchInjury(&a, m)
		matched = append(matched, a)
	}
	return matched, nil
}

func matchInjury(a *model.Injury, m model.Matchup) {
	a.EventID = m.EventID
	a.EventTime = m.EventTime
	a.EventTimeParquet = m.EventTimeParquet
	a.SeasonType = optional(m.SeasonType)
	a.SeasonYear = optional(m.SeasonYear)
	if m.HomeTeamID > 0 {
		a.HomeTeamID = &m.HomeTeamID
	}
	if m.AwayTeamID > 0 {
		a.AwayTeamID = &m.AwayTeamID
	}
	switch {
	case m.HomeTeam != "" && strings.HasSuffix(a.Team, m.HomeTeam):
		a.TeamID = a.HomeTeamID
	case m.AwayTeam != "" && strings.HasSuffix(a.Team, m.AwayTeam):
		a.TeamID = a.AwayTeamID
	}
}

// A report cannot distinguish teammates who share a name. Keep both rows.
func warnInjuryCollisions(rows []model.Injury) {
	type key struct {
		event     string
		timestamp int64
		team      string
		name      string
	}
	seen := make(map[key]bool, len(rows))
	for _, a := range rows {
		k := key{a.EventID, a.ReportTimestampParquet, a.Team, a.PlayerName}
		if seen[k] {
			slog.Warn("NBA injury key collision", "event", a.EventID, "timestamp", a.ReportTimestamp, "team", a.Team, "name", a.PlayerName)
		}
		seen[k] = true
	}
}
