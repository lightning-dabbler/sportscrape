//go:build unit

package nba

import (
	"fmt"
	"testing"
	"time"

	"github.com/ledongthuc/pdf"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
)

// Each string is a positioned text run. Only the decoder test needs PDF bytes.
func injuryTable(legacy bool, count int) injuryPage {
	columns := modernColumns
	title := "InjuryReport:06/05/2507:30PMPage1of2"
	if legacy {
		columns = legacyColumns
		title = "InjuryReport:12/17/1805:30PM"
	}
	p := injuryPage{glyphs: []pdf.Text{{S: title}}}
	add := func(col int, y float64, s string) {
		x := float64(20 + 100*col)
		if legacy {
			x, y = -y, x
		}
		p.glyphs = append(p.glyphs, pdf.Text{X: x, Y: y, S: s})
	}
	for i, label := range columns {
		add(i, 500, label)
	}
	for i := range count {
		y := float64(470 - i*20)
		if i == 0 {
			add(0, y, "06/05/2025")
			add(2, y, "IND@OKC")
			add(3, y, "Indiana Pacers")
		}
		add(4, y, fmt.Sprintf("Example Jr., Player%d", i))
		if legacy {
			add(5, y, "Injury/Illness")
			add(6, y, "Ankle")
			add(7, y, "Out")
			add(8, y, "Questionable")
		} else {
			add(5, y, "Questionable")
			add(6, y+5, "Injury/Illness - Hip;")
		}
	}
	if legacy {
		p.rotation = 90
	}
	return p
}

func TestInjuryLayout(t *testing.T) {
	legacy, err := parseInjuryPages([]injuryPage{injuryTable(true, 2)}, "legacy", time.Time{})
	require.NoError(t, err)
	require.Len(t, legacy.players, 2)
	a := legacy.players[1]
	require.Equal(t, "legacy", a.ReportFormat)
	require.Equal(t, "Indiana Pacers", a.Team)
	require.Equal(t, "Questionable", *a.PreviousStatus)
	require.Equal(t, "Player1 Example Jr.", a.PlayerName)
	require.Equal(t, "Example Jr., Player1", a.RawPlayerName)
	second := injuryPage{glyphs: []pdf.Text{
		{S: "InjuryReport:06/05/2507:30PMPage2of2"},
		{X: 620, Y: 510, S: "Strain"},
		{X: 320, Y: 480, S: "Oklahoma City Thunder"},
		{X: 620, Y: 480, S: "NOT YET SUBMITTED"},
	}}
	modern, err := parseInjuryPages([]injuryPage{injuryTable(false, 1), second}, "url", time.Time{})
	require.NoError(t, err)
	require.Len(t, modern.players, 1)
	require.Equal(t, "2025-06-05T23:30:00Z", modern.timestamp.Format(time.RFC3339))
	require.Equal(t, "Hip; Strain", *modern.players[0].Reason)
	require.Equal(t, "Injury/Illness", *modern.players[0].Category)
	second.glyphs[0].S = "InjuryReport:06/05/2509:30PMPage2of2"
	_, err = parseInjuryPages([]injuryPage{injuryTable(false, 1), second}, "url", time.Time{})
	require.ErrorContains(t, err, "url page 2")
	bad := injuryTable(true, 1)
	bad.glyphs[2].Y = 1
	_, err = parseInjuryPages([]injuryPage{bad}, "url", time.Time{})
	require.ErrorContains(t, err, "column position")
}

