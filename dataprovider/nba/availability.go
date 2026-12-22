package nba

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/jsonresponse"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/tidwall/gjson"
)

type boxScoreCacheKey struct {
	GameID, Resource string
	RangePeriod      json.RawMessage // Only overtime requests require a serialized range.
}

func decodeCacheKey(props gjson.Result) (*boxScoreCacheKey, error) {
	raw := props.Get("boxscoreParams.initialBoxscoreCacheKey")
	if !raw.Exists() {
		return nil, nil
	}
	var key boxScoreCacheKey
	err := json.Unmarshal([]byte(raw.Str), &key)
	return &key, err
}

// NBA.com returned empty matchup and defense feeds through 2016-17 and
// populated both in 2017-18. Only trust well-formed seasons for this inference.
func beforeMatchupCoverage(season string) bool {
	if len(season) != 7 || season[4] != '-' {
		return false
	}
	year, err := strconv.Atoi(season[:4])
	return err == nil && year >= 1946 && year < 2017 && season[5:] == fmt.Sprintf("%02d", (year+1)%100)
}

func numericZero(v gjson.Result) bool { return v.Type == gjson.Number && v.Num == 0 }

func validateCoverage(game, props gjson.Result, m model.Matchup, kind BoxScoreType, dest any) error {
	id := game.Get("gameId").Str
	if m.EventID != "" && id != m.EventID {
		return fmt.Errorf("%w: game ID %q, expected %q", ErrBoxScoreStatsMissing, id, m.EventID)
	}
	key, err := decodeCacheKey(props)
	if err != nil || (key != nil && (key.GameID != id || key.Resource != kind.Type())) {
		return fmt.Errorf("%w: inconsistent game ID or %s resource", ErrBoxScoreStatsMissing, kind.Type())
	}
	err = validateStats(game, kind, m.SeasonYear)
	if !errors.Is(err, ErrBoxScoreStatsUnavailable) {
		return err
	}
	// A skip bypasses normal decoding. Verify the response would decode before omitting it.
	if m.EventID == "" || key == nil || !gjson.Valid(props.Raw) {
		return fmt.Errorf("%w: cannot verify game and resource for coverage gap", ErrBoxScoreStatsMissing)
	}
	if decodeErr := json.Unmarshal([]byte(game.Raw), dest); decodeErr != nil {
		return fmt.Errorf("invalid NBA game: %w", decodeErr)
	}
	return err
}

type teamEvidence struct {
	stats, placeholder, real bool
}

func inspectTeam(players gjson.Result, kind BoxScoreType) (teamEvidence, error) {
	var team teamEvidence
	var err error
	players.ForEach(func(_, player gjson.Result) bool {
		var available bool
		available, err = playerHasStats(player, kind)
		// NBA.com can fill missing rosters with zero-ID rows and zeroed
		// statistics. Counting those rows would export fictitious players.
		if numericZero(player.Get("personId")) {
			team.placeholder = true
		} else {
			team.real = true
			team.stats = team.stats || available
		}
		return err == nil
	})
	return team, err
}

func validateStats(game gjson.Result, kind BoxScoreType, season string) error {
	var teams [2]teamEvidence
	for i, name := range []string{"homeTeam", "awayTeam"} {
		players := game.Get(name + ".players")
		if !players.IsArray() {
			return fmt.Errorf("missing or invalid NBA %s.players", name)
		}
		team, err := inspectTeam(players, kind)
		if err != nil {
			return fmt.Errorf("invalid NBA %s player statistics: %w", name, err)
		}
		teams[i] = team
	}
	return classifyCoverage(game, kind, season, teams[0], teams[1])
}

func classifyCoverage(game gjson.Result, kind BoxScoreType, season string, home, away teamEvidence) error {
	if (home.placeholder || away.placeholder) && (home.real || away.real) {
		return fmt.Errorf("%w: mixed placeholder and real players", ErrBoxScoreStatsMissing)
	}
	if !home.stats || !away.stats {
		if !gjson.Valid(game.Raw) {
			return errors.New("malformed NBA game JSON")
		}
		if home.stats {
			return fmt.Errorf("%w: no requested statistics for awayTeam", ErrBoxScoreStatsMissing)
		}
		if away.stats {
			return fmt.Errorf("%w: no requested statistics for homeTeam", ErrBoxScoreStatsMissing)
		}
	}

	// At this point both teams agree. Tracking and hustle flags describe
	// their own feeds, while real matchup or defense stats override ptAvailable.
	hasStats := home.stats && away.stats
	switch kind {
	case Tracking:
		if numericZero(game.Get("ptAvailable")) {
			return flaggedCoverage("ptAvailable=0", hasStats)
		}
	case Hustle:
		if numericZero(game.Get("hustleStatus")) {
			return flaggedCoverage("hustleStatus=0", hasStats)
		}
	case Matchups, Defense:
		if !hasStats {
			if numericZero(game.Get("ptAvailable")) {
				return flaggedCoverage("ptAvailable=0", hasStats)
			}
			if beforeMatchupCoverage(season) {
				return flaggedCoverage("season "+season+" predates observed 2017-18 coverage", hasStats)
			}
		}
	}
	if !hasStats {
		return fmt.Errorf("%w: no requested statistics for homeTeam, awayTeam", ErrBoxScoreStatsMissing)
	}
	return nil
}

