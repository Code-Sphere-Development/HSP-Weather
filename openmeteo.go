package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// version is the plugin version (plugin/plugin.yaml; a test keeps them equal).
const version = "0.1.0"

const (
	forecastURL  = "https://api.open-meteo.com/v1/forecast"
	dwdURL       = "https://api.open-meteo.com/v1/dwd-icon"
	geocodingURL = "https://geocoding-api.open-meteo.com/v1/search"

	maxResponse = 2 << 20 // bytes read from an API response
	httpTimeout = 15 * time.Second

	windyCurrent = 40.0 // km/h: clear to cloudy skies at this wind speed are "windy"
	windyDaily   = 50.0
)

// The contract's conditions.
const (
	condClear        = "clear"
	condPartlyCloudy = "partly_cloudy"
	condCloudy       = "cloudy"
	condFog          = "fog"
	condDrizzle      = "drizzle"
	condRain         = "rain"
	condHeavyRain    = "heavy_rain"
	condFreezingRain = "freezing_rain"
	condSnow         = "snow"
	condSleet        = "sleet"
	condShowers      = "showers"
	condSnowShowers  = "snow_showers"
	condThunder      = "thunderstorm"
	condHail         = "hail"
	condWindy        = "windy"
	condUnknown      = "unknown"
)

// wmoCondition maps a WMO weather code (as used by Open-Meteo) to a
// condition. WMO has no sleet code, so the sleet condition is never produced.
func wmoCondition(code int) string {
	switch code {
	case 0, 1:
		return condClear
	case 2:
		return condPartlyCloudy
	case 3:
		return condCloudy
	case 45, 48:
		return condFog
	case 51, 53, 55:
		return condDrizzle
	case 56, 57, 66, 67:
		return condFreezingRain
	case 61, 63:
		return condRain
	case 65, 82:
		return condHeavyRain
	case 71, 73, 75, 77:
		return condSnow
	case 80, 81:
		return condShowers
	case 85, 86:
		return condSnowShowers
	case 95:
		return condThunder
	case 96, 99:
		return condHail
	}
	return condUnknown
}

// withWind turns a calm-weather condition into "windy" at strong wind.
func withWind(cond string, wind *float64, limit float64) string {
	if wind != nil && *wind >= limit && (cond == condClear || cond == condPartlyCloudy || cond == condCloudy) {
		return condWindy
	}
	return cond
}

// current is the current weather (units: °C, %, km/h, degrees, hPa, mm).
type current struct {
	Time        time.Time
	Condition   string
	Temperature *float64
	Apparent    *float64
	Humidity    *float64
	WindSpeed   *float64
	WindGust    *float64
	WindBearing *float64
	Pressure    *float64
	Precip      *float64
	UV          *float64
	IsDay       bool
}

type dailyEntry struct {
	Date        string
	Condition   string
	TempMax     *float64
	TempMin     *float64
	PrecipProb  *float64
	PrecipSum   *float64
	WindSpeedMx *float64
	Sunrise     string // RFC 3339 or ""
	Sunset      string
}

type hourlyEntry struct {
	Time       time.Time
	Condition  string
	Temp       *float64
	PrecipProb *float64
	Precip     *float64
	IsDay      bool
}

// forecast holds the daily (from today, at most 7) and hourly data of a
// full request; hourly covers whole days from midnight.
type forecast struct {
	Daily  []dailyEntry
	Hourly []hourlyEntry
	At     time.Time // when it was fetched
	Loc    *time.Location
}

// zone is the time zone of the place (UTC for an empty forecast).
func (f *forecast) zone() *time.Location {
	if f == nil || f.Loc == nil {
		return time.UTC
	}
	return f.Loc
}

type weatherData struct {
	Cur      current
	Forecast *forecast // nil for a current-only request
}

// omClient talks to Open-Meteo; the zero value is not usable, use newClient.
type omClient struct {
	hc                 *http.Client
	forecast, dwd, geo string
}

func newClient() *omClient {
	return &omClient{
		hc: &http.Client{Timeout: httpTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse // an API that redirects is not the API
		}},
		forecast: forecastURL, dwd: dwdURL, geo: geocodingURL,
	}
}

