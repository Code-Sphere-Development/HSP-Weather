package main

import "strings"

// defaultLocale is used when the core sends no or an unknown language.
const defaultLocale = "de"

// normalizeLocale reduces the system language sent by the core ("de", "en",
// perhaps "de-DE") to a supported one; anything else becomes "de".
func normalizeLocale(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	if i := strings.IndexAny(l, "-_"); i > 0 {
		l = l[:i]
	}
	if l == "de" || l == "en" {
		return l
	}
	return defaultLocale
}

var textDE = map[string]string{
	"weather": "Wetter", "temperature": "Temperatur", "apparent_temperature": "Gefühlte Temperatur",
	"humidity": "Luftfeuchte", "wind_speed": "Wind", "wind_gust": "Windböen", "pressure": "Luftdruck",
	"precipitation": "Niederschlag", "uv_index": "UV-Index", "rain_probability": "Regenwahrscheinlichkeit heute",
	"temp_max": "Höchsttemperatur heute", "temp_min": "Tiefsttemperatur heute",
	"wind_direction": "Windrichtung", "is_day": "Tag", "sunrise": "Sonnenaufgang", "sunset": "Sonnenuntergang",
	"rain_soon": "Regen in der nächsten Stunde", "frost_tonight": "Frost heute Nacht",
	"home": "Zuhause", "unreachable": "Wetterdienst nicht erreichbar",
	"attribution":     "Wetterdaten: Open-Meteo.com (CC BY 4.0)",
	"attribution_dwd": "Wetterdaten: DWD ICON über Open-Meteo.com (CC BY 4.0)",
}

var textEN = map[string]string{
	"weather": "Weather", "temperature": "Temperature", "apparent_temperature": "Feels like",
	"humidity": "Humidity", "wind_speed": "Wind", "wind_gust": "Wind gusts", "pressure": "Pressure",
	"precipitation": "Precipitation", "uv_index": "UV index", "rain_probability": "Chance of rain today",
	"temp_max": "High today", "temp_min": "Low today",
	"wind_direction": "Wind direction", "is_day": "Daytime", "sunrise": "Sunrise", "sunset": "Sunset",
	"rain_soon": "Rain in the next hour", "frost_tonight": "Frost tonight",
	"home": "Home", "unreachable": "Weather service unreachable",
	"attribution":     "Weather data: Open-Meteo.com (CC BY 4.0)",
	"attribution_dwd": "Weather data: DWD ICON via Open-Meteo.com (CC BY 4.0)",
}

// text returns the name with the given key in the locale (normalized here).
func text(locale, key string) string {
	if normalizeLocale(locale) == "en" {
		return textEN[key]
	}
	return textDE[key]
}

// conditionLabels are the display texts of the contract's conditions.
var conditionLabels = map[string][2]string{ // condition -> {de, en}
	"clear": {"Klar", "Clear"}, "partly_cloudy": {"Teils bewölkt", "Partly cloudy"}, "cloudy": {"Bewölkt", "Cloudy"},
	"fog": {"Nebel", "Fog"}, "drizzle": {"Nieselregen", "Drizzle"}, "rain": {"Regen", "Rain"},
	"heavy_rain": {"Starkregen", "Heavy rain"}, "freezing_rain": {"Gefrierender Regen", "Freezing rain"},
	"snow": {"Schnee", "Snow"}, "sleet": {"Schneeregen", "Sleet"}, "showers": {"Schauer", "Showers"},
	"snow_showers": {"Schneeschauer", "Snow showers"}, "thunderstorm": {"Gewitter", "Thunderstorm"},
	"hail": {"Hagel", "Hail"}, "windy": {"Windig", "Windy"}, "unknown": {"Unbekannt", "Unknown"},
}

// valueLabels is the attribute value_labels in the SDK's format (raw value →
// text in the system language).
func valueLabels(locale string) map[string]any {
	i := 0
	if normalizeLocale(locale) == "en" {
		i = 1
	}
	m := make(map[string]any, len(conditionLabels))
	for k, v := range conditionLabels {
		m[k] = v[i]
	}
	return m
}
