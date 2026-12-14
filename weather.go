package main

import (
	"math"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// Keys of the capabilities (external ID: <device>/<key>).
const (
	keyWeather = "weather"
	keyRainNow = "rain_soon"
	keyFrost   = "frost_tonight"
	keyIsDay   = "is_day"
)

// sensorSpec is one numeric sensor next to the weather capability.
type sensorSpec struct {
	key, unit, hint string
	value           func(derived) *float64
}

var sensors = []sensorSpec{
	{"temperature", "°C", "temperature", func(d derived) *float64 { return d.cur.Temperature }},
	{"apparent_temperature", "°C", "temperature", func(d derived) *float64 { return d.cur.Apparent }},
	{"humidity", "%", "humidity", func(d derived) *float64 { return d.cur.Humidity }},
	{"wind_speed", "km/h", "", func(d derived) *float64 { return d.cur.WindSpeed }},
	{"wind_gust", "km/h", "", func(d derived) *float64 { return d.cur.WindGust }},
	{"pressure", "hPa", "", func(d derived) *float64 { return d.cur.Pressure }},
	{"precipitation", "mm", "", func(d derived) *float64 { return d.cur.Precip }},
	{"uv_index", "", "", func(d derived) *float64 { return d.cur.UV }},
	{"rain_probability", "%", "", func(d derived) *float64 { return d.today(func(e dailyEntry) *float64 { return e.PrecipProb }) }},
	{"temp_max", "°C", "temperature", func(d derived) *float64 { return d.today(func(e dailyEntry) *float64 { return e.TempMax }) }},
	{"temp_min", "°C", "temperature", func(d derived) *float64 { return d.today(func(e dailyEntry) *float64 { return e.TempMin }) }},
	{"wind_direction", "°", "", func(d derived) *float64 { return d.cur.WindBearing }},
}

// timeSpec is a point in time of today (sunrise, sunset) as an RFC 3339 text.
type timeSpec struct {
	key   string
	value func(dailyEntry) string
}

var sunTimes = []timeSpec{
	{"sunrise", func(e dailyEntry) string { return e.Sunrise }},
	{"sunset", func(e dailyEntry) string { return e.Sunset }},
}

// todayText returns a text value of today's daily entry, "" if there is none.
func (d derived) todayText(f func(dailyEntry) string) string {
	if d.fc == nil {
		return ""
	}
	date := d.cur.Time.Format("2006-01-02")
	for _, e := range d.fc.Daily {
		if e.Date == date {
			return f(e)
		}
	}
	return ""
}

// derived is the current weather together with the cached forecast.
type derived struct {
	cur current
	fc  *forecast
}

// today returns a value of the daily entry for the current date, nil if the
// forecast does not cover today (the worker then fetches a new one).
func (d derived) today(f func(dailyEntry) *float64) *float64 {
	if d.fc == nil {
		return nil
	}
	date := d.cur.Time.Format("2006-01-02")
	for _, e := range d.fc.Daily {
		if e.Date == date {
			return f(e)
		}
	}
	return nil
}

// covers says whether the forecast has an entry for the day of t.
func (f *forecast) covers(t time.Time) bool {
	if f == nil {
		return false
	}
	date := t.Format("2006-01-02")
	for _, e := range f.Daily {
		if e.Date == date {
			return true
		}
	}
	return false
}

// hourlyFrom returns the hourly entries from the hour of t on.
func (f *forecast) hourlyFrom(t time.Time) []hourlyEntry {
	if f == nil {
		return nil
	}
	start := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, t.Location())
	for i, h := range f.Hourly {
		if !h.Time.Before(start) {
			return f.Hourly[i:]
		}
	}
	return nil
}

// rainSoon: rain is falling now, or the hour that follows brings at least
// 0.1 mm (Open-Meteo's hourly precipitation is the sum of the hour before
// the stamp, so the entry after the current hour covers the next hour).
func (d derived) rainSoon() bool {
	if d.cur.Precip != nil && *d.cur.Precip > 0 {
		return true
	}
	h := d.fc.hourlyFrom(d.cur.Time)
	return len(h) > 1 && h[1].Precip != nil && *h[1].Precip >= 0.1
}

// frostTonight: below 0 °C at some hour of the night from 18:00 to 08:00
// that has not passed yet.
func (d derived) frostTonight() bool {
	t := d.cur.Time
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	from, to := day.Add(18*time.Hour), day.Add(32*time.Hour)
	if t.Hour() < 8 {
		from, to = day.Add(-6*time.Hour), day.Add(8*time.Hour)
	}
	for _, h := range d.fc.hourlyFrom(t) {
		if h.Time.Before(from) || h.Time.After(to) {
			continue
		}
		if h.Temp != nil && *h.Temp < 0 {
			return true
		}
	}
	return false
}

