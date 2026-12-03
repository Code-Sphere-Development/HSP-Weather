package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func readTexts(t *testing.T) map[string]map[string]string {
	t.Helper()
	texts := map[string]map[string]string{}
	for _, lang := range []string{"de", "en"} {
		b, err := os.ReadFile(filepath.Join("plugin", "i18n", lang+".json"))
		if err != nil {
			t.Fatal(err)
		}
		tx := map[string]string{}
		if err := json.Unmarshal(b, &tx); err != nil {
			t.Fatal(err)
		}
		texts[lang] = tx
	}
	return texts
}

func TestManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("plugin", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line, _, _ = strings.Cut(line, "#")
		k, v, ok := strings.Cut(line, ":")
		if ok && !strings.HasPrefix(k, " ") {
			got[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	want := map[string]string{"id": "weather", "name": "{de: Wetter, en: Weather}", "version": version, "protocol": "1",
		"executable": "plugin-weather", "config_schema": "schema.json", "translations": "i18n", "needs": "[location]"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if version != "0.1.0" {
		t.Errorf("version %s", version)
	}
	for _, k := range []string{"builtin", "provides"} {
		if _, ok := got[k]; ok {
			t.Errorf("unexpected %s in the manifest", k)
		}
	}
	m := string(raw)
	for _, w := range []string{"element: weather-page", "id: add", "element: weather-add-page", "script: ui/weather-page.js", "add_device:", "page: add"} {
		if !strings.Contains(m, w) {
			t.Errorf("manifest lacks %q", w)
		}
	}
	if n := strings.Count(m, "min: admin"); n != 6 { // 2 pages + 4 actions
		t.Errorf("%d admin-only entries, want 6", n)
	}
	for _, bad := range []string{"min: control", "min: view"} {
		if strings.Contains(m, bad) {
			t.Errorf("manifest has %q", bad)
		}
	}
	for _, a := range []string{"list", "search", "add", "remove"} {
		if !strings.Contains(m, "{id: "+a+", min: admin}") {
			t.Errorf("action %s missing or not admin-only", a)
		}
	}
}

func TestSchemaMatchesConfig(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("plugin", "schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Type       string   `json:"type"`
		Required   []string `json:"required"`
		Properties map[string]struct {
			Type    string   `json:"type"`
			Title   string   `json:"title"`
			Default any      `json:"default"`
			Min     *int     `json:"minimum"`
			Max     *int     `json:"maximum"`
			Enum    []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if s.Type != "object" || len(s.Required) != 0 || len(s.Properties) != 4 {
		t.Errorf("schema = %+v", s)
	}
	p := s.Properties["current_minutes"]
	if p.Min == nil || *p.Min != minCurrentMinutes || *p.Max != maxCurrentMinutes || p.Default != float64(defaultCurrentMinutes) {
		t.Errorf("current_minutes %+v", p)
	}
	p = s.Properties["forecast_minutes"]
	if p.Min == nil || *p.Min != minForecastMinutes || *p.Max != maxForecastMinutes || p.Default != float64(defaultForecastMinutes) {
		t.Errorf("forecast_minutes %+v", p)
	}
	if src := s.Properties["source"]; len(src.Enum) != 2 || src.Enum[0] != sourceOpenMeteo || src.Enum[1] != sourceDWD || src.Default != sourceOpenMeteo {
		t.Errorf("source %+v", src)
	}
	if s.Properties["use_home_location"].Default != true {
		t.Error("use_home_location defaults to true")
	}
	for lang, tx := range readTexts(t) {
		for name, pr := range s.Properties {
			if pr.Title == "" || tx[pr.Title] == "" {
				t.Errorf("%s: no %s text for %q", name, lang, pr.Title)
			}
		}
	}
}

func TestTextsComplete(t *testing.T) {
	texts := readTexts(t)
	for k, v := range texts["de"] {
		if v == "" || texts["en"][k] == "" {
			t.Errorf("key %s: de %q, en %q", k, v, texts["en"][k])
		}
	}
	for k := range texts["en"] {
		if texts["de"][k] == "" {
			t.Errorf("key %s missing in de", k)
		}
	}
}

func pageJS(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("plugin", "ui", "weather-page.js"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var keyRE = regexp.MustCompile(`'(weather\.(?:ui|add|val|err)\.[a-z_.]+)'`)

// Every text key the page uses exists in both languages, and the page uses
// no key more than the dynamic ones.
func TestPageTextKeysBothWays(t *testing.T) {
	js := pageJS(t)
	used := map[string]bool{}
	for _, m := range keyRE.FindAllStringSubmatch(js, -1) {
		used[m[1]] = true
	}
	if len(used) < 30 {
		t.Fatalf("found only %d keys", len(used))
	}
	// Template keys: tr(`weather.ui.status.${...}`) and tr(`weather.add.${n}`).
	for _, k := range []string{"weather.ui.status.ok", "weather.ui.status.error", "weather.ui.status.pending",
		"weather.add.name", "weather.add.latitude", "weather.add.longitude"} {
		used[k] = true
	}
	for lang, tx := range readTexts(t) {
		for k := range used {
			if tx[k] == "" {
				t.Errorf("%s: no text for %s", lang, k)
			}
		}
		for k := range tx {
			if !used[k] && !strings.HasPrefix(k, "weather.err.") && !strings.HasPrefix(k, "weather.config.") {
				t.Errorf("%s: key %s is not used by the page", lang, k)
			}
		}
	}
}

// Every error code the plugin returns has a text in both languages.
func TestErrorCodesHaveTexts(t *testing.T) {
	src := ""
	for _, f := range []string{"actions.go"} {
		b, _ := os.ReadFile(f)
		src += string(b)
	}
	codes := regexp.MustCompile(`errCode\("([a-z_]+)"`).FindAllStringSubmatch(src, -1)
	if len(codes) < 8 {
		t.Fatalf("found %d codes", len(codes))
	}
	for lang, tx := range readTexts(t) {
		for _, c := range codes {
			if tx["weather.err."+c[1]] == "" {
				t.Errorf("%s: no text for error %s", lang, c[1])
			}
		}
	}
}

// The page runs in a sandboxed iframe (allow-scripts only, opaque origin):
// no form submit, no window.top, no fetch except the guarded text fallback.
func TestPageWorksInSandbox(t *testing.T) {
	js := pageJS(t)
	for _, bad := range []string{"createElement('form'", "el('form'", "addEventListener('submit'", "window.top", "window.parent", "parent.", "XMLHttpRequest", "localStorage", "document.cookie", "innerHTML"} {
		if strings.Contains(js, bad) {
			t.Errorf("page uses %q, which does not work in the sandbox", bad)
		}
	}
	if n := strings.Count(js, "fetch("); n != 1 || !strings.Contains(js, "window.origin === 'null'") {
		t.Errorf("%d fetch calls, the only one must be the text fallback guarded against the sandbox", n)
	}
	if !strings.Contains(js, "window.smarthome.t") || strings.Index(js, "window.smarthome.t") > strings.Index(js, "texts[key]") {
		t.Error("window.smarthome.t must be asked before the fallback texts")
	}
	if !strings.Contains(js, "type: 'button'") || !strings.Contains(js, "ev.key === 'Enter'") {
		t.Error("buttons must be type=button and Enter handled by hand")
	}
	if !strings.Contains(js, "window.smarthome.pluginAction(PLUGIN_ID") {
		t.Error("actions go through window.smarthome.pluginAction")
	}
	for _, call := range regexp.MustCompile(`call\('(\w+)'`).FindAllStringSubmatch(js, -1) {
		switch call[1] {
		case "list", "search", "add", "remove":
		default:
			t.Errorf("page calls action %q", call[1])
		}
	}
	if !strings.Contains(js, "weather-page") || !strings.Contains(js, "weather-add-page") {
		t.Error("elements missing")
	}
}

func TestHTTPHardening(t *testing.T) {
	var hits int
	mux := http.NewServeMux()
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/other", http.StatusFound)
	})
	mux.HandleFunc("/other", func(w http.ResponseWriter, r *http.Request) { hits++; fmt.Fprint(w, `{}`) })
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"x":"`+strings.Repeat("a", maxResponse)+`"}`)
	})
	mux.HandleFunc("/junk", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `<html>`) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := newClient()
	var v map[string]any
	if err := c.get(context.Background(), srv.URL+"/redirect", &v); err == nil || hits != 0 {
		t.Errorf("redirect followed (hits %d, err %v)", hits, err)
	}
	if err := c.get(context.Background(), srv.URL+"/big", &v); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("big answer: %v", err)
	}
	if err := c.get(context.Background(), srv.URL+"/junk", &v); err == nil {
		t.Error("non-JSON accepted")
	}
	if c.hc.Timeout == 0 {
		t.Error("no deadline")
	}
}
