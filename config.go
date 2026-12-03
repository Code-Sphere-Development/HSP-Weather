package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Bounds and defaults of the configuration (plugin/schema.json). The free
// Open-Meteo tier allows far more requests, but the data only changes every
// 15 minutes (current) and hourly (forecast), so polling faster is pointless.
const (
	sourceOpenMeteo = "open_meteo"
	sourceDWD       = "dwd"

	defaultCurrentMinutes  = 15
	minCurrentMinutes      = 10
	maxCurrentMinutes      = 120
	defaultForecastMinutes = 60
	minForecastMinutes     = 30
	maxForecastMinutes     = 720
)

// config is the plugin configuration with defaults applied.
type config struct {
	Source          string // sourceOpenMeteo or sourceDWD
	UseHome         bool   // show the weather at the HomeSphere location
	CurrentMinutes  int
	ForecastMinutes int
}

func defaultConfig() config {
	return config{Source: sourceOpenMeteo, UseHome: true, CurrentMinutes: defaultCurrentMinutes, ForecastMinutes: defaultForecastMinutes}
}

func (c config) currentEvery() time.Duration  { return time.Duration(c.CurrentMinutes) * time.Minute }
func (c config) forecastEvery() time.Duration { return time.Duration(c.ForecastMinutes) * time.Minute }

// parseConfig validates the configuration; missing keys keep their default.
func parseConfig(raw json.RawMessage) (config, error) {
	c := defaultConfig()
	if len(raw) == 0 {
		return c, nil
	}
	var in struct {
		Source          *string `json:"source"`
		UseHome         *bool   `json:"use_home_location"`
		CurrentMinutes  *int    `json:"current_minutes"`
		ForecastMinutes *int    `json:"forecast_minutes"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return config{}, errors.New("configuration is not a JSON object of the expected shape")
	}
	if in.Source != nil {
		if *in.Source != sourceOpenMeteo && *in.Source != sourceDWD {
			return config{}, fmt.Errorf("configuration: source must be %q or %q", sourceOpenMeteo, sourceDWD)
		}
		c.Source = *in.Source
	}
	if in.UseHome != nil {
		c.UseHome = *in.UseHome
	}
	if p := in.CurrentMinutes; p != nil {
		if *p < minCurrentMinutes || *p > maxCurrentMinutes {
			return config{}, fmt.Errorf("configuration: current_minutes must be between %d and %d", minCurrentMinutes, maxCurrentMinutes)
		}
		c.CurrentMinutes = *p
	}
	if p := in.ForecastMinutes; p != nil {
		if *p < minForecastMinutes || *p > maxForecastMinutes {
			return config{}, fmt.Errorf("configuration: forecast_minutes must be between %d and %d", minForecastMinutes, maxForecastMinutes)
		}
		c.ForecastMinutes = *p
	}
	return c, nil
}