// get fetches a URL and decodes the JSON answer. The User-Agent names the
// plugin and its version only, no personal data.
func (c *omClient) get(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "HomeSphere-Weather/"+version)
	req.Header.Set("Accept", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return err
	}
	if len(body) > maxResponse {
		return errors.New("response too large")
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Reason != "" {
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(e.Reason, 200))
		}
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errors.New("response is not the expected JSON")
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

const (
	currentVars = "temperature_2m,relative_humidity_2m,apparent_temperature,is_day,precipitation,weather_code,pressure_msl,wind_speed_10m,wind_direction_10m,wind_gusts_10m,uv_index"
	hourlyVars  = "temperature_2m,precipitation_probability,precipitation,weather_code,is_day"
	dailyVars   = "weather_code,temperature_2m_max,temperature_2m_min,sunrise,sunset,precipitation_sum,precipitation_probability_max,wind_speed_10m_max"
)

// fetch requests the weather at a place; full adds the forecast. Units are
// the API defaults (°C, km/h, mm, hPa); times are in the place's time zone.
func (c *omClient) fetch(ctx context.Context, source string, lat, lon float64, full bool) (weatherData, error) {
	base := c.forecast
	if source == sourceDWD {
		base = c.dwd
	}
	q := url.Values{}
	q.Set("latitude", strconv.FormatFloat(lat, 'f', 4, 64))
	q.Set("longitude", strconv.FormatFloat(lon, 'f', 4, 64))
	q.Set("current", currentVars)
	q.Set("timezone", "auto")
	if full {
		q.Set("hourly", hourlyVars)
		q.Set("daily", dailyVars)
		q.Set("forecast_days", "7")
	}
	var r omResponse
	if err := c.get(ctx, base+"?"+q.Encode(), &r); err != nil {
		return weatherData{}, err
	}
	return parseResponse(r, full)
}

type omCurrent struct {
	Time     string   `json:"time"`
	Temp     *float64 `json:"temperature_2m"`
	Humidity *float64 `json:"relative_humidity_2m"`
	Apparent *float64 `json:"apparent_temperature"`
	IsDay    *float64 `json:"is_day"`
	Precip   *float64 `json:"precipitation"`
	Code     *float64 `json:"weather_code"`
	Pressure *float64 `json:"pressure_msl"`
	Wind     *float64 `json:"wind_speed_10m"`
	Bearing  *float64 `json:"wind_direction_10m"`
	Gust     *float64 `json:"wind_gusts_10m"`
	UV       *float64 `json:"uv_index"`
}

// omResponse is the part of the Open-Meteo answer the plugin reads.
type omResponse struct {
	Error   bool       `json:"error"`
	Reason  string     `json:"reason"`
	UTCOff  int        `json:"utc_offset_seconds"`
	Current *omCurrent `json:"current"`
	Hourly  *struct {
		Time       []string   `json:"time"`
		Temp       []*float64 `json:"temperature_2m"`
		PrecipProb []*float64 `json:"precipitation_probability"`
		Precip     []*float64 `json:"precipitation"`
		Code       []*float64 `json:"weather_code"`
		IsDay      []*float64 `json:"is_day"`
	} `json:"hourly"`
	Daily *struct {
		Time       []string   `json:"time"`
		Code       []*float64 `json:"weather_code"`
		TempMax    []*float64 `json:"temperature_2m_max"`
		TempMin    []*float64 `json:"temperature_2m_min"`
		Sunrise    []string   `json:"sunrise"`
		Sunset     []string   `json:"sunset"`
		PrecipSum  []*float64 `json:"precipitation_sum"`
		PrecipProb []*float64 `json:"precipitation_probability_max"`
		WindMax    []*float64 `json:"wind_speed_10m_max"`
	} `json:"daily"`
}

func at[T any](s []T, i int) (v T) {
	if i >= 0 && i < len(s) {
		return s[i]
	}
	return v
}

func codeCondition(c *float64) string {
	if c == nil {
		return condUnknown
	}
	return wmoCondition(int(*c))
}

