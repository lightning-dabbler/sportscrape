//go:build unit

package nba

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type injuryTransport func(*http.Request) (int, []byte)

func (f injuryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	code, b := f(r)
	return &http.Response{Request: r, StatusCode: code, Status: http.StatusText(code), Body: io.NopCloser(bytes.NewReader(b))}, nil
}

// Create a minimal text-only PDF in memory to exercise decoding and HTTP
// retrieval without checking in any NBA documents.
func injuryPDF(body string) []byte {
	var b bytes.Buffer
	fmt.Fprintln(&b, "%PDF-1.4")
	text := "BT /F1 9 Tf 20 530 Td (InjuryReport:02/10/2605:30PM) Tj 0 -10 Td (Page1of1) Tj "
	line := func(x, y int, s string) {
		text += fmt.Sprintf("1 0 0 1 %d %d Tm (%s) Tj ", x, y, s)
	}
	for i, s := range modernColumns {
		line(20+i*100, 490, s)
	}
	line(20, 470, "02/11/2026")
	line(220, 470, "IND@NYK")
	line(320, 470, "Pacers")
	line(620, 470, body)
	text += "ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 800 600] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text),
	}
	var offsets []int
	for i, v := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, v)
	}
	start := b.Len()
	fmt.Fprint(&b, "xref\n0 6\n0000000000 65535 f \n")
	for _, n := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", start)
	return b.Bytes()
}

func TestInjuryNoticeRange(t *testing.T) {
	var logs strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	data := injuryPDF("NOT YET SUBMITTED")
	s := NewInjuriesScraper(WithInjuriesDate("2026-02-09"), WithInjuriesEndDate("2026-02-10"))
	s.Init()
	defer s.Close()
	s.reportInterval = 0
	var attempts, previous int
	s.client.Transport = injuryTransport(func(r *http.Request) (int, []byte) {
		if strings.Contains(r.URL.Path, "2026-02-09") {
			previous++
		}
		if strings.HasSuffix(r.URL.Path, "2026-02-10_05_30PM.pdf") {
			attempts++
			if attempts == 1 {
				return 503, nil
			}
			return 200, data
		}
		return 404, nil
	})
	out := s.Scrape()
	require.NoError(t, out.Error)
	require.Equal(t, 96, previous)
	require.Equal(t, 2, attempts)
	require.Empty(t, out.Output)
	require.Zero(t, out.Context.Skips)
	require.Zero(t, out.Context.Errors)
	require.Equal(t, 1, strings.Count(logs.String(), "Retrieved NBA injury report"))
	require.Contains(t, logs.String(), "2026-02-10_05_30PM.pdf report_timestamp=2026-02-10T22:30:00.000Z players=0")
	require.Equal(t, 191, strings.Count(logs.String(), "No NBA injury report at this time slot"))
	require.Contains(t, logs.String(), `2026-02-09_12_00AM.pdf status="Not Found"`)
}

func TestInjuryArchiveFailures(t *testing.T) {
	s := NewInjuriesScraper(WithInjuriesDate("2025-06-05"))
	s.Init()
	defer s.Close()
	s.reportInterval = 0
	s.client.Transport = injuryTransport(func(*http.Request) (int, []byte) { return 403, nil })
	require.ErrorContains(t, s.Scrape().Error, "blocking requests: Forbidden")
	s.client.Transport = injuryTransport(func(*http.Request) (int, []byte) { return 200, []byte("invalid") })
	require.Error(t, s.Scrape().Error)
	_, err := latestReportURL([]byte("no reports"))
	require.Error(t, err)
	url, err := latestReportURL([]byte("Injury-Report_2026-02-10_11_45PM.pdf Injury-Report_2026-02-11_12_00AM.pdf"))
	require.NoError(t, err)
	require.Equal(t, reportBase+"Injury-Report_2026-02-11_12_00AM.pdf", url)
}

