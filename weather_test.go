package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

var contractConditions = []string{"clear", "partly_cloudy", "cloudy", "fog", "drizzle", "rain", "heavy_rain", "freezing_rain",
	"snow", "sleet", "showers", "snow_showers", "thunderstorm", "hail", "windy", "unknown"}

func TestWMOCondition(t *testing.T) {
	tests := map[int]string{
		0: "clear", 1: "clear", 2: "partly_cloudy", 3: "cloudy", 45: "fog", 48: "fog",
		51: "drizzle", 53: "drizzle", 55: "drizzle", 56: "freezing_rain", 57: "freezing_rain",
		61: "rain", 63: "rain", 65: "heavy_rain", 66: "freezing_rain", 67: "freezing_rain",
		71: "snow", 73: "snow", 75: "snow", 77: "snow", 80: "showers", 81: "showers", 82: "heavy_rain",
		85: "snow_showers", 86: "snow_showers", 95: "thunderstorm", 96: "hail", 99: "hail",
		4: "unknown", 100: "unknown", -1: "unknown",
	}
	valid := map[string]bool{}
	for _, c := range contractConditions {
		valid[c] = true
	}
	for code, want := range tests {
		if got := wmoCondition(code); got != want {
			t.Errorf("wmoCondition(%d) = %s, want %s", code, got, want)
		}
	}
	for code := -2; code < 120; code++ { // every result is a condition of the contract
		if c := wmoCondition(code); !valid[c] {
			t.Errorf("code %d: %q is not a condition of the contract", code, c)
		}
	}
	for c := range conditionLabels {
		if !valid[c] {
			t.Errorf("label for unknown condition %s", c)
		}
	}
	if len(conditionLabels) != len(contractConditions) {
		t.Errorf("%d labels, want %d", len(conditionLabels), len(contractConditions))
	}
}

func TestWindy(t *testing.T) {
	wind := func(v float64) *float64 { return &v }
	if got := withWind("clear", wind(45), windyCurrent); got != "windy" {
		t.Errorf("clear at 45 km/h = %s", got)
	}
	if got := withWind("clear", wind(20), windyCurrent); got != "clear" {
		t.Errorf("clear at 20 km/h = %s", got)
	}
	if got := withWind("rain", wind(80), windyCurrent); got != "rain" {
		t.Errorf("rain stays rain, got %s", got)
	}
	if got := withWind("clear", nil, windyCurrent); got != "clear" {
		t.Errorf("no wind data = %s", got)
	}
}