// localTime parses an Open-Meteo local time ("2026-12-03T10:15") in the
// zone of the answer.
func localTime(s string, loc *time.Location) (time.Time, error) {
	return time.ParseInLocation("2006-01-02T15:04", s, loc)
}

func parseResponse(r omResponse, full bool) (weatherData, error) {
	if r.Error {
		return weatherData{}, fmt.Errorf("API error: %s", truncate(r.Reason, 200))
	}
	if r.Current == nil {
		return weatherData{}, errors.New("answer has no current weather")
	}
	loc := time.FixedZone("", r.UTCOff)
	ct, err := localTime(r.Current.Time, loc)
	if err != nil {
		return weatherData{}, errors.New("answer has an invalid time")
	}
	c := r.Current
	cur := current{Time: ct, Temperature: c.Temp, Apparent: c.Apparent, Humidity: c.Humidity, WindSpeed: c.Wind,
		WindGust: c.Gust, WindBearing: c.Bearing, Pressure: c.Pressure, Precip: c.Precip, UV: c.UV,
		IsDay: c.IsDay != nil && *c.IsDay >= 1, Condition: withWind(codeCondition(c.Code), c.Wind, windyCurrent)}
	out := weatherData{Cur: cur}
	if !full {
		return out, nil
	}
	if r.Daily == nil || r.Hourly == nil {
		return weatherData{}, errors.New("answer has no forecast")
	}
	fc := &forecast{Loc: loc}
	d := r.Daily
	for i, date := range d.Time {
		if i >= 7 {
			break
		}
		e := dailyEntry{Date: date, Condition: withWind(codeCondition(at(d.Code, i)), at(d.WindMax, i), windyDaily),
			TempMax: at(d.TempMax, i), TempMin: at(d.TempMin, i), PrecipProb: at(d.PrecipProb, i),
			PrecipSum: at(d.PrecipSum, i), WindSpeedMx: at(d.WindMax, i)}
		if t, err := localTime(at(d.Sunrise, i), loc); err == nil {
			e.Sunrise = t.Format(time.RFC3339)
		}
		if t, err := localTime(at(d.Sunset, i), loc); err == nil {
			e.Sunset = t.Format(time.RFC3339)
		}
		fc.Daily = append(fc.Daily, e)
	}
	h := r.Hourly
	for i, ts := range h.Time {
		t, err := localTime(ts, loc)
		if err != nil {
			continue
		}
		day := at(h.IsDay, i)
		fc.Hourly = append(fc.Hourly, hourlyEntry{Time: t, Condition: codeCondition(at(h.Code, i)), Temp: at(h.Temp, i),
			PrecipProb: at(h.PrecipProb, i), Precip: at(h.Precip, i), IsDay: day != nil && *day >= 1})
	}
	out.Forecast = fc
	return out, nil
}

// geoResult is one place found by the geocoding search.
type geoResult struct {
	Name      string  `json:"name"`
	Region    string  `json:"region"` // "Bavaria, Germany"
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// search looks a place up by name (language: "de" or "en").
func (c *omClient) search(ctx context.Context, query, lang string) ([]geoResult, error) {
	q := url.Values{}
	q.Set("name", query)
	q.Set("count", "10")
	q.Set("language", lang)
	q.Set("format", "json")
	var r struct {
		Results []struct {
			Name      string  `json:"name"`
			Admin1    string  `json:"admin1"`
			Country   string  `json:"country"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := c.get(ctx, c.geo+"?"+q.Encode(), &r); err != nil {
		return nil, err
	}
	out := []geoResult{}
	for _, x := range r.Results {
		if x.Name == "" || !validCoords(x.Latitude, x.Longitude) {
			continue
		}
		var parts []string
		for _, p := range []string{x.Admin1, x.Country} {
			if p != "" && p != x.Name {
				parts = append(parts, p)
			}
		}
		out = append(out, geoResult{Name: x.Name, Region: strings.Join(parts, ", "), Latitude: x.Latitude, Longitude: x.Longitude})
		if len(out) == 10 {
			break
		}
	}
	return out, nil
}

func strconvF(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }
