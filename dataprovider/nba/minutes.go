package nba

import (
	"log/slog"
	"regexp"
	"strconv"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/util"
)

type gameMinutes struct {
	eventID string
	feed    sportscrape.Feed
}

var numericMinutes = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// parse converts durations to minutes and warns on bare numbers or invalid input.
func (g gameMinutes) parse(playerID int64, field, raw string) float32 {
	if raw == "" {
		return 0
	}
	minutes, err := util.TransformMinutesPlayed(raw)
	reason := ""
	if err != nil {
		reason = "invalid duration"
		minutes = 0
		if numericMinutes.MatchString(raw) {
			if value, parseErr := strconv.ParseFloat(raw, 32); parseErr == nil {
				minutes = float32(value)
				reason = "interpreted numeric duration as minutes"
			}
		}
	}
	if reason != "" {
		slog.Warn("Nonstandard NBA box score duration", "event_id", g.eventID, "feed", g.feed, "player_id", playerID, "field", field, "raw_minutes", raw, "fallback_minutes", minutes, "reason", reason)
	}
	return minutes
}