func fetchFull(t *testing.T, api *fakeAPI, source string) weatherData {
	t.Helper()
	d, err := api.client().fetch(context.Background(), source, 48.137, 11.575, true)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestParseCurrentDailyHourly(t *testing.T) {
	api := newAPI(t)
	d := fetchFull(t, api, sourceOpenMeteo)
	c := d.Cur
	if *c.Temperature != 7.4 || *c.Humidity != 81 || *c.Apparent != 4.9 || *c.WindSpeed != 14.2 || *c.WindGust != 30.1 ||
		*c.WindBearing != 240 || *c.Pressure != 1012.34 || *c.UV != 1.0 || !c.IsDay || c.Condition != "rain" {
		t.Errorf("current = %+v", c)
	}
	if got := c.Time.Format(time.RFC3339); got != "2026-12-03T10:15:00+01:00" {
		t.Errorf("current time %s", got)
	}
	fc := d.Forecast
	if len(fc.Daily) != 7 || len(fc.Hourly) != 168 {
		t.Fatalf("daily %d hourly %d", len(fc.Daily), len(fc.Hourly))
	}
	e := fc.Daily[0]
	if e.Date != "2026-12-03" || e.Condition != "rain" || *e.TempMax != 8.1 || *e.TempMin != 2.3 || *e.PrecipProb != 80 ||
		*e.PrecipSum != 4.2 || *e.WindSpeedMx != 25 || e.Sunrise != "2026-12-03T08:00:00+01:00" || e.Sunset != "2026-12-03T16:20:00+01:00" {
		t.Errorf("daily[0] = %+v", e)
	}
	h := fc.Hourly[10]
	if h.Time.Format(time.RFC3339) != "2026-12-03T10:00:00+01:00" || h.Condition != "cloudy" || !h.IsDay || *h.PrecipProb != 40 {
		t.Errorf("hourly[10] = %+v", h)
	}
	if fc.Hourly[3].IsDay {
		t.Error("03:00 is not day")
	}
}

func TestRequestShape(t *testing.T) {
	api := newAPI(t)
	fetchFull(t, api, sourceOpenMeteo)
	r := api.last()
	if r.URL.Path != "/v1/forecast" {
		t.Errorf("path %s", r.URL.Path)
	}
	if ua := r.Header.Get("User-Agent"); ua != "HomeSphere-Weather/"+version {
		t.Errorf("User-Agent %q", ua)
	}
	q := r.URL.Query()
	if q.Get("latitude") != "48.1370" || q.Get("longitude") != "11.5750" || q.Get("timezone") != "auto" || q.Get("forecast_days") != "7" {
		t.Errorf("query %v", q)
	}
	for _, unit := range []string{"temperature_unit", "wind_speed_unit", "precipitation_unit"} {
		if q.Has(unit) { // the API defaults are the contract's units: °C, km/h, mm
			t.Errorf("%s must stay at its default", unit)
		}
	}
	fetchFull(t, api, sourceDWD)
	if api.last().URL.Path != "/v1/dwd-icon" {
		t.Errorf("DWD path %s", api.last().URL.Path)
	}
	if _, err := api.client().fetch(context.Background(), sourceOpenMeteo, 48.137, 11.575, false); err != nil {
		t.Fatal(err)
	}
	if q := api.last().URL.Query(); q.Get("hourly") != "" || q.Get("daily") != "" || q.Get("current") == "" {
		t.Errorf("a current-only request asked for %v", q)
	}
}

func TestFetchErrors(t *testing.T) {
	api := newAPI(t)
	c := api.client()
	if _, err := c.fetch(context.Background(), sourceOpenMeteo, 999, 0, false); err == nil || !strings.Contains(err.Error(), "Latitude") {
		t.Errorf("API error reason not reported: %v", err)
	}
	api.setFail(true)
	if _, err := c.fetch(context.Background(), sourceOpenMeteo, 1, 1, false); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("err = %v", err)
	}
	for name, body := range map[string]omResponse{
		"no current": {},
		"bad time":   {Current: &omCurrent{Time: "yesterday"}},
	} {
		if _, err := parseResponse(body, false); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := parseResponse(omResponse{Error: true, Reason: "x"}, false); err == nil {
		t.Error("error flag ignored")
	}
}

// The contract: state keys, attribute keys, forecast entry keys, units.
func TestContractShape(t *testing.T) {
	api := newAPI(t)
	h, s := newHandler(t, api, `{}`, true)
	refreshAll(h)
	id := "weather-home"
	dev, ok := s.device(id)
	if !ok {
		t.Fatal("no home device")
	}
	var wcap pluginsdk.Capability
	for _, c := range dev.Capabilities {
		if c.Key == "weather" {
			wcap = c
		}
	}
	if wcap.Type != pluginsdk.TypeSensor || wcap.ExternalID != id+"/weather" {
		t.Fatalf("weather capability %+v", wcap)
	}
	st := s.state(id + "/weather")
	if st.avail != pluginsdk.Available {
		t.Fatalf("availability %s", st.avail)
	}
	for _, k := range []string{"value", "temperature", "apparent_temperature", "humidity", "wind_speed", "wind_gust", "wind_bearing",
		"pressure", "precipitation", "uv_index", "is_day", "updated_at"} {
		if _, ok := st.reported[k]; !ok {
			t.Errorf("state lacks %s", k)
		}
	}
	if len(st.reported) != 12 {
		t.Errorf("state has %d keys: %v", len(st.reported), st.reported)
	}
	want := map[string]any{"value": "rain", "temperature": 7.4, "apparent_temperature": 4.9, "humidity": 81.0, "wind_speed": 14.2,
		"wind_gust": 30.1, "wind_bearing": 240.0, "pressure": 1012.3, "precipitation": 0.0, "uv_index": 1.0, "is_day": true,
		"updated_at": "2026-12-03T10:15:00+01:00"}
	for k, v := range want {
		if st.reported[k] != v {
			t.Errorf("state %s = %v, want %v", k, st.reported[k], v)
		}
	}
	a := wcap.Attributes
	for _, k := range []string{"weather_contract", "value_labels", "forecast_daily", "forecast_hourly", "location_name", "attribution"} {
		if _, ok := a[k]; !ok {
			t.Errorf("attributes lack %s", k)
		}
	}
	if a["weather_contract"] != 1 || a["location_name"] != "Zuhause" || a["attribution"] != "Wetterdaten: Open-Meteo.com (CC BY 4.0)" {
		t.Errorf("attributes %v", a)
	}
	// Through JSON, as the core sees it.
	raw, _ := json.Marshal(a)
	var attrs map[string]any
	_ = json.Unmarshal(raw, &attrs)
	labels := attrs["value_labels"].(map[string]any)
	for _, c := range contractConditions {
		if labels[c] == nil || labels[c] == "" {
			t.Errorf("no label for %s", c)
		}
	}
	if labels["rain"] != "Regen" {
		t.Errorf("rain label %v", labels["rain"])
	}
	daily := attrs["forecast_daily"].([]any)
	if len(daily) != 7 {
		t.Fatalf("%d daily entries", len(daily))
	}
	for _, k := range []string{"date", "condition", "temp_max", "temp_min", "precipitation_probability", "precipitation_sum", "wind_speed_max", "sunrise", "sunset"} {
		if _, ok := daily[0].(map[string]any)[k]; !ok {
			t.Errorf("daily entry lacks %s", k)
		}
	}
	if len(daily[0].(map[string]any)) != 9 {
		t.Errorf("daily entry keys: %v", daily[0])
	}
	d0 := daily[0].(map[string]any)
	if d0["date"] != "2026-12-03" || d0["condition"] != "rain" || d0["temp_max"] != 8.1 || d0["precipitation_probability"] != 80.0 || d0["sunrise"] != "2026-12-03T08:00:00+01:00" {
		t.Errorf("daily[0] = %v", d0)
	}
	hourly := attrs["forecast_hourly"].([]any)
	if len(hourly) != 24 {
		t.Fatalf("%d hourly entries", len(hourly))
	}
	h0 := hourly[0].(map[string]any)
	for _, k := range []string{"time", "condition", "temperature", "precipitation_probability", "is_day"} {
		if _, ok := h0[k]; !ok {
			t.Errorf("hourly entry lacks %s", k)
		}
	}
	if len(h0) != 5 || h0["time"] != "2026-12-03T10:00:00+01:00" || h0["condition"] != "cloudy" {
		t.Errorf("hourly[0] = %v", h0)
	}
	if hourly[23].(map[string]any)["time"] != "2026-12-04T09:00:00+01:00" {
		t.Errorf("hourly[23] = %v", hourly[23])
	}
	valid := map[string]bool{}
	for _, c := range contractConditions {
		valid[c] = true
	}
	for _, e := range daily {
		if !valid[e.(map[string]any)["condition"].(string)] {
			t.Errorf("condition %v", e)
		}
	}
}

func TestSensorsAndBinarySensors(t *testing.T) {
	api := newAPI(t)
	h, s := newHandler(t, api, `{}`, true)
	refreshAll(h)
	id := "weather-home/"
	dev, _ := s.device("weather-home")
	units := map[string]string{}
	hints := map[string]string{}
	types := map[string]string{}
	for _, c := range dev.Capabilities {
		types[c.Key] = c.Type
		hints[c.Key] = c.DisplayHint
		if u, ok := c.Attributes["unit"].(string); ok {
			units[c.Key] = u
		}
	}
	wantUnits := map[string]string{"temperature": "°C", "apparent_temperature": "°C", "humidity": "%", "wind_speed": "km/h",
		"wind_gust": "km/h", "pressure": "hPa", "precipitation": "mm", "rain_probability": "%", "temp_max": "°C", "temp_min": "°C"}
	for k, u := range wantUnits {
		if units[k] != u {
			t.Errorf("unit of %s = %q, want %q", k, units[k], u)
		}
	}
	if _, ok := units["uv_index"]; ok {
		t.Error("the UV index has no unit")
	}
	if hints["temperature"] != "temperature" || hints["humidity"] != "humidity" || hints["weather"] != "" {
		t.Errorf("hints %v", hints)
	}
	for _, k := range []string{"rain_soon", "frost_tonight"} {
		if types[k] != pluginsdk.TypeBinarySensor {
			t.Errorf("%s is %s", k, types[k])
		}
	}
	if len(dev.Capabilities) != 18 {
		t.Errorf("%d capabilities", len(dev.Capabilities))
	}
	values := map[string]float64{"temperature": 7.4, "apparent_temperature": 4.9, "humidity": 81, "wind_speed": 14.2, "wind_gust": 30.1,
		"pressure": 1012.3, "precipitation": 0, "uv_index": 1, "rain_probability": 80, "temp_max": 8.1, "temp_min": 2.3,
		"wind_direction": 240}
	if units["wind_direction"] != "°" || types["wind_direction"] != pluginsdk.TypeSensor {
		t.Errorf("wind_direction: unit %q type %s", units["wind_direction"], types["wind_direction"])
	}
	for _, k := range []string{"sunrise", "sunset"} {
		if types[k] != pluginsdk.TypeSensor || hints[k] != "timestamp" {
			t.Errorf("%s: type %s hint %q", k, types[k], hints[k])
		}
	}
	if types["is_day"] != pluginsdk.TypeBinarySensor {
		t.Errorf("is_day is %s", types["is_day"])
	}
	if st := s.state(id + "sunrise"); st.avail != pluginsdk.Available || st.reported["value"] != "2026-12-03T08:00:00+01:00" {
		t.Errorf("sunrise = %+v", st)
	}
	if st := s.state(id + "sunset"); st.avail != pluginsdk.Available || st.reported["value"] == nil || st.reported["value"] == "" {
		t.Errorf("sunset = %+v", st)
	}
	if st := s.state(id + "is_day"); st.avail != pluginsdk.Available || st.reported["on"] != true {
		t.Errorf("is_day = %+v", st)
	}
	for _, k := range []string{"weather", "temperature", "rain_soon", "frost_tonight"} { // existing keys stay
		if _, ok := types[k]; !ok {
			t.Errorf("key %s is gone", k)
		}
	}
	for k, v := range values {
		st := s.state(id + k)
		if st.avail != pluginsdk.Available || st.reported["value"] != v {
			t.Errorf("%s = %+v, want %v", k, st, v)
		}
	}
	for _, k := range []string{"rain_soon", "frost_tonight"} {
		if st := s.state(id + k); st.avail != pluginsdk.Available || st.reported["on"] != false {
			t.Errorf("%s = %+v", k, st)
		}
	}
	for _, c := range dev.Capabilities { // every external ID is listed for the unavailable path
		found := false
		for _, cid := range capIDs(place{ID: "home"}) {
			found = found || cid == c.ExternalID
		}
		if !found {
			t.Errorf("capIDs lacks %s", c.ExternalID)
		}
	}
}

func TestRainAndFrost(t *testing.T) {
	t.Run("rain falling now", func(t *testing.T) {
		api := newAPI(t)
		api.curPrec = 0.4
		h, s := newHandler(t, api, `{}`, true)
		refreshAll(h)
		if s.state("weather-home/rain_soon").reported["on"] != true {
			t.Error("no rain now")
		}
	})
	t.Run("rain in the next hour", func(t *testing.T) {
		api := newAPI(t)
		api.precip = func(i int) float64 {
			if i == 11 { // the entry at 11:00 covers 10:00-11:00
				return 0.3
			}
			return 0
		}
		h, s := newHandler(t, api, `{}`, true)
		refreshAll(h)
		if s.state("weather-home/rain_soon").reported["on"] != true {
			t.Error("no rain next hour")
		}
	})
	t.Run("rain only later is not soon", func(t *testing.T) {
		api := newAPI(t)
		api.precip = func(i int) float64 {
			if i == 14 {
				return 2
			}
			return 0
		}
		h, s := newHandler(t, api, `{}`, true)
		refreshAll(h)
		if s.state("weather-home/rain_soon").reported["on"] != false {
			t.Error("rain at 14:00 is not in the next hour")
		}
	})
	t.Run("frost tonight", func(t *testing.T) {
		api := newAPI(t)
		api.temp = func(i int) float64 {
			if i == 24+2 { // 02:00 the next night
				return -1.5
			}
			return 5
		}
		h, s := newHandler(t, api, `{}`, true)
		refreshAll(h)
		if s.state("weather-home/frost_tonight").reported["on"] != true {
			t.Error("frost not detected")
		}
	})
	t.Run("frost at noon is not tonight", func(t *testing.T) {
		api := newAPI(t)
		api.temp = func(i int) float64 {
			if i == 24+13 {
				return -3
			}
			return 5
		}
		h, s := newHandler(t, api, `{}`, true)
		refreshAll(h)
		if s.state("weather-home/frost_tonight").reported["on"] != false {
			t.Error("daytime frost counted as tonight")
		}
	})
	t.Run("frost this morning already passed", func(t *testing.T) {
		api := newAPI(t)
		api.temp = func(i int) float64 {
			if i == 5 { // 05:00 today, before now (10:15)
				return -4
			}
			return 5
		}
		h, s := newHandler(t, api, `{}`, true)
		refreshAll(h)
		if s.state("weather-home/frost_tonight").reported["on"] != false {
			t.Error("a past hour counted")
		}
	})
}

func TestMissingValuesAreNull(t *testing.T) {
	r := omResponse{UTCOff: 0}
	r.Current = &omCurrent{Time: "2026-12-03T10:00"}
	d, err := parseResponse(r, false)
	if err != nil {
		t.Fatal(err)
	}
	st := weatherState(derived{cur: d.Cur})
	if st["value"] != "unknown" || st["temperature"] != nil || st["is_day"] != false {
		t.Errorf("state %v", st)
	}
	for k, v := range st {
		if f, ok := v.(float64); ok && math.IsNaN(f) {
			t.Errorf("%s is NaN", k)
		}
	}
	if _, err := json.Marshal(st); err != nil {
		t.Error(err)
	}
}

func TestNamesDeEn(t *testing.T) {
	keys := []string{"weather", "temperature", "apparent_temperature", "humidity", "wind_speed", "wind_gust", "pressure", "precipitation",
		"uv_index", "rain_probability", "temp_max", "temp_min", "rain_soon", "frost_tonight", "home", "unreachable", "attribution", "attribution_dwd"}
	for _, k := range keys {
		if text("de", k) == "" || text("en", k) == "" || text("de", k) == text("en", k) && k != "uv_index" && k != "wind_speed" {
			t.Errorf("name %s: de %q en %q", k, text("de", k), text("en", k))
		}
	}
	if text("fr", "weather") != "Wetter" || text("en-US", "weather") != "Weather" || text("", "weather") != "Wetter" {
		t.Error("locale normalisation")
	}
	if len(textDE) != len(textEN) {
		t.Error("de and en names differ in number")
	}
	api := newAPI(t)
	s := newSink()
	hh := &handler{api: api.client(), manual: true, dataDir: t.TempDir(), locale: "en"}
	_ = hh.start(context.Background(), s, nil, 1, 1, true)
	dev, _ := s.device("weather-home")
	if dev.Name != "Home" || dev.Capabilities[0].Name != "Weather" {
		t.Errorf("english names: %q %q", dev.Name, dev.Capabilities[0].Name)
	}
	for _, c := range dev.Capabilities {
		if c.Name == "" {
			t.Errorf("%s has no name", c.Key)
		}
	}
	_ = fmt.Sprint()
}
