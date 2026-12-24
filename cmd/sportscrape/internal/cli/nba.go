package cli

import (
	"fmt"

	"github.com/lightning-dabbler/sportscrape/cmd/sportscrape/internal/feed"
	"github.com/lightning-dabbler/sportscrape/cmd/sportscrape/internal/shared"

	"github.com/spf13/cobra"
)

func CreateNBACmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "nba",
		Short: "Extract NBA data from nba.com",
		Long:  "Extract NBA data from nba.com",
		RunE: func(cmd *cobra.Command, args []string) error {
			return shared.Run(cmd, "nba", "")
		},
	}
	cmd.Flags().IntP("concurrency", "c", 1, fmt.Sprintf("Max number of concurrent goroutines. Dependent on data feed (%s)", feed.NBAConcurrencyOptions))
	cmd.Flags().String("feed", "", fmt.Sprintf("The data feed to extract. Options: %s", feed.NBAOptions))
	shared.EmbedDateFlag(cmd)
	cmd.Flags().Lookup("date").Usage = "YYYY-MM-DD game date, or Eastern publication date for injuries."
	shared.EmbedEndDateFlag(cmd)
	cmd.Flags().Lookup("end-date").Usage = "Inclusive last Eastern publication date for injuries. Requires --date."
	cmd.Flags().Bool("latest", false, "Retrieve the latest published NBA injury report.")
	shared.EmbedTimeoutFlag(cmd)
	cmd.Flags().Lookup("timeout").Usage = "HTTP timeout per fetch attempt in seconds, including deployment discovery."
	shared.EmbedFetchRetryFlags(cmd)
	cmd.Flags().Lookup("fetch-retry-backoff").Usage = "Retry delay in seconds (0 retries immediately). Box scores double this initial delay per retry with ±20% jitter, capped at 60 seconds. Server-provided retry delays take precedence."
	shared.EmbedDestinationFlag(cmd)
	shared.EmbedFileFormatFlag(cmd)
	shared.EmbedParquetFlags(cmd)
	shared.EmbedS3Flags(cmd)

	return cmd
}
