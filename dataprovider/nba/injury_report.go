package nba

import (
	"bytes"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/ledongthuc/pdf"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
)

var injuryMatchup = regexp.MustCompile("^[A-Z]{2,4}@[A-Z]{2,4}$")

// The All-Star placeholder games repeat the notice in one row.
var injuryNotice = regexp.MustCompile("^(NOT YET SUBMITTED|ALL PLAYERS AVAILABLE)( (NOT YET SUBMITTED|ALL PLAYERS AVAILABLE))*$")
var eastern, _ = time.LoadLocation("America/New_York")

func playerName(raw string) string {
	last, first, ok := strings.Cut(raw, ",")
	if ok {
		raw = first + " " + last
	}
	return strings.Join(strings.Fields(raw), " ")
}

func optional(s string) *string {
	if s == "" || s == "-" {
		return nil
	}
	return &s
}

type injuryReport struct {
	timestamp time.Time
	players   []model.Injury
}

// Keep recovery local to the third-party decoder. Report validation errors
// and programming errors outside the decoder must remain distinguishable.
func decodeInjuryPDF(data []byte) (pages []injuryPage, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("PDF decoding failed on page %d: %v", len(pages)+1, v)
		}
	}()
	doc, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for i := 1; i <= doc.NumPage(); i++ {
		p := doc.Page(i)
		pages = append(pages, injuryPage{p.Content().Text, p.V.Key("Rotate").Int64()})
	}
	return pages, nil
}

func parseReport(data []byte, url string, pull time.Time) (injuryReport, error) {
	pages, err := decodeInjuryPDF(data)
	if err != nil {
		return injuryReport{}, fmt.Errorf("%s: %w", url, err)
	}
	return parseInjuryPages(pages, url, pull)
}

func parseInjuryPages(pages []injuryPage, url string, pull time.Time) (injuryReport, error) {
	var table reportLayout
	for i, p := range pages {
		if err := table.appendPage(p, i+1, len(pages)); err != nil {
			return injuryReport{}, fmt.Errorf("%s page %d: %w", url, i+1, err)
		}
	}
	table.finishRow()
	if len(table.rows) == 0 {
		return injuryReport{}, fmt.Errorf("%s: no recognized report rows", url)
	}
	report := injuryReport{timestamp: table.timestamp, players: make([]model.Injury, 0, len(table.rows))}
	base := model.Injury{
		ReportURL: url, ReportFormat: table.layout.format,
		PullTimestamp: pull, PullTimestampParquet: pull.UnixMilli(),
		ReportTimestamp: table.timestamp, ReportTimestampParquet: table.timestamp.UnixMilli(),
	}
	for i, row := range table.rows {
		player, err := parseInjuryRow(&base, table.layout.columns, row.cells)
		if err != nil {
			return injuryReport{}, fmt.Errorf("%s page %d report row %d: %w", url, row.page, i+1, err)
		}
		if player != nil {
			report.players = append(report.players, *player)
		}
	}
	return report, nil
}

// The PDF omits repeated game/team cells. Update that context even for a
// team notice, so the following team's rows still inherit the right game.
// Every layout starts with the same five columns. The rest are read by name.
func parseInjuryRow(base *model.Injury, columns, r []string) (*model.Injury, error) {
	if r[0] != "" {
		d, err := time.Parse("01/02/2006", r[0])
		if err != nil {
			return nil, err
		}
		base.GameDate = d.Format(time.DateOnly)
		base.Matchup, base.Team = "", ""
	}
	if r[2] != "" {
		base.Matchup, base.Team = r[2], ""
	}
	if r[3] != "" {
		base.Team = r[3]
	}
	if base.GameDate == "" || !injuryMatchup.MatchString(base.Matchup) || base.Team == "" {
		return nil, fmt.Errorf("invalid game or team %q", r[:4])
	}
	if notice := strings.Join(strings.Fields(strings.Join(r[4:], " ")), " "); injuryNotice.MatchString(notice) {
		slog.Debug("Skipping team-level injury notice", "team", base.Team, "matchup", base.Matchup, "report_timestamp", base.ReportTimestamp, "notice", notice)
		return nil, nil
	}
	if r[4] == "" || r[4] == "-" {
		return nil, fmt.Errorf("missing player name")
	}
	a := *base
	a.RawPlayerName = r[4]
	a.PlayerName = playerName(r[4])
	if a.PlayerName == "" {
		return nil, fmt.Errorf("invalid player name %q", r[4])
	}
	cell := func(label string) string {
		if i := slices.Index(columns, label); i >= 0 {
			return r[i]
		}
		return ""
	}
	a.RawReason = cell("Reason")
	a.Reason = optional(a.RawReason)
	a.Category = optional(cell("Category"))
	a.PreviousStatus = optional(cell("PreviousStatus"))
	if !slices.Contains(columns, "Category") {
		if category, detail, ok := strings.Cut(a.RawReason, " - "); ok {
			a.Category = optional(category)
			a.Reason = optional(detail)
		}
	}
	status := cell("CurrentStatus")
	switch status {
	case "Available", "Probable", "Questionable", "Doubtful", "Out":
		a.CurrentStatus = status
	default:
		return nil, fmt.Errorf("unexpected status %q for %s", status, a.PlayerName)
	}
	return &a, nil
}
