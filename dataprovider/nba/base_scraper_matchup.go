package nba

import (
	"fmt"
	"net/url"

	"github.com/lightning-dabbler/sportscrape/util"
)

const (
	BaseURL = "https://www.nba.com/games"
)

var (
	ErrTooManyModules = fmt.Errorf("too many modules in matchup json response payload")
)

type BaseMatchupScraper struct {
	Scraper
	Date string
}

func (bms *BaseMatchupScraper) Init() {
	if bms.Date == "" {
		bms.initErr = fmt.Errorf("NBA date is required")
		return
	}
	// Validate Date in the form YYYY-MM-DD
	_, err := util.DateStrToTime(bms.Date)
	if err != nil {
		bms.initErr = fmt.Errorf("invalid NBA date %q: %w", bms.Date, err)
		return
	}
	bms.Scraper.Init()
}

func (bms *BaseMatchupScraper) URL() (string, error) {
	URL, err := url.Parse(BaseURL)
	if err != nil {
		return "", err
	}
	queryValues := URL.Query()
	queryValues.Add("date", bms.Date)
	URL.RawQuery = queryValues.Encode()
	return URL.String(), nil
}
