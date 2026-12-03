package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseConfig(t *testing.T) {
	c, err := parseConfig(nil)
	if err != nil || c != defaultConfig() {
		t.Errorf("default %+v %v", c, err)
	}
	if c.currentEvery() != 15*time.Minute || c.forecastEvery() != time.Hour {
		t.Error("default intervals are 15 min and 60 min")
	}
	c, err = parseConfig(json.RawMessage(`{"source":"dwd","use_home_location":false,"current_minutes":10,"forecast_minutes":720}`))
	if err != nil || c.Source != sourceDWD || c.UseHome || c.CurrentMinutes != 10 || c.ForecastMinutes != 720 {
		t.Errorf("%+v %v", c, err)
	}
	for _, bad := range []string{`{"source":"x"}`, `{"current_minutes":9}`, `{"current_minutes":121}`, `{"forecast_minutes":29}`,
		`{"forecast_minutes":721}`, `[]`, `{"current_minutes":"a"}`} {
		if _, err := parseConfig(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
