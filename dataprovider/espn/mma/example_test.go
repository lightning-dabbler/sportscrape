package mma_test

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/lightning-dabbler/sportscrape/dataprovider/espn/mma"
	"github.com/lightning-dabbler/sportscrape/dataprovider/espn/mma/model"
	"github.com/lightning-dabbler/sportscrape/runner"
)

// Example for mma.ESPNMMAMatchupScraper
func ExampleESPNMMAMatchupScraper() {
	matchuprunner := runner.NewMatchupRunner(
		runner.MatchupRunnerConfig[model.Matchup]{
			Scraper: &mma.ESPNMMAMatchupScraper{
				Year:    "2024",
				League:  "ufc",
				Timeout: time.Second * 10,
			},
		},
	)

	matchups, err := matchuprunner.Run()
	if err != nil {
		panic(err)
	}
	for _, matchup := range matchups {
		jsonBytes, err := json.MarshalIndent(matchup, "", "  ")
		if err != nil {
			log.Fatalf("Error marshaling to JSON: %v\n", err)
		}
		fmt.Println(string(jsonBytes))
	}
}

// Example for mma.ESPNMMAFightDetailsScraper
func ExampleESPNMMAFightDetailsScraper() {
	matchupscraper := &mma.ESPNMMAMatchupScraper{
		Year:    "2024",
		League:  "ufc",
		Timeout: time.Second * 10,
	}
	matchuprunner := runner.NewMatchupRunner(
		runner.MatchupRunnerConfig[model.Matchup]{
			Scraper: matchupscraper,
		},
	)
	result, err := matchuprunner.Run()
	if err != nil {
		panic(err)
	}

	eventRunner := runner.NewEventDataRunner(
		runner.EventDataRunnerConfig[model.Matchup, model.FightDetails]{
			Scraper: &mma.ESPNMMAFightDetailsScraper{
				League:  "ufc",
				Timeout: 10 * time.Second},
		},
	)

	fightDetails, err := eventRunner.Run(result[:min(10, len(result))])
	if err != nil {
		panic(err)
	}
	for _, fight := range fightDetails {
		jsonBytes, err := json.MarshalIndent(fight, "", "  ")
		if err != nil {
			log.Fatalf("Error marshaling to JSON: %v\n", err)
		}
		fmt.Println(string(jsonBytes))
	}
}