// num rounds to one decimal and passes nil through.
func num(v *float64) any {
	if v == nil {
		return nil
	}
	return math.Round(*v*10) / 10
}

func intNum(v *float64) any {
	if v == nil {
		return nil
	}
	return math.Round(*v)
}

// weatherState is the reported state of the weather capability (the
// contract: plugin and dashboard widget agree on these keys and units).
func weatherState(d derived) map[string]any {
	c := d.cur
	return map[string]any{
		"value": c.Condition, "temperature": num(c.Temperature), "apparent_temperature": num(c.Apparent),
		"humidity": intNum(c.Humidity), "wind_speed": num(c.WindSpeed), "wind_gust": num(c.WindGust),
		"wind_bearing": intNum(c.WindBearing), "pressure": num(c.Pressure), "precipitation": num(c.Precip),
		"uv_index": num(c.UV), "is_day": c.IsDay, "updated_at": c.Time.Format(time.RFC3339),
	}
}

func dailyAttr(fc *forecast) []any {
	out := []any{}
	if fc == nil {
		return out
	}
	for _, e := range fc.Daily {
		out = append(out, map[string]any{"date": e.Date, "condition": e.Condition, "temp_max": num(e.TempMax),
			"temp_min": num(e.TempMin), "precipitation_probability": intNum(e.PrecipProb), "precipitation_sum": num(e.PrecipSum),
			"wind_speed_max": num(e.WindSpeedMx), "sunrise": nilIfEmpty(e.Sunrise), "sunset": nilIfEmpty(e.Sunset)})
	}
	return out
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// hourlyAttr lists the next 24 hours from the current one.
func hourlyAttr(fc *forecast, now time.Time) []any {
	out := []any{}
	for i, h := range fc.hourlyFrom(now) {
		if i == 24 {
			break
		}
		out = append(out, map[string]any{"time": h.Time.Format(time.RFC3339), "condition": h.Condition,
			"temperature": num(h.Temp), "precipitation_probability": intNum(h.PrecipProb), "is_day": h.IsDay})
	}
	return out
}

// device builds the weather device of a place. fc and now fill the forecast
// attributes (nil/zero: empty lists, before the first answer).
func device(locale, source string, p place, fc *forecast, now time.Time) pluginsdk.Device {
	id := deviceID(p)
	loc := locale
	name := p.Name
	attrKey := "attribution"
	if source == sourceDWD {
		attrKey = "attribution_dwd"
	}
	if now.IsZero() && fc != nil && len(fc.Hourly) > 0 {
		now = fc.Hourly[0].Time
	}
	caps := []pluginsdk.Capability{{
		ExternalID: id + "/" + keyWeather, Key: keyWeather, Name: text(loc, "weather"), Type: pluginsdk.TypeSensor,
		Attributes: map[string]any{
			"weather_contract": 1,
			"value_labels":     valueLabels(loc),
			"forecast_daily":   dailyAttr(fc),
			"forecast_hourly":  hourlyAttr(fc, now),
			"location_name":    name,
			"attribution":      text(loc, attrKey),
		},
	}}
	for _, s := range sensors {
		attrs := map[string]any{}
		if s.unit != "" {
			attrs["unit"] = s.unit
		}
		caps = append(caps, pluginsdk.Capability{ExternalID: id + "/" + s.key, Key: s.key, Name: text(loc, s.key),
			Type: pluginsdk.TypeSensor, DisplayHint: s.hint, Attributes: attrs})
	}
	for _, t := range sunTimes {
		caps = append(caps, pluginsdk.Capability{ExternalID: id + "/" + t.key, Key: t.key, Name: text(loc, t.key),
			Type: pluginsdk.TypeSensor, DisplayHint: "timestamp", Attributes: map[string]any{}})
	}
	for _, k := range []string{keyRainNow, keyFrost, keyIsDay} {
		caps = append(caps, pluginsdk.Capability{ExternalID: id + "/" + k, Key: k, Name: text(loc, k), Type: pluginsdk.TypeBinarySensor})
	}
	return pluginsdk.Device{ExternalID: id, Name: name, Manufacturer: "Open-Meteo", Model: sourceModel(source), Capabilities: caps}
}

func sourceModel(source string) string {
	if source == sourceDWD {
		return "DWD ICON"
	}
	return "Open-Meteo"
}

func deviceID(p place) string { return "weather-" + p.ID }

// capIDs lists the external capability IDs of a place.
func capIDs(p place) []string {
	id := deviceID(p)
	ids := []string{id + "/" + keyWeather, id + "/" + keyRainNow, id + "/" + keyFrost, id + "/" + keyIsDay}
	for _, s := range sensors {
		ids = append(ids, id+"/"+s.key)
	}
	for _, t := range sunTimes {
		ids = append(ids, id+"/"+t.key)
	}
	return ids
}
