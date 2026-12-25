package nba

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

type injuryPage struct {
	glyphs   []pdf.Text
	rotation int64
}

var (
	// Some rotated reports end with a page that only has a title and footer.
	blankPage    = regexp.MustCompile(`^Page[0-9]+of[0-9]*$`)
	reportHeader = regexp.MustCompile(`^InjuryReport:([0-9]{2}/[0-9]{2}/[0-9]{2})([0-9]{2}:[0-9]{2}[AP]M)`)

	modernColumns = []string{"GameDate", "GameTime", "Matchup", "Team", "PlayerName", "CurrentStatus", "Reason"}
	legacyColumns = []string{"GameDate", "GameTime", "Matchup", "Team", "PlayerName", "Category", "Reason", "CurrentStatus", "PreviousStatus"}
	// Reports from late 2019 changed columns several times before the modern
	// layout settled. All of them are reported as transitional.
	transitionalColumns = append(slices.Clone(modernColumns), "PreviousStatus")
	reasonFirstColumns  = []string{"GameDate", "GameTime", "Matchup", "Team", "PlayerName", "Reason", "CurrentStatus", "PreviousStatus"}
	// PreviousReason is not exported. Only four reports have it, and it
	// nearly always repeats the current reason.
	previousReasonColumns = append(slices.Clone(transitionalColumns), "PreviousReason")
	// Layouts are matched by prefix, so a longer layout must come first.
	injuryLayouts = []injuryLayout{
		{"legacy", legacyColumns},
		{"transitional", reasonFirstColumns},
		{"transitional", previousReasonColumns},
		{"transitional", transitionalColumns},
		{"modern", modernColumns},
	}
)

// All distances are PDF points. Older tables start about one point left of
// the header. Modern PDFs position words separately and omit space glyphs.
const (
	columnAllowance   = 2
	baselineTolerance = 1
	wordGap           = 1
)

type injuryLayout struct {
	format  string
	columns []string
}

type injuryRow struct {
	page  int
	cells []string
}

type reportLayout struct {
	timestamp time.Time
	layout    injuryLayout
	starts    []float64
	rows      []injuryRow
	cells     []strings.Builder
	rowPage   int
	prev      pdf.Text
	prevCol   int
}

func (t *reportLayout) finishRow() {
	if t.rowPage == 0 {
		return
	}
	row := injuryRow{page: t.rowPage, cells: make([]string, len(t.cells))}
	for i := range t.cells {
		row.cells[i] = strings.Join(strings.Fields(t.cells[i].String()), " ")
		t.cells[i].Reset()
	}
	t.rows = append(t.rows, row)
	t.rowPage = 0
}

// Compact the page for header detection, keeping the glyph index of each
// byte so the header labels also locate the columns on the page.
func (t *reportLayout) appendPage(p injuryPage, page, total int) error {
	rotated := p.rotation == 90
	if !rotated && p.rotation != 0 {
		return fmt.Errorf("unsupported rotation %d", p.rotation)
	}
	var compact strings.Builder
	compact.Grow(len(p.glyphs))
	offsets := make([]int, 0, len(p.glyphs))
	for i, g := range p.glyphs {
		if rotated {
			p.glyphs[i].X, p.glyphs[i].Y = g.Y, -g.X
		}
		s := strings.TrimSpace(g.S)
		compact.WriteString(s)
		for range len(s) {
			offsets = append(offsets, i)
		}
	}
	text := compact.String()
	match := reportHeader.FindStringSubmatch(text)
	if match == nil {
		return fmt.Errorf("missing injury report timestamp")
	}
	stamp, err := time.ParseInLocation("01/02/0603:04PM", match[1]+match[2], eastern)
	if err != nil {
		return err
	}
	if page > 1 && !stamp.Equal(t.timestamp) {
		return fmt.Errorf("inconsistent report timestamp")
	}
	t.timestamp = stamp.UTC()
	start := len(match[0])
	if !rotated {
		label := fmt.Sprintf("Page%dof%d", page, total)
		if !strings.HasPrefix(text[start:], label) {
			return fmt.Errorf("missing or inconsistent page label %s", label)
		}
		start += len(label)
	}
	if rotated && page > 1 && blankPage.MatchString(text[start:]) {
		return nil
	}
	layout := slices.IndexFunc(injuryLayouts, func(l injuryLayout) bool {
		return strings.HasPrefix(text[start:], strings.Join(l.columns, ""))
	})
	if layout >= 0 {
		columns := injuryLayouts[layout].columns
		if page > 1 && !slices.Equal(columns, t.layout.columns) {
			return fmt.Errorf("inconsistent report layout")
		}
		t.layout = injuryLayouts[layout]
		t.starts = t.starts[:0]
		for _, label := range columns {
			x := p.glyphs[offsets[start]].X - columnAllowance
			if len(t.starts) > 0 && x <= t.starts[len(t.starts)-1] {
				return fmt.Errorf("invalid column position for %s", label)
			}
			t.starts = append(t.starts, x)
			start += len(label)
		}
		if t.cells == nil {
			t.cells = make([]strings.Builder, len(columns))
		}
	} else if page == 1 || rotated || strings.Contains(text[start:], "GameDate") {
		return fmt.Errorf("unsupported injury report columns")
	}
	end := len(p.glyphs)
	if rotated {
		if footer := strings.LastIndex(text, "Page"); footer >= start {
			end = offsets[footer]
		}
	}
	first := offsets[start-1] + 1
	if first >= end {
		return fmt.Errorf("empty table page")
	}
	// NBA emits cells in column order within each logical row. Wrapped
	// reasons can begin above the player's baseline or continue on a new page.
	for _, g := range p.glyphs[first:end] {
		if g.S == "" {
			continue
		}
		col := sort.SearchFloat64s(t.starts, g.X) - 1
		if col < 0 {
			if strings.TrimSpace(g.S) != "" {
				return fmt.Errorf("text outside table at x=%g", g.X)
			}
			continue
		}
		if col < t.prevCol {
			t.finishRow()
		}
		if t.rowPage == 0 {
			t.rowPage = page
		}
		cell := &t.cells[col]
		if cell.Len() > 0 && (math.Abs(g.Y-t.prev.Y) > baselineTolerance || (!rotated && g.X-t.prev.X-t.prev.W > wordGap)) {
			cell.WriteByte(' ')
		}
		cell.WriteString(g.S)
		t.prevCol, t.prev = col, g
	}
	return nil
}
