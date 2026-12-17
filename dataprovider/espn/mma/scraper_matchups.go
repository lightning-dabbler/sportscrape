package mma

import (
	"fmt"
	"net/http"
	"time"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/dataprovider/espn/mma/jsonresponse"
	"github.com/lightning-dabbler/sportscrape/dataprovider/espn/mma/model"
)

const ESPNMMAEventsFeedURL = "https://www.espn.com/mma/schedule/_/year/%s/league/%s"

type ESPNMMAMatchupScraper struct {
	pageClient
	Timeout        time.Duration
	NetworkHeaders http.Header
	Debug          bool
	Year           string
	League         string
	// FetchAttempts includes the first request. Non-positive values use DefaultFetchAttempts.
	FetchAttempts int
	// FetchRetryBackoff is the delay between retry attempts.
	// <= 0 retries without a delay.
	FetchRetryBackoff time.Duration
}

func (m *ESPNMMAMatchupScraper) Init() {
	m.pageClient.init(m.Timeout, m.NetworkHeaders, m.Debug)
}

func (m *ESPNMMAMatchupScraper) Scrape() sportscrape.MatchupOutput[model.Matchup] {
	url := fmt.Sprintf(ESPNMMAEventsFeedURL, m.Year, m.League)

	if m.Year == "" || (m.League != "ufc" && m.League != "pfl") || m.Timeout <= 0 {
		return sportscrape.MatchupOutput[model.Matchup]{Error: fmt.Errorf("ESPN schedule requires a year, a valid league and a positive timeout")}
	}
	payload, err := m.fetch(url, m.FetchAttempts, m.FetchRetryBackoff)
	var data jsonresponse.ESPNMMASchedule
	if err == nil {
		err = decodeSchedule(payload, &data)
	}
	if err != nil {
		return sportscrape.MatchupOutput[model.Matchup]{Context: sportscrape.MatchupContext{Errors: 1}, Error: err}
	}
	data.PullTime = time.Now()
	return sportscrape.MatchupOutput[model.Matchup]{Output: data.GetScrapableMatchup()}
}

func (m *ESPNMMAMatchupScraper) Feed() sportscrape.Feed {
	if m.League == "ufc" {
		return sportscrape.ESPNUFCMatchups
	} else if m.League == "pfl" {
		return sportscrape.ESPNPFLMatchups
	}
	return ""
}

func (m *ESPNMMAMatchupScraper) Provider() sportscrape.Provider {
	return sportscrape.ESPNMMA
}