func flaggedCoverage(reason string, hasStats bool) error {
	if hasStats {
		return fmt.Errorf("%w: player statistics contradict %s", ErrBoxScoreStatsMissing, reason)
	}
	return fmt.Errorf("%w: %s and neither team has requested statistics", ErrBoxScoreStatsUnavailable, reason)
}

// playerHasStats checks direct player statistics or statistics nested under matchups.
func playerHasStats(player gjson.Result, kind BoxScoreType) (bool, error) {
	if !player.IsObject() {
		return false, errors.New("expected player object")
	}
	if kind != Matchups {
		return hasValues(player.Get("statistics"), kind)
	}
	stats := player.Get("matchups")
	if stats.Type == gjson.Null {
		return false, nil
	}
	if !stats.IsArray() {
		return false, errors.New("expected matchup array")
	}
	var found bool
	var err error
	stats.ForEach(func(_, pair gjson.Result) bool {
		if !pair.IsObject() {
			err = errors.New("expected matchup object")
			return false
		}
		if numericZero(pair.Get("personId")) {
			err = fmt.Errorf("%w: placeholder matchup opponent", ErrBoxScoreStatsMissing)
			return false
		}
		var available bool
		available, err = hasValues(pair.Get("statistics"), kind)
		found = found || available
		return err == nil
	})
	return found, err
}

// hasValues reports whether any statistic is set. Only tracking requires a nonzero feed-specific value.
func hasValues(stats gjson.Result, kind BoxScoreType) (bool, error) {
	if stats.Type == gjson.Null {
		return false, nil
	}
	if !stats.IsObject() {
		return false, errors.New("expected statistics object")
	}
	found := false
	stats.ForEach(func(key, value gjson.Result) bool {
		found = statFields[kind][key.Str] && value.Type != gjson.Null && (value.Type != gjson.String || value.Str != "")
		if kind == Tracking {
			found = found && trackingMetric(key.Str, value)
		}
		return !found
	})
	return found, nil
}

// Assists and shooting percentage can come from the traditional box score
// even when NBA.com zero-fills every tracking-specific metric.
func trackingMetric(name string, value gjson.Result) bool {
	switch name {
	case "assists", "fieldGoalPercentage":
		return false
	}
	return value.Type == gjson.Number && value.Num != 0
}

// Use the same JSON fields as the decoder. A new statistic in a response
// model is automatically eligible without a separate list of example fields.
var statFields = map[BoxScoreType]map[string]bool{
	Traditional: playerStatFields(jsonresponse.BoxScoreTraditionalStats{}.Players),
	Advanced:    playerStatFields(jsonresponse.BoxScoreAdvancedStats{}.Players),
	Misc:        playerStatFields(jsonresponse.BoxScoreMiscStats{}.Players),
	Scoring:     playerStatFields(jsonresponse.BoxScoreScoringStats{}.Players),
	Usage:       playerStatFields(jsonresponse.BoxScoreUsageStats{}.Players),
	FourFactors: playerStatFields(jsonresponse.BoxScoreFourFactorsStats{}.Players),
	Tracking:    playerStatFields(jsonresponse.BoxScoreTrackingStats{}.Players),
	Hustle:      playerStatFields(jsonresponse.BoxScoreHustleStats{}.Players),
	Defense:     playerStatFields(jsonresponse.BoxScoreDefenseStats{}.Players),
	Matchups:    playerStatFields(jsonresponse.BoxScoreMatchupsStats{}.Players),
	Live:        playerStatFields(jsonresponse.BoxScoreLiveStats{}.Players),
}

func playerStatFields[T any](_ []T) map[string]bool {
	player := reflect.TypeFor[T]()
	if pairs, ok := player.FieldByName("Matchups"); ok {
		player = pairs.Type.Elem()
	}
	stats, ok := player.FieldByName("Statistics")
	if !ok {
		return nil
	}
	fields := make(map[string]bool, stats.Type.NumField())
	for i := range stats.Type.NumField() {
		name, _, _ := strings.Cut(stats.Type.Field(i).Tag.Get("json"), ",")
		// Playing time alone is shared across box scores.
		if name != "" && name != "-" && name != "minutes" && name != "minutesCalculated" {
			fields[name] = true
		}
	}
	return fields
}
