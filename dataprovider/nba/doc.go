// Package nba retrieves matchups, period scores, box scores, play-by-play and injury reports
// from NBA.com over HTTP. It requires no browser.
//
// # Injury reports
//
// NewInjuriesScraper reads official NBA PDFs by Eastern publication date.
// Use WithInjuriesLatest alone, or WithInjuriesDate with an optional inclusive
// WithInjuriesEndDate. Game dates can differ from the report date.
// Rows are matched to the matchup feed by game date and teams, so event_id is
// always set. The scraper fails if a schedule cannot be read. It skips games
// missing from a schedule, such as postponed games, and logs a warning.
//
// # Matchup and game page retrieval
//
// The first request reads the requested page's __NEXT_DATA__ script. Its
// props.pageProps contains the feed data, and buildId identifies NBA.com's
// current Next.js deployment. Scrapers in the same process share that ID.
// Subsequent requests use the original query parameters with the data route
//
//	https://www.nba.com/_next/data/{buildId}/en/{path}.json
//
// For example, /games?date=2025-06-11 becomes
// /_next/data/{buildId}/en/games.json?date=2025-06-11. A 404 on this route
// triggers a fresh HTML request for the data and deployment ID. These routes
// are an undocumented part of NBA.com's frontend and may change independently
// of this package.
//
// A same-origin HTTP 303 redirect to exactly /games from a box score or
// play-by-play page (HTML or Next.js JSON) returns [ErrGamePageUnavailable]
// without following the redirect or retrying. EventDataRunner fails by
// default. Adding this error to SkipErrors allows even an empty run to
// succeed. The CLI fails if any game redirects and the run produces
// neither records nor confirmed statistical coverage gaps.
//
// GJSON selects gameCardFeed, game or playByPlay from pageProps before typed
// decoding. For eligible final games and in-progress live box scores, each
// team needs at least one player with a statistic defined by the requested
// feed’s response model. Minutes alone are insufficient. Individual players
// may have zero or missing statistics. Tracking requires a nonzero tracking
// metric per team, excluding assists and field goal percentage. Players with
// an explicit numeric personId of zero are placeholders. Mixing them with
// real players triggers a retry.
//
// Historical box scores must match the requested game, feed and period.
// NBA.com sometimes echoes the requested query but serves traditional
// full-game totals. An explicitly null initialBoxscoreCacheKey together
// with numeric whStatus zero identifies this fallback. Only traditional
// full-game requests can use those rows. Reprocess older period exports
// because they may contain full-game totals.
//
// When neither team has genuine requested statistics, a numeric ptAvailable
// of zero confirms a gap for tracking, matchups and defense. Hustle uses
// numeric hustleStatus of zero instead. NBA.com matchup and defense coverage
// has been observed to start in 2017-18, so a valid earlier Matchup.SeasonYear
// also confirms a gap for those two feeds. Genuine two-sided matchup and
// defense data remain usable even for earlier seasons or ptAvailable zero.
//
// When constructing a matchup manually, set Matchup.SeasonYear (for
// example, "2016-17") to enable the historical coverage check. The scraper
// does not infer a season from the game ID.
//
// A confirmed gap requires a valid response matching the game and resource.
// Scrape immediately returns [ErrBoxScoreStatsUnavailable] with no rows.
// The CLI warns for each confirmed gap and skips that game. If every game
// has a confirmed gap, the command succeeds without writing a file.
//
// Unexplained missing statistics, one-sided data and tracking or hustle
// data contradicting a zero flag trigger retries. The last retry reads
// embedded HTML for the same query.
//
// If either team still lacks statistics after retries, Scrape returns
// [ErrBoxScoreStatsMissing] and the CLI fails without exporting partial data.
// Ineligible games, including regulation games requested for AllOT, return
// no rows and no error.
//
// To skip the same events as the CLI, include [ErrGamePageUnavailable]
// in EventDataRunnerConfig.SkipErrors for play-by-play and box scores.
// For box scores, also include [ErrBoxScoreStatsUnavailable]. Only add
// [ErrBoxScoreStatsMissing] if you want to omit unresolved failures too.
//
// Box scores preserve bare numeric minute strings as minutes and log a
// warning. Parsed durations have no upper limit. Unparseable durations
// become zero with a warning. These zeros cannot be
// distinguished from actual zeros in exported rows. Empty strings remain zero.
//
// # Lifecycle and retries
//
// Set a positive timeout before initialization. Runners manage Init and Close.
// Direct callers must call Init before Scrape and Close when finished. Scrape
// reports configuration errors in the output's Error field.
//
// Timeout covers all HTTP requests in one attempt, including deployment
// discovery. Each retry gets a new deadline. FetchAttempts includes the first
// attempt. Network errors, HTTP 5xx and HTTP 429 are retried. Box score
// delays start at FetchRetryBackoff, double per retry and vary by ±20%,
// capped at one minute. Other feeds use a fixed delay. Zero retries immediately.
// A positive Retry-After on 429 or on a box score 5xx takes precedence.
// Waiting between attempts is outside the attempt deadline.
//
// # Event data
//
// Matchup.ShareURL supplies the game path. Box scores use /box-score and the
// type parameter for traditional, advanced, misc, scoring, usage, fourfactors,
// tracking, hustle, defense and matchups. The first six support All, Q1–Q4,
// 1stHalf, 2ndHalf and AllOT. Play-by-play uses /play-by-play?period=All.
//
// [AllOT] requests OT1 for a single overtime and AllOT for multiple
// overtimes. Final regulation games produce no rows. If EventStatusText
// is missing or unrecognized, the first response determines whether an
// additional OT1 request is needed. The corrected URL gets its own retry
// budget. EventDataContext.URL records the final page requested. For a
// known regulation game skipped without a request, it records Matchup.ShareURL.
//
// The cache key contains a serialized rangePeriod. Full games and feeds
// without a period query use rangeType 0 with startPeriod and endPeriod 0.
// Splits use rangeType 1 with inclusive bounds. Q1–Q4 each span their own
// quarter, halves span 1–2 and 3–4, and overtime spans 5 through game.period.
// Time bounds vary with game length and are ignored. Missing, malformed
// or mismatched keys trigger retries and fail the export if unresolved.
// Live box scores do not use cache keys.
package nba
