//go:build unit

package feed

import (
	"context"
	"os"
	"testing"

	"github.com/lightning-dabbler/sportscrape/cmd/sportscrape/internal/exporters"
	"github.com/lightning-dabbler/sportscrape/dataprovider/nba/model"
	"github.com/stretchr/testify/require"
	"github.com/xitongsys/parquet-go-source/local"
	"github.com/xitongsys/parquet-go/reader"
)

func TestNBAInjuryFlags(t *testing.T) {
	for _, tc := range []struct {
		date, end     string
		latest, valid bool
	}{
		{"", "", true, true}, {"", "", false, false}, {"", "2025-06-05", false, false},
		{"2025-06-05", "", true, false}, {"2025-06-05", "", false, true},
		{"2025-06-05", "2025-06-06", false, true}, {"2025-06-05", "2025-06-04", false, false},
		{"2025-06-31", "", false, false}, {"2025-06-05", "invalid", false, false},
	} {
		e := NBAExtractor{Feed: "injuries", Date: tc.date, EndDate: tc.end, Latest: tc.latest, Format: "jsonl"}
		require.Equal(t, tc.valid, e.ValidateFeed() == nil, tc)
	}
}

func TestNBAInjuryExports(t *testing.T) {
	name := "Tony Bradley"
	previous := "Questionable"
	rows := []model.Injury{{PlayerName: name, TeamID: 1610612754, PreviousStatus: &previous}, {PlayerName: name}}
	for _, format := range []string{"jsonl", "parquet"} {
		path := t.TempDir() + "/injuries." + format
		require.NoError(t, exporters.BuildAndWrite(context.Background(), path, format, exporters.S3Config{}, rows))
		if format == "jsonl" {
			b, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Contains(t, string(b), `"previous_status":null`)
			continue
		}
		f, err := local.NewLocalFileReader(path)
		require.NoError(t, err)
		defer f.Close()
		r, err := reader.NewParquetReader(f, new(model.Injury), 1)
		require.NoError(t, err)
		defer r.ReadStop()
		got := make([]model.Injury, len(rows))
		require.NoError(t, r.Read(&got))
		require.Equal(t, rows, got)
	}
}