// Late 2019 reports add the previous status after the modern columns.
func TestInjuryTransitionalLayout(t *testing.T) {
	page := injuryPage{rotation: 90, glyphs: []pdf.Text{{S: "InjuryReport:11/20/1901:30PM"}}}
	add := func(col int, y float64, s string) {
		page.glyphs = append(page.glyphs, pdf.Text{X: -y, Y: float64(20 + 100*col), S: s})
	}
	for i, label := range transitionalColumns {
		add(i, -64, label)
	}
	for i, s := range []string{"11/20/2019", "07:00 (ET)", "NYK@PHI", "New York Knicks", "Barrett, RJ", "Available", "Injury/Illness - Left thumb; sprain", "Probable"} {
		add(i, -83, s)
	}
	for i, s := range []string{"Rabb, Ivan", "Out", "G League - Two-Way", "-"} {
		add(4+i, -101, s)
	}
	report, err := parseInjuryPages([]injuryPage{page}, "url", time.Time{})
	require.NoError(t, err)
	require.Len(t, report.players, 2)
	a := report.players[0]
	require.Equal(t, "transitional", a.ReportFormat)
	require.Equal(t, "Available", a.CurrentStatus)
	require.Equal(t, "Probable", *a.PreviousStatus)
	require.Equal(t, "Injury/Illness", *a.Category)
	require.Equal(t, "Left thumb; sprain", *a.Reason)
	require.Equal(t, "Injury/Illness - Left thumb; sprain", a.RawReason)
	require.Nil(t, report.players[1].PreviousStatus)
}

func TestInjuryBlankPage(t *testing.T) {
	blank := func(footer string) injuryPage {
		return injuryPage{rotation: 90, glyphs: []pdf.Text{{S: " "}, {S: "InjuryReport:12/17/1805:30PM"}, {S: footer}}}
	}
	report, err := parseInjuryPages([]injuryPage{injuryTable(true, 2), blank("Page2of")}, "url", time.Time{})
	require.NoError(t, err)
	require.Len(t, report.players, 2)
	_, err = parseInjuryPages([]injuryPage{injuryTable(true, 2), blank("UnknownPage2of")}, "url", time.Time{})
	require.ErrorContains(t, err, "unsupported injury report columns")
	_, err = parseInjuryPages([]injuryPage{blank("Page1of")}, "url", time.Time{})
	require.ErrorContains(t, err, "unsupported injury report columns")
}

func TestInjuryNames(t *testing.T) {
	for raw, want := range map[string]string{
		"Gilgeous-Alexander, Shai": "Shai Gilgeous-Alexander",
		"Porter Jr., Michael":      "Michael Porter Jr.",
		"Waters III, Lindy":        "Lindy Waters III",
		"McConnell, T.J.":          "T.J. McConnell",
		"O'Neale,  Royce":          "Royce O'Neale",
		"Luka Dončić":              "Luka Dončić",
		" Lively II, Dereck ":      "Dereck Lively II",
	} {
		require.Equal(t, want, playerName(raw))
	}
}

func TestInjuryEligibility(t *testing.T) {
	base := model.Injury{ReportFormat: "modern"}
	row := []string{"06/05/2025", "", "IND@OKC", "Pacers", "", "", "ALL PLAYERS AVAILABLE"}
	player, err := parseInjuryRow(&base, row)
	require.NoError(t, err)
	require.Nil(t, player)
	row[6] = "Injury/Illness"
	_, err = parseInjuryRow(&base, row)
	require.ErrorContains(t, err, "missing player")
	row[4] = "Example, Player"
	row[5] = "Injury/Illness"
	_, err = parseInjuryRow(&base, row)
	require.ErrorContains(t, err, "unexpected status")
	row[5] = "Out"
	player, err = parseInjuryRow(&base, row)
	require.NoError(t, err)
	require.Equal(t, "Player Example", player.PlayerName)
}

func BenchmarkInjuryLayout(b *testing.B) {
	first := injuryTable(false, 128)
	second := injuryPage{glyphs: []pdf.Text{{S: "InjuryReport:06/05/2507:30PMPage2of2"}, {X: 620, Y: 510, S: "Strain"}}}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := parseInjuryPages([]injuryPage{first, second}, "url", time.Time{}); err != nil {
			b.Fatal(err)
		}
	}
}
