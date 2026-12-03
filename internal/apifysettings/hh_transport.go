package apifysettings

import (
	"encoding/json"
	"net/url"

	"itmap/internal/integrations/apify"
)

const HHRSSPilotEmployer = "3529"

func HHRSSPilotSource(source string) bool {
	input, err := apify.HHInput(source, apify.HHOptions{MoscowFilter: true})
	if err != nil {
		return false
	}
	u, err := url.Parse(input.StartURL)
	return err == nil && u.Path == "/search/vacancy" && u.Query().Get("employer_id") == HHRSSPilotEmployer
}

func (s HHSource) UsesRSS() bool {
	var config struct {
		Transport string `json:"hhTransport"`
	}
	return HHRSSPilotSource(s.URL) && json.Unmarshal(s.Config, &config) == nil && config.Transport == "rss"
}
