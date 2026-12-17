// Package nba retrieves matchups, period scores, box scores and play-by-play
// from NBA.com over HTTP. It requires no browser.
//
// # Retrieval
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
// GJSON selects gameCardFeed, game or playByPlay from pageProps before typed
// decoding. Final games listing players without any statistics or matchup
// data are retried and may return [ErrBoxScoreStatsMissing].
//
// # Lifecycle and retries
//
// Set a positive timeout before initialization. Runners manage Init and Close.
// Direct callers must call Init before Scrape and Close when finished. Scrape
// reports configuration errors in the output's Error field.
//
// Timeout covers all HTTP requests in one attempt, including deployment
// discovery. Each retry gets a new deadline. FetchAttempts includes the first
// attempt. Network errors, HTTP 5xx and HTTP 429 are retried. A positive
// Retry-After delay on a 429 takes precedence over FetchRetryBackoff. Waiting
// between attempts is outside the attempt deadline.
//
// # Event data
//
// Matchup.ShareURL supplies the game path. Box scores use /box-score and the
// type parameter for traditional, advanced, misc, scoring, usage, fourfactors,
// tracking, hustle, defense and matchups. The first six support All, Q1–Q4,
// 1stHalf, 2ndHalf and AllOT. Play-by-play uses /play-by-play?period=All.
package nba
