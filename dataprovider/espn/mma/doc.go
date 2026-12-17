// Package mma retrieves ESPN UFC schedules and fight cards over HTTP.
//
// ESPN's undocumented _xhr=pageContent query returns the JSON behind the
// schedule and fightcenter pages. The schedule response contains league
// metadata and events under schedule. Fight details come from
// gamepackage.cardSegs[].mtchs[]. These frontend fields can change.
//
// Set League to "ufc", provide a positive Timeout and set Year for schedules.
// Each runner manages its own scraper. Direct callers use Init and Close.
// Scrape reports errors in its output. No browser session is required.
//
// FetchAttempts includes the first request. Each HTTP attempt gets its own
// timeout. Transient errors, 429 and 5xx responses trigger retries. A positive
// Retry-After on a 429 overrides FetchRetryBackoff. Malformed responses and
// missing cards return errors. An empty events object is a valid schedule.
// PFL feeds remain deprecated.
package mma