func TestInjuryDatesWithoutReports(t *testing.T) {
	game := func(league, season string) []byte {
		card := scheduleCard("0022400001", "GSW", "UTA", "2025-06-05T23:00:00Z")
		card = strings.Replace(card, `"seasonType":"Regular Season"`, fmt.Sprintf(`"leagueId":%q,"seasonType":%q`, league, season), 1)
		return schedulePage(card)
	}
	// The 2026 All-Star tournament had two games between the same teams.
	allStar := bytes.Replace(game("00", "All-Star"), []byte(`"cards":[`), []byte(`"cards":[`+strings.Replace(scheduleCard("0022400002", "GSW", "UTA", "2025-06-05T22:00:00Z"), `"seasonType":"Regular Season"`, `"leagueId":"00","seasonType":"All-Star"`, 1)+","), 1)
	for name, tc := range map[string]struct {
		games map[string][]byte
		want  string
	}{
		"no games":          {nil, ""},
		"summer league":     {map[string][]byte{"2025-06-05": game("15", "Summer League")}, ""},
		"preseason":         {map[string][]byte{"2025-06-05": game("00", "Preseason")}, ""},
		"all-star":          {map[string][]byte{"2025-06-05": allStar}, ""},
		"two days later":    {map[string][]byte{"2025-06-08": game("00", "Playoffs")}, ""},
		"game that day":     {map[string][]byte{"2025-06-05": game("00", "Playoffs")}, "scheduled on 2025-06-05"},
		"game the next day": {map[string][]byte{"2025-06-07": game("00", "Playoffs")}, "scheduled on 2025-06-07"},
		"schedule error":    {map[string][]byte{"2025-06-06": []byte("invalid")}, "NBA schedule for 2025-06-06"},
	} {
		t.Run(name, func(t *testing.T) {
			isolatedSite(t)
			s := NewInjuriesScraper(WithInjuriesDate("2025-06-05"), WithInjuriesEndDate("2025-06-06"))
			s.FetchAttempts = 1
			s.Init()
			defer s.Close()
			s.reportInterval = 0
			s.client.Transport = injuryTransport(func(r *http.Request) (int, []byte) {
				if strings.HasPrefix(r.URL.String(), reportBase) {
					return 404, nil
				}
				body := tc.games[r.URL.Query().Get("date")]
				if body == nil {
					body = schedulePage()
				}
				// Later dates use the JSON route, which returns only the props.
				if strings.HasPrefix(r.URL.Path, "/_next/data/") {
					_, body, _ = bytes.Cut(body, []byte(`"props":`))
					body = bytes.TrimSuffix(body, []byte("}</script>"))
				}
				return 200, body
			})
			out := s.Scrape()
			require.Empty(t, out.Output)
			if tc.want == "" {
				require.NoError(t, out.Error)
				return
			}
			require.ErrorContains(t, out.Error, "no accessible")
			require.ErrorContains(t, out.Error, tc.want)
		})
	}
}

func TestInjuryFutureDates(t *testing.T) {
	now := time.Now().In(eastern)
	today, future := now.Format(time.DateOnly), now.AddDate(0, 0, 2).Format(time.DateOnly)
	require.ErrorContains(t, NewInjuriesScraper(WithInjuriesDate(future)).Validate(), future+" is in the future")
	_, end, err := NewInjuriesScraper(WithInjuriesDate("2025-06-05"), WithInjuriesEndDate(future)).dateRange()
	require.NoError(t, err)
	require.Equal(t, today, end.Format(time.DateOnly))
}

func TestInjuryReportFilenames(t *testing.T) {
	for _, tc := range []struct {
		date              string
		hourly, quarterly bool
		count             int
	}{
		{"2025-12-21", true, false, 24},
		{"2025-12-22", true, true, 120},
		{"2025-12-23", false, true, 96},
	} {
		d, err := time.Parse(time.DateOnly, tc.date)
		require.NoError(t, err)
		urls := reportURLs(d)
		require.Len(t, urls, tc.count)
		if tc.hourly {
			require.Contains(t, urls, reportBase+"Injury-Report_"+tc.date+"_12AM.pdf")
		}
		if tc.quarterly {
			require.Contains(t, urls, reportBase+"Injury-Report_"+tc.date+"_11_45PM.pdf")
		}
	}
}

func TestInjuryGarbledReport(t *testing.T) {
	s := NewInjuriesScraper(WithInjuriesDate("2019-11-13"))
	s.Init()
	defer s.Close()
	s.reportInterval = 0
	requests := 0
	s.client.Transport = injuryTransport(func(r *http.Request) (int, []byte) {
		requests++
		require.NotEqual(t, garbledReport, r.URL.String())
		return 404, nil
	})
	d, err := time.Parse(time.DateOnly, s.Date)
	require.NoError(t, err)
	urls := reportURLs(d)
	require.Contains(t, urls, garbledReport)
	_, retrieved, skipped, err := s.reports(urls, s.Date)
	require.NoError(t, err)
	require.Zero(t, retrieved)
	require.Equal(t, 1, skipped)
	require.Equal(t, 23, requests)
	require.Equal(t, 1, s.Scrape().Context.Skips)
}
