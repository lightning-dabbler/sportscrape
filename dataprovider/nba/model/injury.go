package model

import "time"

// Injury is one player's status in an official report.
// Logical player key: event_id, report_timestamp, team, player_name.
type Injury struct {
	// PullTimestamp records when the PDF request started, in UTC.
	PullTimestamp time.Time `json:"pull_timestamp"`
	// PullTimestampParquet is PullTimestamp in Unix milliseconds for Parquet.
	PullTimestampParquet int64 `json:"-" parquet:"name=pull_timestamp, type=INT64, logicaltype=TIMESTAMP, logicaltype.unit=MILLIS, logicaltype.isadjustedtoutc=true, convertedtype=TIMESTAMP_MILLIS"`
	// ReportTimestamp is the Eastern time printed on the report, converted to UTC.
	ReportTimestamp time.Time `json:"report_timestamp"`
	// ReportTimestampParquet is ReportTimestamp in Unix milliseconds for Parquet.
	ReportTimestampParquet int64 `json:"-" parquet:"name=report_timestamp, type=INT64, logicaltype=TIMESTAMP, logicaltype.unit=MILLIS, logicaltype.isadjustedtoutc=true, convertedtype=TIMESTAMP_MILLIS"`
	// ReportURL is the official NBA PDF URL.
	ReportURL string `json:"report_url" parquet:"name=report_url, type=BYTE_ARRAY, convertedtype=UTF8"`
	// ReportFormat identifies the PDF table layout (legacy, transitional or modern).
	ReportFormat string `json:"report_format" parquet:"name=report_format, type=BYTE_ARRAY, convertedtype=UTF8"`
	// GameDate is the game date printed in the PDF (YYYY-MM-DD). It can differ from the report date.
	GameDate string `json:"game_date" parquet:"name=game_date, type=BYTE_ARRAY, convertedtype=UTF8"`
	// EventID is the NBA game identifier, including leading zeros.
	EventID string `json:"event_id" parquet:"name=event_id, type=BYTE_ARRAY, convertedtype=UTF8"`
	// EventTime is the scheduled tipoff from the NBA schedule.
	EventTime time.Time `json:"event_time"`
	// EventTimeParquet is EventTime in Unix milliseconds for Parquet.
	EventTimeParquet int64 `json:"-" parquet:"name=event_time, type=INT64, logicaltype=TIMESTAMP, logicaltype.unit=MILLIS, logicaltype.isadjustedtoutc=true, convertedtype=TIMESTAMP_MILLIS"`
	// SeasonYear is the NBA season label (e.g. 2025-26), when available.
	SeasonYear *string `json:"season_year" parquet:"name=season_year, type=BYTE_ARRAY, convertedtype=UTF8"`
	// SeasonType is the schedule's competition stage (e.g. Regular Season), when available.
	SeasonType *string `json:"season_type" parquet:"name=season_type, type=BYTE_ARRAY, convertedtype=UTF8"`
	// Matchup identifies the away and home teams as printed (e.g. IND@OKC).
	Matchup string `json:"matchup" parquet:"name=matchup, type=BYTE_ARRAY, convertedtype=UTF8"`
	// HomeTeamID is the home team's NBA identifier, when available.
	HomeTeamID *int64 `json:"home_team_id" parquet:"name=home_team_id, type=INT64"`
	// AwayTeamID is the away team's NBA identifier, when available.
	AwayTeamID *int64 `json:"away_team_id" parquet:"name=away_team_id, type=INT64"`
	// TeamID is the reporting team's NBA identifier, when available.
	TeamID *int64 `json:"team_id" parquet:"name=team_id, type=INT64"`
	// Team is the reporting team's name as printed in the PDF.
	Team string `json:"team" parquet:"name=team, type=BYTE_ARRAY, convertedtype=UTF8"`
	// PlayerName is the given-name-first name used in the logical key (e.g. Tony Bradley).
	PlayerName string `json:"player_name" parquet:"name=player_name, type=BYTE_ARRAY, convertedtype=UTF8"`
	// RawPlayerName preserves the PDF's name order and spelling with normalized whitespace.
	RawPlayerName string `json:"raw_player_name" parquet:"name=raw_player_name, type=BYTE_ARRAY, convertedtype=UTF8"`
	// Category is the legacy category or the prefix of a transitional or modern reason, when supplied.
	Category *string `json:"category" parquet:"name=category, type=BYTE_ARRAY, convertedtype=UTF8"`
	// Reason is the reported detail without a category prefix, or nil if absent.
	Reason *string `json:"reason" parquet:"name=reason, type=BYTE_ARRAY, convertedtype=UTF8"`
	// RawReason is the original reason cell with normalized whitespace, including any placeholder.
	RawReason *string `json:"raw_reason" parquet:"name=raw_reason, type=BYTE_ARRAY, convertedtype=UTF8"`
	// CurrentStatus is the player's reported availability at ReportTimestamp (e.g. Questionable).
	CurrentStatus *string `json:"current_status" parquet:"name=current_status, type=BYTE_ARRAY, convertedtype=UTF8"`
	// PreviousStatus is the prior status printed in a legacy or transitional report, or nil when absent.
	PreviousStatus *string `json:"previous_status" parquet:"name=previous_status, type=BYTE_ARRAY, convertedtype=UTF8"`
}
