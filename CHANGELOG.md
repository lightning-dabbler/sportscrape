# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.17.1] - 2026-12-25
### Changed
- NBA `injuries` exports now succeed with no rows when the requested dates have no reports and no games, such as in the offseason. Summer League, preseason and All-Star games don't count. If games were scheduled on those dates or the day after, the export still fails, and the error names the game date (#198)
- NBA `injuries` exports now fail immediately when `--date` is in the future. An `--end-date` in the future stops at today, Eastern time (#198)
- NBA `injuries` debug logs now include each retrieved report, and missing reports no longer read like errors. If the NBA archive blocks requests, the error says so (#198)

### Fixed
- NBA `injuries` exports now read two more report layouts from late 2019 (November 15 to 19, and December 16 and 17) and All-Star break reports that repeat a "NOT YET SUBMITTED" notice. Previously, one such report failed the whole export (#197)
- NBA `injuries` exports skip the 3 PM report from 2019-11-13 with a warning and count it in the skipped total, because its PDF has cells in the wrong columns. The other reports from that date are now exported (#197)

## [1.17.0] - 2026-12-24
### Changed
- **Breaking for Go callers of the NBA `injuries` feed:** `SeasonYear`, `SeasonType`, `HomeTeamID`, `AwayTeamID`, `TeamID`, `CurrentStatus` and `RawReason` are now plain values instead of pointers. Their Parquet columns are now required. JSON output is unchanged (#193)

### Fixed
- NBA `injuries` exports now fail instead of writing a null `team_id` when a report's team name does not match either team in the game (#193)
- The NBA `matchup` and `matchup-periods` feeds now return an error when a game has an unreadable tipoff time. Previously they dropped every game for that date and reported success. Box score and play-by-play commands, which use the `matchup` feed, now fail as well instead of exporting nothing (#194)
- The WNBA `matchup` feed now returns an error when the schedule has an unreadable date or tipoff time. Previously it dropped every game and reported success. Other WNBA commands, which use the `matchup` feed, now fail as well instead of exporting nothing (#195)

## [1.16.0] - 2026-12-24
### Added
- NBA `injuries` feed for the official injury report PDFs. Use `--latest` for the newest report, or `--date` with an optional `--end-date` for every report published on those Eastern dates. The composite key is `(event_id, report_timestamp, team, player_name)`. Games are matched to the matchup feed, and rows for postponed games are skipped with a warning (#191)

## [1.15.0] - 2026-12-23
### Fixed
- NBA box score and play-by-play exports now warn and skip game pages that return a same-origin HTTP 303 redirect to `/games`. If any games redirect and the run yields neither records nor confirmed statistical coverage gaps, the CLI fails before export. Library callers can opt into skipping `nba.ErrGamePageUnavailable` through `SkipErrors` (#187)

## [1.14.1] - 2026-12-22
### Fixed
- **Reprocess older NBA period exports.** They may contain full-game totals when NBA.com only offered traditional full-game statistics. The CLI now warns and skips unsupported feeds and periods for verified traditional-only games. Library callers receive `ErrBoxScoreStatsUnavailable` without retries. Traditional full-game exports remain available (#185)
- Historical NBA box scores now verify the game, feed and period before export. Missing, malformed or mismatched cache keys trigger retries and fail the export if unresolved (#186)

## [1.14.0] - 2026-12-20
### Changed
- Library callers using `EventDataRunnerConfig.SkipErrors` with only `nba.ErrBoxScoreStatsMissing` will now receive an error for confirmed NBA coverage gaps. Use `nba.ErrBoxScoreStatsUnavailable` alone to match the CLI, or list both errors to skip unresolved missing statistics as well (#183)

### Fixed
- **Reprocess historical NBA tracking and hustle exports.** During coverage gaps, earlier versions could export zero-filled tracking metrics or hustle placeholder rows with player ID zero. Individual players can legitimately have zero tracking metrics, so filtering out all such rows can remove valid data (#183)
- NBA box score exports warn and skip confirmed coverage gaps. Library callers receive `ErrBoxScoreStatsUnavailable` immediately when both teams lack statistics and NBA.com marks tracking, matchups, defense or hustle unavailable. The observed start of matchup and defense coverage in 2017–18 also explains gaps in valid earlier seasons (#183)
- NBA tracking requires a nonzero tracking metric on each team. Minutes, assists and field goal percentage alone are insufficient. Zero-ID placeholders cannot establish player statistics. Mixed placeholders, contradictory tracking or hustle flags and unexplained missing data still trigger retries with a final HTML fallback and fail the export with `ErrBoxScoreStatsMissing` if unresolved (#183)

## [1.13.0] - 2026-12-19
### Fixed
- NBA overtime box scores now request OT1 for single overtime and AllOT for multiple overtimes. All six period-based feeds validate the returned game, feed and overtime range. Reprocess previous single-overtime exports because they may contain full-game statistics (#181)
- All NBA box score commands now fail the export when either team lacks the requested statistics after retries. Live box scores validate both teams while the game is in progress. Box score retries use exponential backoff with ±20% jitter and a 60-second cap unless the server specifies a retry delay (#181)

## [1.12.0] - 2026-12-18
### Added
- `EventDataRunnerConfig.SkipErrors` accepts a list of errors to skip. Every cause of a joined error must match. The default remains strict (#178)

### Fixed
- Historical NBA box score commands retry missing team statistics using the original page on the final retry. They log a warning for each unavailable game and omit it. If all games are skipped, the command succeeds without writing a file. HTTP and decoding errors still fail the export (#178)
- NBA box scores retain players with nonstandard minutes. Bare numeric strings retain their numeric value. Parsed durations have no upper limit. Unparseable durations become zero. Warnings identify the player and original value (#178)

## [1.11.0] - 2026-12-17
### Fixed
- ESPN UFC schedule discovery now reads the nested schedule object, restoring events that were silently omitted. Both UFC feeds use the pageContent JSON endpoint without Chromium.
- **Breaking for ESPN MMA library users** — set Timeout, Debug and NetworkHeaders directly on the scrapers. `NetworkHeaders` now uses `http.Header`. Customize a copy of `mma.NetworkHeaders.Clone()` with `Set` or `Add`. Remove BaseDocumentScraper, DocumentRetriever, FetchDoc and browser-related KeepAlive usage. Each runner manages its own scraper.

### Changed
- **Breaking for NBA and WNBA library users** — `NetworkHeaders` now uses `http.Header` instead of `network.Headers`. Clone the provider defaults with `NetworkHeaders.Clone()` and use `Set` or `Add` for overrides.
- WNBA box scores, matchup periods and play-by-play now use HTTP. NBA and WNBA share a private Next.js client with independent deployment state. Schedule date ranges and output schemas are unchanged.
- **Breaking for WNBA library users** — event scrapers no longer embed BaseDocumentScraper or expose DocumentRetriever, FetchDoc or wnba.Selector. Remove browser setup and use the existing timeout options. Configuration errors surface in scraper outputs.
- The NBA.com provider now retrieves Next.js data directly over HTTP without a browser. Each attempt shares one timeout across JSON retrieval and deployment discovery. Configuration errors surface through scraper outputs.
- **Breaking for NBA library users** — `nba.Scraper` no longer embeds `BaseDocumentScraper`. Remove `DocumentRetriever` assignments, browser setup and `KeepAlive` used to share a browser. Let each runner manage its scraper. The promoted `FetchDoc` method and `nba.Selector` are gone. Feed names, CLI commands and output schemas are unchanged.

## [1.10.1] - 2026-10-07
### Changed
- nfl injuries skips entries without a GSIS ID (`player_id`): they come from a duplicate person record that repeats the player's entry for the week, e.g. Brock Wright (DET) in 2021 REG week 18 and 2022 REG week 9 (#170)

### Documentation
- nfl injuries composite key is (season, season_type, week, team_id, player_id): a player traded during a week can be on both teams' reports, e.g. Christian McCaffrey (CAR and SF) in 2022 REG week 7; documented that PRE and POST reports can be partial and that position and practice day status can be empty (#170)

## [1.10.0] - 2026-10-06
### Added
- nfl injuries feed (`nfl.InjuriesScraper`, `model.Injury`) for api.nfl.com's weekly injury reports: one row per player per week (season, season type, week, person) with game status and reasons, practice report reasons, latest practice participation and per-day participation; every PRE/REG/POST week of a season in one pull. CLI: `sportscrape nfl --feed injuries --year YYYY` (#168)

### Documentation
- Added the NFL injury report feed to `docs/DATA_PROVIDERS.md` (#168)

## [1.9.0] - 2026-10-06
### Added
- Retries for nba and wnba fetches: box score pages are retried when the fetch fails or a final game's payload is missing player statistics; matchup, matchup periods and play-by-play pages when the fetch fails; wnba matchup on network errors, 429 and 5xx. `FetchAttempts` / `FetchRetryBackoff` on the nba and wnba scrapers (default 3 attempts), `DefaultFetchAttempts` in both packages, and CLI `--fetch-attempts` / `--fetch-retry-backoff` on `nba` and `wnba` (#166)

### Changed
- nba and wnba integration tests use a 5 second retry backoff; nba box score tests stop on a scrape error instead of indexing an empty result; nba and wnba box score tests skip when the scrape fails with `ErrBoxScoreStatsMissing` (#166)

### Fixed
- nba and wnba box score feeds return an error wrapping `ErrBoxScoreStatsMissing` instead of rows of zero values when nba.com/wnba.com serve a final game's box score page whose players have no statistics; live box scores are unaffected (#166)

## [1.8.1] - 2026-10-03
### Fixed
- nfl box score feeds no longer fail on the Pro Bowl, whose player statistics use Pro Bowl team IDs; statlines carry the matchup's team IDs (#163)
- nfl play-by-play and play-by-play stats map the Pro Bowl's drive chart team IDs to the matchup's (`drive_team_id`, `scoring_team_id`, `team_id`, and `team` no longer blank) (#163)
- nfl matchup returns no matchups instead of an error for off-season dates outside every NFL week (e.g. 2022-07-27, where `weeks/date` responds with a 404) (#163)

## [1.8.0] - 2026-09-29
### Added
- `nfl` data provider (`dataprovider/nfl`) for api.nfl.com: matchup, matchup periods (each overtime period), 11 box score feeds (passing, rushing, receiving, defense, kicking, kickoff, punting, kick/punt returns, fumbles, interceptions) with full player names, play-by-play, and play-by-play stats with decoded stat types. CLI: `sportscrape nfl --feed <feed> --date YYYY-MM-DD` (#160)
- `SPORTSCRAPE_NFL_DOT_COM_CLIENT_KEY` / `SPORTSCRAPE_NFL_DOT_COM_CLIENT_SECRET` to override the nfl.com client credentials (#160)

### Changed
- `TestBoxScoreDefenseScraper` (`dataprovider/nba`) now tests TOR @ CLE on 2025-11-13 (like `TestBoxScoreMatchupsScraper`) with expected values from current nba.com data, and finds its record by player instead of by slice index (#162)

### Documentation
- Added `sportscrape nfl` to README and the NFL feeds to `docs/DATA_PROVIDERS.md` (#160)

## [1.7.1] - 2026-09-26
### Added
- nhl play-by-play: full name for each player ID (e.g. `scoring_player`, `goalie_in_net`) from the play-by-play `rosterSpots` (#158)

### Changed
- nhl skater and goalie box score player names now come from the game's play-by-play `rosterSpots` (one request per game instead of one `/v2/player/{id}/header` request per player) (#158)

### Documentation
- NHL feeds list `Live` periods in `docs/DATA_PROVIDERS.md` (#158)

## [1.7.0] - 2026-09-26
### Added
- `nhl` data provider (`dataprovider/nhl`) for api-web.nhle.com: matchup, matchup periods, skater and goalie box scores, and play-by-play. CLI: `sportscrape nhl --feed <feed> --date YYYY-MM-DD` (#155)
- Retries for nhl fetches (network errors, 429, 5xx), honoring `Retry-After`; CLI `--fetch-attempts` / `--fetch-retry-backoff` (#155)
- `--timeout` on `nhl`, `baseballsavant`, `foxsports` and `propfinder`, plus `Timeout` fields on their scrapers and `scraper.BaseJsonScraper` (#155)
- `request.GetWithTimeout`, `request.CheckStatus` and `request.NewClient` (`util/request`) (#155)

### Changed
- `request.Get` and wnba's matchup fetch now time out after 120s by default (#155)
- `--timeout` and fetch-retry flag descriptions are provider-neutral (#155)
- `--timeout` and `--fetch-attempts` must be greater than 0; `--fetch-retry-backoff` must be 0 or greater (0 = no delay) (#155)

### Breaking changes
- ESPN MMA scrapers: `FetchRetryBackoff` <= 0 now means no delay instead of 3s (#155)
- Removed `mma.DefaultFetchRetryBackoff` (#155)

### Fixed
- `baseballsavantmlb.MatchupScraper` now closes its response body (#155)

### Documentation
- Added `sportscrape nhl` to README and the NHL feeds to `docs/DATA_PROVIDERS.md` (#155)

## [1.6.0] - 2026-09-21
### Changed
- `TestBoxScoreDefenseScraper`, `TestBoxScoreMatchupsScraper` and `TestBoxScoreTrackingScraper` (`dataprovider/nba`) expected values updated to match current nba.com data for the 2025-06-05 game; the matchups test now finds its record by player and opponent player instead of by slice index (#153)
### Added
- `BattingLineupScraper` and `PitchingLineupScraper` for baseball savant mlb (`dataprovider/baseballsavantmlb`) — one row per lineup entry per team from the game feed's `away_lineup`/`home_lineup` and `away_pitcher_lineup`/`home_pitcher_lineup` arrays, with the array order preserved as a 1-based `LineupOrder`. Wired into the CLI as `sportscrape baseballsavant --feed batting-lineup` and `--feed pitching-lineup`

## [1.5.0] - 2026-08-17
### Removed
- `--concurrency`/`-c` flag from `sportscrape propfinder mlb`; `propfinder`'s only feed runs through `runner.MatchupRunner`, which has no `Concurrency` field at all, so the flag was always silently discarded (#150)

## [1.4.0] - 2026-08-16
### Added
- `wnba` data provider (`dataprovider/wnba`) — matchup discovery (`Date`, plus an optional `EndDate` for date-range queries), matchup periods, 6 period-aware box score types (Traditional, Advanced, Misc, Scoring, Usage, Four Factors), and play-by-play for wnba.com. Wired into the CLI as `sportscrape wnba --feed <feed> --date YYYY-MM-DD [--end-date YYYY-MM-DD]` (#148)

### Changed
- Removed a `log.Printf` in `scraper.BaseJsonScraper.HydrateModel` (`scraper/base_json_scraper.go`) that fired on every JSON hydration for any provider whose model doesn't define an optional `Raw []byte` field — currently all of them, since none use it. The underlying `setBytesField` error was already silently swallowed; only the noisy log line is removed (#148)
- Moved the "Data providers" table out of `README.md` into `docs/DATA_PROVIDERS.md`, linked from README, to keep README from growing with every new provider/feed; renamed the generating tool and `make` targets to match (`readme-table` → `data-providers-table`, `generate-readme`/`check-readme` → `generate-data-providers-table`/`check-data-providers-table`) (#148)

### Documentation
- Added `wnba` to README's `### Commands` table and `### Usage` examples list — it was added to the "Data providers" table (auto-generated) (#148)

## [1.3.1] - 2026-08-11
### Added
- `internal/catalogdocs` as the source of truth for the README "Data providers" table, and an `internal/tools/cli readme-table` subcommand (`make generate-readme` / `make check-readme`) that renders it from `catalog.go`. A pre-commit hook now fails if the table drifts out of sync (#145)

### Changed
- Merged `AGENTS.md` and `CLAUDE.md` into a single file — `CLAUDE.md` is now a symlink to `AGENTS.md` — so the two no longer need to be edited in parallel (#145)

### Fixed
- `propfinder` MLB weather scraper (`dataprovider/propfinder/mlb`) no longer errors on games with no ballpark/weather data yet (`ballpark: null` in the API response, observed on historical dates); such games are now skipped and counted in `Context.Skips` instead of failing the whole scrape while parsing `ballpark.season` as an empty string (#146)

## [1.3.0] - 2026-08-06
### Added
- `propfinder` data provider (`dataprovider/propfinder/mlb`) — MLB weather-by-game data from `api.propfinder.app`, flattening each game's hourly weather readings into one row per reading (composite key: `event_id`, `ballpark_id`, `weather_data_date_time`). Wired into the CLI as `sportscrape propfinder mlb --feed weather` (#143)

### Changed
- Replaced the separate `go-lint` CI job (curl-installed `golangci-lint` v1.64.5) with a `golangci-lint` pre-commit hook (`github.com/golangci/golangci-lint` rev `v2.8.0` — the latest release still on `go 1.24.0`, matching this project's `go.mod`; `v2.9.0`+ require Go 1.25) run as part of the existing `pre-commit` job in `validate.yml`; removes the duplicate Go lint pass and its own CI job/output (#142)
- Bumped `pre-commit/pre-commit-hooks` rev `v5.0.0` → `v6.0.0` and `rhysd/actionlint` rev `v1.7.7` → `v1.7.10` in `.pre-commit-config.yaml` (#142)
- Bumped GitHub Actions across all workflows: `actions/checkout` `v6.0.2` → `v7.0.1`, `actions/setup-python` `v6.2.0` → `v7.0.0` (Python 3.11 → 3.13), `actions/setup-go` `v6.2.0` → `v6.5.0`, `actions/upload-artifact` `v4` → `v7.0.1` (`all-tests.yml`, `unit-tests.yml`), `actions/download-artifact` `v7.0.0` → `v8.0.1` (#142)
- Pinned `pre-commit` to `4.5.1` in `validate.yml` (was unpinned) (#142)

### Removed
- `successful_go_lint_run` output from `validate.yml` and its reference in `deploy.yml`'s approval gate, now redundant with `golangci-lint` running via pre-commit (#142)

## [1.2.0] - 2026-08-05
### Fixed
- Fixed inverted `Loser` team ID assignment in the `baseballsavantmlb` matchup scraper (`dataprovider/baseballsavantmlb/scraper_matchups.go`); previously the winning team's own ID was assigned to `Loser` instead of the opposing team's ID (#139)
- ESPN MMA (`dataprovider/espn/mma`) matchup and fight details scrapers now retry fetching a page if ESPN serves a bot-check interstitial in place of the real content (detected by the absence of the `window['__espnfitt__']` payload); previously this silently produced 0 records with no error (#140)
- Fixed a dead pointer-equality check in the ESPN MMA matchup scraper (`data == empty`) that could never trigger, masking JSON unmarshal failures (#140)

### Added
- `--fetch-attempts` and `--fetch-retry-backoff` CLI flags for `sportscrape espn ufc`, wired through to the ESPN MMA scrapers' new `FetchAttempts`/`FetchRetryBackoff` fields (#140)

### Changed
- `TestESPNMMMAMatchupScraper` and `TestESPNMMAFightDetailsScraper` (`dataprovider/espn/mma`) now skip when running in GitHub Actions (`GITHUB_ACTIONS=true`); confirmed via CI that ESPN's bot-check consistently blocks these runners' IPs even after 6 retry attempts over ~50s, so the live fetch cannot pass there regardless of retry budget. The tests still run normally locally and in this repo's Docker dev container, where they pass reliably (#140)

## [1.1.2] - 2026-03-21
### Fixed
- Set `NetworkHeaders` on the `matchup-periods` scraper in the CLI NBA feed handler (`cmd/sportscrape/internal/feed/nba.go`); previously `scrapeMatchupPeriods` constructed the scraper inline and never assigned `nba.NetworkHeaders`, causing requests to be sent without the required headers (#137)

## [1.1.1] - 2026-03-16
### Fixed
- Call `Close()` on the matchup scraper when `KeepAlive: true` and `MatchupRunner.Run()` returns an error, in all `example_test.go` files (`dataprovider/nba`, `dataprovider/basketballreferencenba`, `dataprovider/espn/mma`) and all NBA integration test files (#135)
- Replace bare `assert.NoError(t, err)` after `matchuprunner.Run()` with an explicit `if err != nil` guard that calls `matchupScraper.Close()` then `t.Fatal(err)` in NBA integration tests (`dataprovider/nba/scraper_box_score_*_test.go`, `scraper_play_by_play_test.go`) (#135)

### Documentation
- Updated Quick start example in README to reflect current NBA provider usage: set `NetworkHeaders`, `KeepAlive: true`, inject `DocumentRetriever` into box score scraper, close on error, and use `nba.Full` period (#135)

## [1.1.0] - 2026-03-15
### Added
- Added version to sportscrape cli
- `DocumentRetrieverV2` (`util/request`) — a persistent headless Chrome browser session; each `RetrieveDocument` call opens a new tab within the shared browser (via injectable `NewTabContext`), enabling safe concurrent use while preserving cookies and network headers across calls (#133)
- `BaseDocumentScraper` (`scraper`) — a new base struct wrapping `DocumentRetrieverV2` with `Init()`, `FetchDoc()`, and `Close()` lifecycle methods for scrapers that require a headless browser (#133)
- `Close()` method to the `MatchupScraper` and `EventDataScraper` interfaces for explicit browser session teardown (#133)
- `KeepAlive` field to `MatchupRunnerConfig` and `MatchupRunner` to optionally skip calling `Close()` on the scraper after `Run()` completes (#133)
- `KeepAlive` field to `EventDataRunnerConfig` and `EventDataRunner` to optionally skip calling `Close()` on the scraper after `Run()` completes
- Package-level `NetworkHeaders` variables in `dataprovider/nba` and `dataprovider/espn/mma` for shared HTTP header configuration (#133)
- Mock implementations of `Close()` for `MockMatchupScraper` and `MockEventDataScraper` (#133)

### Deprecated
- `BasketballReference` provider (`basketball-reference.com`) and all associated feeds (`BasketballReferenceNBAMatchup`, `BasketballReferenceNBABoxScore*`, `BasketballReferenceNBAAdvBoxScore`) — runners return an error immediately without scraping (#133)

### Removed
- `sportsreference` CLI command and all subcommands (`nba`) removed from `sportscrape` binary (#133)

### Changed
- NBA and ESPN MMA scrapers migrated from `BaseScraper` to `BaseDocumentScraper`, gaining persistent browser sessions and explicit lifecycle management (#133)
- All chromedp-based scraper methods converted from value receivers to pointer receivers to support stateful browser session management (#133)
- Scraper constructors (e.g. `NewMatchupScraper`) no longer call `Init()` at construction time; initialization is deferred to `Run()` (#133)
- `NewEventDataRunner` no longer calls `Init()` (already called in `Run()`); `EventDataRunner.Run()` now optionally calls `defer Close()` based on the `KeepAlive` config field (#133)
- `NewMatchupRunner` no longer calls `Init()` (already called in `Run()`); `MatchupRunner.Run()` now optionally calls `defer Close()` based on the `KeepAlive` config field (#133)

## [1.0.1] - 2026-02-24
### Fixed
- S3 authentication (#129)
- Struct logging of parquet config (#129)

## [1.0.0] - 2026-02-23
### Added
- `sportscrape` CLI (#126)
- sportscrape extraction destination support: local & s3 (#126)
### Fixed
- Added more headers for nba.com requests to resolve `page load error net::ERR_HTTP2_PROTOCOL_ERROR` (#127)

## [0.20.1] - 2026-02-22
### Changes
- Update `fmt.Print*` to `log.Print*` and `slog.Info` (#124)

## [0.20.0] - 2026-02-21
### Changes
- `MatchupOutput` and `EventDataOutput` are now generic: `MatchupOutput[M any]` and `EventDataOutput[E any]` (#122)
- `MatchupScraper` and `EventDataScraper` interfaces are now generic (#122)
- `MatchupRunner[M]` and `EventDataRunner[M, E]` are now generic with typed `Run()` return values (#122)
- Replaced functional options pattern with config structs (`MatchupRunnerConfig[M]`, `EventDataRunnerConfig[M, E]`) to avoid type inference failures on option functions (#122)
- Concrete scraper implementations updated to satisfy generic interfaces (#122)
- Updated tests and example functions to use new API (#122)

### Breaking changes
- `MatchupRunner.Run()` now returns `([]M, error)` instead of `([]interface{}, error)` (#122)
- `EventDataRunner.Run()` now takes `[]M` instead of `...interface{}` and returns `([]E, error)` (#122)
- `NewMatchupRunner` and `NewEventDataRunner` now take a config struct instead of functional options (#122)

## [0.19.0] - 2026-02-08
### Fixed
- Correct conversion of nba play by play shot distance from int32 to float32 (#120)

## [0.18.0] - 2026-02-07
### Added
- Support conversion of ISO 8601 duration format (`PT10M43.00S`) to minutes in float32 for `util.TransformMinutesPlayed` (#118)
- Convert ISO 8601 duration format string data to float32 in nba scrapers (not a backwards compatible change for `PlayByPlay.Clock`, `BoxScoreLive.Minutes`, and `BoxScoreLive.MinutesCalculated`) (#118)
### Fixed
- Fixed minutes conversion within nba `BoxScoreAdvancedScraper` (`BoxScoreAdvanced.Minutes`) as ISO 8601 duration format is now an expected input (#118)

## [0.17.1] - 2026-02-06
### Added
- Added common user agent to base scraper for nba.com provider

## [0.17.0] - 2025-12-11
### Added
- Added the following scrapers for nba.com data provider (#114):
    - MatchupScraper
    - MatchupPeriodsScraper
    - BoxScoreUsageScraper
    - BoxScoreTraditionalScraper
    - BoxScoreTrackingScraper
    - BoxScoreScoringScraper
    - BoxScoreMiscScraper
    - BoxScoreMatchupsScraper
    - BoxScoreLiveScraper
    - BoxScoreHustleScraper
    - BoxScoreFourFactorsScraper
    - BoxScoreDefenseScraper
    - BoxScoreAdvancedScraper
    - PlayByPlayScraper

### Fixed
- Resolved ESPNMMAFightDetailsScraper test issues (#114)

### Changed
- Deprecated baseball-reference mlb data provider (baseball savant mlb is a better data provider) (#115)
- Deprecated ESPN mma pfl matchup and fight details scrapers (no useful data available) (#115)

## [0.16.3] - 2025-10-31
### Changed
- Deprecation warning for espn pfl data feeds (#112)

## [0.16.2] - 2025-10-30
### Fixed
- ESPN MMA: Fixed parquet type for event_id in matchups and fight details data models (#110)

## [0.16.1] - 2025-10-29
### Fixed
- Error handling when retrieving document for ESPN MMA matchups (#108)

## [0.16.0] - 2025-10-28
### Added
- Adds a scraper for ESPN MMA data (UFC/PFL). (#105)
- Matchup scraper for scraping event data (UFC/PFL). (#105)
- Fight Details Scraper for scraping fight outcomes and stats (UFC/PFL). (#105)

### Fixed
- Fixed pitching and batting scraper tests in baseball reference (#106)

### New Contributors
- @vlaurenzano in #105

## [0.15.1] - 2025-08-29
### Fixed
-  foxsports `MLBOddsTotal.OverOdds` and `MLBOddsTotal.UnderOdds` are now optional because it's not always available for all events (#103)
## [0.15.0] - 2025-08-28
### Changed
- Chained errors observed in `EventDataRunner` and `MatchupRunner` (#99)
### Fixed
- foxsports `MLBProbableStartingPitcher.StartingPitcherRecord` and `MLBProbableStartingPitcher.StartingPitcherERA` are now nilable (#101)
- Fixed feed name for `FSMLBProbableStartingPitcher` (#101)
### Added
- Added the following fields to the baseball savant mlb `Matchup` model (#100)
    - VenueID
    - VenueName
    - HomeTeamLeagueID
    - HomeTeamLeagueName
    - HomeTeamDivisionID
    - HomeTeamDivisionName
    - HomeStartingPitcherPitchHand
    - AwayTeamLeagueID
    - AwayTeamLeagueName
    - AwayTeamDivisionID
    - AwayTeamDivisionName
    - AwayStartingPitcherPitchHand
- Added foxsports `MLBOddsTotalScraper` and `MLBOddsMoneyLineScraper` betting odds extraction (#101)
### Documentation
- foxsports `MLBProbableStartingPitcher.StartingPitcherRecord` and `MLBProbableStartingPitcher.StartingPitcherERA` are not point-in-time (PIT) with respect to event (#101)
    - Added comment to data model
- Added foxsports mlb odds total and model line to catalog in README (#101)
## [0.14.0] - 2025-08-08
### Added
- Added fox sports wnba matchup and box score feeds (#97)
### Changed
- Modified `NBABoxScoreScraper` to support WNBA extraction (#97)
- `EventDataRunner.Run()` and `MatchupRunner.Run()` now call `Scraper.Init()` for extra validation before execution (#97)
### Documentation
- Added fox sports WNBA matchup and box score to provider list (#97)

## [0.13.4] - 2025-07-29
### Fixed
- Fixed parquet field names for baseball savant mlb matchup data model

## [0.13.3] - 2025-07-27
### Fixed
- Fixed unmarshalling of baseball savant mlb matchups to handle empty response payload (#94)

## [0.13.2] - 2025-07-17
### Changed
- `FSNCAAMatchup` -> `FSNCAABMatchup` (#93)

## [0.13.1] - 2025-07-11
### Changed
- Documentation updates

## [0.13.0] - 2025-07-11
### Changed
- Moved mocks to internal (#90)
- Code organizational improvements (#90)

## [0.12.1] - 2025-07-10
### Fixed
- Fixed links that reference data models in readme (#89)

## [0.12.0] - 2025-07-10
### Added
- Added `MatchupScraper` for baseball savant mlb (#84)
- Added `FieldingBoxScoreScraper`,`BattingBoxScoreScraper`, `PitchingBoxScoreScraper`, and `PlayByPlayScraper` for baseball savant mlb (#86)
### Changed
- Moved `RFC3339ToTime` and `DateStrToTime` to time.go (#84)
- Documentation updates (#84)
- Deprecation warning on baseball reference feed (#87)

## [0.11.0] - 2025-07-02
### Added
- Added `MatchupRunner`, `EventDataRunner`, `MatchupScraper`, and `EventDataScraper` abstractions to be reused across all data providers (#80)
- Added `Feed` and `Provider` enums to catalog sources in code (#80)
### Changed
- Updated fox sports extraction to use new `Runner` and `Scraper` pattern (#80)
- Additional validation in fox sports extraction (#80)
- Updated baseball reference mlb extraction to use new `Runner` and `Scraper` pattern (#82)
- Updated basketball reference nba extraction to use new `Runner` and `Scraper` pattern (#82)
- Code organization improvements (#82)

## [0.10.0] - 2025-05-29
### Changed
- Update `MLBProbableStartingPitcher` fields (#77)
- Update `MLBProbableStartingPitcher` composite key from `EventID` to `EventID` and `TeamID` (#77)
### Fixed
- Skip TBD probable starting pitchers (#77)

## [0.9.0] - 2025-05-27
### Added
- `MLBMatchupComparison` for fox sports json response for probable starting pitchers (#73)
- `MLBProbableStartingPitcher` fox sports data model for probable starting pitcher (#73)
- Scraping fox sports MLB probable starting pitcher using `MLBProbableStartingPitcherScraper` (#73)
### Fixed
- Ignore baseball-reference MLB all-star matchups (#74)

## [0.8.2] - 2025-05-17
### Fixed
- Optimize extraction of matchups on baseball-reference and basketball-reference (#70)

## [0.8.1] - 2025-05-14
### Fixed
- Fixed error when scraping mlb matchup summary tables with events that completed at later dates on baseball reference (#68)

## [0.8.0] - 2025-05-14
### Fixed
- Fixed "invalid memory address or nil pointer dereference" in foxsports nba box score stats scraper (#65)
### Changed
- fox sports `NBABoxScoreStats.Position` is now optional (#65)

## [0.7.3] - 2025-04-30
### Changed
- Commit mocks generated by mockery (#62)

## [0.7.2] - 2025-04-30
### Changed
- Updated package name for `util/sportsreference/base_runner_test.go` from `sportsreferenceutil` to `sportsreferenceutil_test` (#60)

## [0.7.1] - 2025-04-22
### Added
- added `convertedtype=UTF8` to all parquet string field tags (#58)

## [0.7.0] - 2025-04-17
### Added
- Created fox sports `MLBEventData` jsonresponse (#56)
- Created fox sports `MLBPitchingBoxScoreStats` and `MLBBattingBoxScoreStats` data models (#56)
- Created `MLBBattingBoxScoreScraper` to scrape fox sports MLB batting box score data (#56)
- Created `MLBPitchingBoxScoreScraper` to scrape fox sports MLB pitching box score data (#56)

### Changed
- Generalized fox sports jsonresponse `BoxScoreStatline` and `BoxScoreStats` for mlb and nba use cases (#56)
- json omit fields ending in "Parquet" (#56)

## [0.6.0] - 2025-04-15
### Added
- Added `github.com/xitongsys/parquet-go` dependency (#52)
- Added parquet tags to data models (#52)
- Added `EventTime` field to fox sports `NBABoxScoreStats` (#52)
- Added `PullTimestampParquet` field to all data models for parquet conversion (#52)
- Data models with `EventTime` also include `EventTimeParquet` for parquet conversion (#52)
- Data models with `EventDate` also include `EventDateParquet` for parquet conversion (#52)
- Added utility function `TimeToDays` (#52)
- Created `TextToInt32` utility function (#52)

### Changed
- Changed `int` type instances in data models to `int32` to match parquet writer type expectations (#52)
- Less noise in logging for NBA basic box score stats and advanced box score stats when parsed text is empty string. (#52)
- Update to documentation to included supported file formats to export/import. (#52)

### Fixed
- Correct default assignment for `threePointAttempts` of basketball reference NBA basic box score stats (#52)

## [0.5.0] - 2025-04-10
### Added
- Created `Runner` and `Scraper` abstractions to retrieve and parse fox sports event data. (#50)
- Created `NBAEventData` JSON response payload for fox sports NBA event data. (#50)
- Created `NBABoxScoreStats` data model (#50)
- Created `NBABoxScoreScraper` interface to scrape fox sports NBA box score data (#50)

### Changed
- Renamed `selectionId` to `segmentID`, `Id` to `ID`, and `SelectionId` to `SegmentID` (#50)
- Documentation updates (#50)

## [0.4.0] - 2025-04-07
### Added
- Created fox sports matchup scraper for NBA, NFL, NCAAB, and MLB called `GeneralMatchupRunner` (#34)
- Added a JSON representation of the response payload when requesting fox sports matchup data (#34)
- Created a data model that represents fox sports matchup (#34)

### Changed
- Documentation updates (#34)

## [0.3.0] - 2025-04-04
### Changed
- Moved `tools/` to `internal/tools/` to avoid exporting (#32)

## [0.2.0] - 2025-04-03
### Added
- Created `Round` util function (#30)
- Support for scraping all periods to NBA `BasicBoxScoreRunner` (#30)
### Changed
- 2 decimal place precision for `transformMinutesPlayed` (#30)
- Documentation updates (#30)

## [0.1.0] - 2025-04-01
### Added
- Dependencies for tooling (#21):
    - github.com/go-git/go-git/v5
    - github.com/spf13/cobra
    - golang.org/x/term
    - github.com/Masterminds/semver/v3
- Semantic versioning embedded in project (#21)
### Changed
- Documentation update (#21)

## [0.1.0-beta.4] - 2025-03-20
### Changed
- Documentation updates
### Fixed
- `ERROR: unhandled page event *page.EventFrameStartedNavigating` fixed in `github.com/chromedp/chromedp@v0.13.2` (https://github.com/lightning-dabbler/sportscrape/pull/19)

## [0.1.0-beta.3] - 2025-03-19
### Changed
- Minor update to `go.mod` and `go.sum` based on introduction of mockery (https://github.com/lightning-dabbler/sportscrape/pull/16)
- Documentation updates (https://github.com/lightning-dabbler/sportscrape/pull/17)

## [0.1.0-beta.2] - 2025-03-18
### Changed
- Documentation updates and corrections

## [0.1.0-beta.1] - 2025-03-18
### Added
- Added `EventID` to sportsreference util and updated `MatchupRunner.GetMatchups(...)` to use it.
- Created `MLBMatchup` model and `MatchupRunner` to scrape MLB matchups from https://baseball-reference.com
- Created `MLBBattingBoxScoreStats` and `BattingBoxScoreRunner` to scrape MLB batting box score data from https://baseball-reference.com
- Created `MLBPitchingBoxScoreStats` model and `PitchingBoxScoreRunner` to scrape MLB pitching box score data from https://baseball-reference.com
### Changed
- Moved local `extractPlayerID` to sportsreference util and renamed it `PlayerID`
- Changed `headerValues` type from `map[string]string` to `[]string`
- renamed `headerValues` to `Headers`
- Moved `Headers` to sportsreferenceutil package

## [0.1.0-beta] - 2025-03-02
### Added
- Created `Runner`, `MatchupRunner`, and `BoxScoreRunner` in base_runner.go as sportreference utils to better configure and facilitate scraping for basketball-reference.com matchups and box scores (#9)
- Created `RetrieverOption` to make `NewDocumentRetriever` more configurable with default values to keep the function signature consistent long term (#9)
### Changed
- Updated `NewDocumentRetriever` function signature (#9)
- Refactored each scraping process to inherit from `MatchupRunner` and `BoxScoreRunner` (#9)
- Each box score stats scraper uses `Processor.GetSegmentBoxScoreStats` to orchestrate scraping. (#9)
- All round better configuration (#9)
- Update logging all over to use `log` (#9)

## [0.1.0-alpha.1] - 2025-03-02
### Added
- Added `GetAdvBoxScoreStats` to scrape NBA advanced box score stats from basketball-reference.com (#5)
- `NBAAdvBoxScoreStats` is the data model for NBA Advanced box score stats from basketball-reference.com (#5)
- Created shared.go for shared components for scraping NBA box score data from basketball-reference.com (#5)
- Created functions to extract player ID and transform player minutes played (#5)
### Changed
- Refactored `getBasicBoxScoreStats` and `GetMatchups` to use `networkHeaders` and `DocumentRetriever` (#5)
- Logging is more concise and better for `getBasicBoxScoreStats` (#5)
- Slight refactor of `getBasicBoxScoreStats` to use shared components (#5)

## [0.1.0-alpha] - 2025-02-25
### Added
- Functionality to scrape NBA matchup and related basic box score stats data from https://basketball-reference.com (#2)
- Utility functions for data transformations and requests
