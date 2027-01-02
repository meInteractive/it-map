package apifysettings

import (
	"encoding/json"
	"net/url"

	"itmap/internal/integrations/apify"
)

// HHRSSSourceEmployer returns the employer ID from a validated HH listing URL.
func HHRSSSourceEmployer(source string) string {
	input, err := apify.HHInput(source, apify.HHOptions{MoscowFilter: true})
	if err != nil {
		return ""
	}
	u, err := url.Parse(input.StartURL)
	if err != nil || u.Path != "/search/vacancy" {
		return ""
	}
	return u.Query().Get("employer_id")
}

func (s HHSource) UsesRSS() bool {
	var config struct {
		Transport string `json:"hhTransport"`
	}
	return HHRSSSourceEmployer(s.URL) != "" && json.Unmarshal(s.Config, &config) == nil && config.Transport == "rss"
}
