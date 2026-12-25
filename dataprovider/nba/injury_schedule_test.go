//go:build unit

package nba

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
)

func scheduleCard(id, away, home, tipoff string) string {
	return fmt.Sprintf(`{"cardData":{"gameId":%q,"gameTimeUtc":%q,"seasonYear":"2023-24","seasonType":"Regular Season","awayTeam":{"teamId":1,"teamName":"Warriors","teamTricode":%q},"homeTeam":{"teamId":2,"teamName":"Jazz","teamTricode":%q}}}`, id, tipoff, away, home)
}

func schedulePage(cards ...string) []byte {
	return fmt.Appendf(nil, `<script id="__NEXT_DATA__" type="application/json">{"buildId":"test","props":{"pageProps":{"gameCardFeed":{"modules":[{"cards":[%s]}]}}}}</script>`, strings.Join(cards, ","))
}

func scheduledGames(t *testing.T, respond func(*http.Request) (int, []byte)) *injuryGames {
	t.Helper()
	isolatedSite(t)
	s := NewInjuriesScraper()
	s.FetchAttempts = 1
	s.Init()
	t.Cleanup(s.Close)
	s.client.Transport = injuryTransport(respond)
	return newInjuryGames(s)
}

func TestInjuryGameMatch(t *testing.T) {
	const tipoff = "2024-01-18T02:00:00Z"
	calls := 0
	games := scheduledGames(t, func(*http.Request) (int, []byte) {
		calls++
		return 200, bytes.Replace(schedulePage(scheduleCard("0022300570", "GSW", "DAL", tipoff)), []byte("Jazz"), []byte("Mavericks"), 1)
	})
	rows := []model.Injury{
		{GameDate: "2024-01-17", Matchup: "GSW@DAL", Team: "Golden State Warriors", PlayerName: "Joe Smith"},
		{GameDate: "2024-01-17", Matchup: "GSW@DAL", Team: "Dallas Mavericks", PlayerName: "Joe Smith"},
		{GameDate: "2024-01-17", Matchup: "GSW@UTA", Team: "Utah Jazz", PlayerName: "Postponed One"},
		{GameDate: "2024-01-17", Matchup: "GSW@UTA", Team: "Utah Jazz", PlayerName: "Postponed Two"},
	}
	for range 2 {
		got, err := games.match(rows)
		require.NoError(t, err)
		require.Len(t, got, 2)
		for i, teamID := range []int64{1, 2} {
			require.Equal(t, "0022300570", got[i].EventID)
			require.Equal(t, "2023-24", got[i].SeasonYear)
			require.Equal(t, "Regular Season", got[i].SeasonType)
			require.EqualValues(t, 1, got[i].AwayTeamID)
			require.EqualValues(t, 2, got[i].HomeTeamID)
			require.Equal(t, teamID, got[i].TeamID)
		}
		require.Equal(t, tipoff, got[0].EventTime.Format(time.RFC3339))
		require.Equal(t, got[0].EventTime.UnixMilli(), got[0].EventTimeParquet)
	}
	require.Equal(t, 1, calls)
	require.Equal(t, map[string]int{"2024-01-17 GSW@UTA": 4}, games.skipped)
	require.Empty(t, rows[0].EventID)
}

func TestInjuryScheduleErrors(t *testing.T) {
	const tipoff = "2024-01-18T02:00:00Z"
	game := scheduleCard("0022300570", "GSW", "UTA", tipoff)
	for name, tc := range map[string]struct {
		status int
		body   []byte
		want   string
	}{
		"unavailable":      {403, nil, "403"},
		"unreadable game":  {200, schedulePage(game, scheduleCard("0022300571", "LAL", "DAL", "invalid")), "NBA game 0022300571"},
		"duplicate game":   {200, schedulePage(game, game), "duplicate game GSW@UTA"},
		"missing event ID": {200, schedulePage(scheduleCard("", "GSW", "UTA", tipoff)), "missing event ID"},
	} {
		t.Run(name, func(t *testing.T) {
			games := scheduledGames(t, func(*http.Request) (int, []byte) { return tc.status, tc.body })
			_, err := games.match([]model.Injury{{GameDate: "2024-01-17", Matchup: "GSW@UTA"}})
			require.ErrorContains(t, err, "NBA schedule for 2024-01-17")
			require.ErrorContains(t, err, tc.want)
			require.Empty(t, games.skipped)
		})
	}
}

func TestInjuryMatchErrors(t *testing.T) {
	valid := model.Matchup{SeasonYear: "2023-24", SeasonType: "Regular Season", AwayTeamID: 1, AwayTeam: "Warriors", HomeTeamID: 2, HomeTeam: "Jazz"}
	for want, change := range map[string]func(*model.Matchup, *model.Injury){
		"missing season year":  func(m *model.Matchup, _ *model.Injury) { m.SeasonYear = "" },
		"missing season type":  func(m *model.Matchup, _ *model.Injury) { m.SeasonType = "" },
		"missing home team ID": func(m *model.Matchup, _ *model.Injury) { m.HomeTeamID = 0 },
		"missing away team ID": func(m *model.Matchup, _ *model.Injury) { m.AwayTeamID = 0 },
		`team "Chicago Bulls"`: func(_ *model.Matchup, a *model.Injury) { a.Team = "Chicago Bulls" },
	} {
		m, a := valid, model.Injury{GameDate: "2024-01-17", Matchup: "GSW@UTA", Team: "Utah Jazz"}
		change(&m, &a)
		games := newInjuryGames(NewInjuriesScraper())
		games.schedules[a.GameDate] = schedule{a.Matchup: m}
		_, err := games.match([]model.Injury{a})
		require.ErrorContains(t, err, want)
		require.ErrorContains(t, err, "GSW@UTA")
		require.ErrorContains(t, err, "2024-01-17")
	}
}

func TestInjuryCollisions(t *testing.T) {
	var logs strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	rows := []model.Injury{
		{EventID: "1", Team: "Utah Jazz", PlayerName: "Joe Smith"},
		{EventID: "1", Team: "Golden State Warriors", PlayerName: "Joe Smith"},
		{EventID: "1", Team: "Utah Jazz", PlayerName: "Joe Smith", ReportTimestampParquet: 1},
	}
	warnInjuryCollisions(rows)
	require.Empty(t, logs.String())
	warnInjuryCollisions(append(rows, rows[0]))
	require.Equal(t, 1, strings.Count(logs.String(), "key collision"))
}
