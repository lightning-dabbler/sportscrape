// Package wnba retrieves schedules and event data from WNBA.com over HTTP.
//
// # Matchups
//
// The schedule endpoint /api/schedule?season={year}&regionId=1 returns an
// entire season. MatchupScraper requests each calendar year once and filters
// gameDates locally to the inclusive Date and optional EndDate. It builds the
// game URL from team tricodes and the game ID.
//
// # Event data
//
// The first event request reads the requested game's __NEXT_DATA__ script.
// Its buildId, assetPrefix and locale identify the Next.js deployment.
// Later requests preserve the page's query parameters and fetch JSON at
//
//	/wnba-wl/_next/data/{buildId}/en/game/{game}/box-score.json
//
// or the corresponding play-by-play.json route. These frontend routes are
// undocumented. A 404 refreshes the deployment from the page within the same
// attempt. WNBA and NBA maintain independent deployment state.
//
// Traditional, advanced, misc, scoring, usage and four factors support full
// games, quarters, halves and combined overtime. Matchup periods are a
// per-game feed because the schedule has no period scores. They come from
// the traditional box score's team periods and require no player stats.
// Play-by-play requests all actions.
//
// # Lifecycle and retries
//
// Runners manage Init and Close. Set a positive Timeout for event scrapers.
// HTTP attempts include deployment discovery in their timeout. FetchAttempts
// includes the first request. Transient failures and missing final-game
// statistics are retried with FetchRetryBackoff. A positive Retry-After on
// an event request's HTTP 429 overrides the configured delay.
package wnba
