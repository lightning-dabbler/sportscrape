package mma

import (
	"fmt"
	"net/http"
	"time"

	"github.com/lightning-dabbler/sportscrape"
	"github.com/lightning-dabbler/sportscrape/dataprovider/espn/mma/jsonresponse"
	"github.com/lightning-dabbler/sportscrape/dataprovider/espn/mma/model"
)

// https://www.espn.com/mma/fightcenter/_/id/600040033/league/ufc
const ESPNMMAEventURL = "https://www.espn.com/mma/fightcenter/_/id/%s/league/%s"

type ESPNMMAFightDetailsScraper struct {
	pageClient
	Timeout        time.Duration
	NetworkHeaders http.Header
	Debug          bool
	League         string //ufc or PFL
	// FetchAttempts includes the first request. Non-positive values use DefaultFetchAttempts.
	FetchAttempts int
	// FetchRetryBackoff is the delay between retry attempts.
	// <= 0 retries without a delay.
	FetchRetryBackoff time.Duration
}

func (e *ESPNMMAFightDetailsScraper) Init() {
	e.pageClient.init(e.Timeout, e.NetworkHeaders, e.Debug)
}

func (e *ESPNMMAFightDetailsScraper) Scrape(matchup model.Matchup) sportscrape.EventDataOutput[model.FightDetails] {
	url := fmt.Sprintf(ESPNMMAEventURL, matchup.EventID, e.League)

	out := sportscrape.EventDataOutput[model.FightDetails]{Context: sportscrape.EventDataContext{
		EventTime: matchup.EventTime,
		EventID:   matchup.EventID,
		URL:       url,
		AwayID:    "NA/Multiple",
		AwayTeam:  "NA/Multiple",
		HomeID:    "NA/Multiple",
		HomeTeam:  "NA/Multiple",
	}}
	if matchup.EventID == "" || (e.League != "ufc" && e.League != "pfl") || e.Timeout <= 0 {
		out.Error = fmt.Errorf("ESPN fight details require an event ID, a valid league and a positive timeout")
		return out
	}
	body, err := e.fetch(url, e.FetchAttempts, e.FetchRetryBackoff)
	if err != nil {
		out.Error = err
		return out
	}
	var data jsonresponse.ESPNEventData
	if err := decodeCard(body, &data); err != nil {
		out.Error = err
		return out
	}
	data.PullTime = time.Now()
	out.Context.PullTimestamp = data.PullTime
	out.Output = data.GetFightDetails(matchup)
	return out
}

func (e *ESPNMMAFightDetailsScraper) Feed() sportscrape.Feed {
	switch e.League {
	case "ufc":
		return sportscrape.ESPNUFCFightDetails
	case "pfl":
		return sportscrape.ESPNPFLFightDetails
	default:
		return ""
	}
}

func (e *ESPNMMAFightDetailsScraper) Provider() sportscrape.Provider {
	return sportscrape.ESPNMMA
}
