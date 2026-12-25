package nba

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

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

// matchups returns the games in the matchup feed for one date.
func (s *InjuriesScraper) matchups(day string) ([]model.Matchup, error) {
	ms := NewMatchupScraper(WithMatchupDate(day))
	ms.Scraper = s.Scraper
	ms.Init()
	defer ms.Close()
	result := ms.Scrape()
	if result.Error != nil {
		return nil, fmt.Errorf("NBA schedule for %s: %w", day, result.Error)
	}
	return result.Output, nil
}

// An incomplete schedule must fail. Otherwise a scheduled game would look
// postponed and its rows would be dropped.
func (s *InjuriesScraper) schedule(day string) (schedule, error) {
	matchups, err := s.matchups(day)
	if err != nil {
		return nil, err
	}
	games := schedule{}
	for _, m := range matchups {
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

// checkNoReports returns an error if games were scheduled in a range without
// any reports. The archive cannot tell unpublished reports from missing ones.
// Reports also cover the next day's games. Summer League, preseason and
// All-Star games do not always have reports, so they do not count.
func (s *InjuriesScraper) checkNoReports(start, end time.Time) error {
	for d := start; !d.After(end.AddDate(0, 0, 1)); d = d.AddDate(0, 0, 1) {
		day := d.Format(time.DateOnly)
		games, err := s.matchups(day)
		if err != nil {
			return fmt.Errorf("no accessible NBA injury reports for requested dates: %w", err)
		}
		for _, m := range games {
			if m.LeagueID == "00" && m.SeasonType != "Preseason" && m.SeasonType != "All-Star" {
				return fmt.Errorf("no accessible NBA injury reports for requested dates, but games were scheduled on %s (archive returned HTTP 403 or 404)", day)
			}
		}
	}
	slog.Warn("No NBA injury reports or games for requested dates", "start", start.Format(time.DateOnly), "end", end.Format(time.DateOnly))
	return nil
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
		if err := matchInjury(&a, m); err != nil {
			return nil, err
		}
		matched = append(matched, a)
	}
	return matched, nil
}

// matchInjury copies the game's identifiers to a report row. Every row needs
// them, so an incomplete game or an unrecognized team is an error.
func matchInjury(a *model.Injury, m model.Matchup) error {
	var missing string
	switch {
	case m.SeasonYear == "":
		missing = "season year"
	case m.SeasonType == "":
		missing = "season type"
	case m.HomeTeamID <= 0:
		missing = "home team ID"
	case m.AwayTeamID <= 0:
		missing = "away team ID"
	}
	if missing != "" {
		return fmt.Errorf("NBA schedule for %s: missing %s for %s", a.GameDate, missing, a.Matchup)
	}
	switch {
	case m.HomeTeam != "" && strings.HasSuffix(a.Team, m.HomeTeam):
		a.TeamID = m.HomeTeamID
	case m.AwayTeam != "" && strings.HasSuffix(a.Team, m.AwayTeam):
		a.TeamID = m.AwayTeamID
	default:
		return fmt.Errorf("NBA injury report team %q does not match %s on %s", a.Team, a.Matchup, a.GameDate)
	}
	a.EventID = m.EventID
	a.EventTime = m.EventTime
	a.EventTimeParquet = m.EventTimeParquet
	a.SeasonYear = m.SeasonYear
	a.SeasonType = m.SeasonType
	a.HomeTeamID = m.HomeTeamID
	a.AwayTeamID = m.AwayTeamID
	return nil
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
