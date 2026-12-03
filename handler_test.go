package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

func TestLocationFromCore(t *testing.T) {
	api := newAPI(t)
	h, s := newHandler(t, api, `{}`, true)
	refreshAll(h)
	if _, ok := s.device("weather-home"); !ok {
		t.Fatal("no device for the home location")
	}
	q := api.last().URL.Query()
	if q.Get("latitude") != "48.1370" || q.Get("longitude") != "11.5750" {
		t.Errorf("request used %v", q)
	}
	// The location moves: the device stays, the new position is used.
	if err := h.LocationChanged(context.Background(), 53.55, 10, "Europe/Berlin", true); err != nil {
		t.Fatal(err)
	}
	refreshAll(h)
	if q := api.last().URL.Query(); q.Get("latitude") != "53.5500" || q.Get("longitude") != "10.0000" {
		t.Errorf("after the change: %v", q)
	}
	// The location is removed: the device goes.
	_ = h.LocationChanged(context.Background(), 0, 0, "", false)
	if _, ok := s.device("weather-home"); ok {
		t.Error("device stays without a location")
	}
	res, _ := call(t, h, "list", nil)
	if res["home_available"] != false || len(res["places"].([]any)) != 0 {
		t.Errorf("list %v", res)
	}
}

func TestNoHomeLocationOrDisabled(t *testing.T) {
	api := newAPI(t)
	h, s := newHandler(t, api, `{}`, false)
	if len(s.devices) != 0 {
		t.Errorf("devices without a location: %v", s.devices)
	}
	_ = h
	h2, s2 := newHandler(t, api, `{"use_home_location": false}`, true)
	if len(s2.devices) != 0 {
		t.Error("home device although switched off")
	}
	res, _ := call(t, h2, "list", nil)
	if res["home_enabled"] != false || res["home_available"] != true {
		t.Errorf("list %v", res)
	}
	// Turning it on live creates the device.
	if err := h2.ConfigChanged(context.Background(), json.RawMessage(`{"use_home_location": true}`)); err != nil {
		t.Fatal(err)
	}
	if _, ok := s2.device("weather-home"); !ok {
		t.Error("no device after switching on")
	}
	// An invalid configuration is rejected and the running one stays.
	if err := h2.ConfigChanged(context.Background(), json.RawMessage(`{"current_minutes": 1}`)); err == nil {
		t.Error("invalid configuration accepted")
	}
	if !h2.cfg.UseHome {
		t.Error("configuration changed by a rejected one")
	}
}

func TestAddSearchRemovePersist(t *testing.T) {
	api := newAPI(t)
	api.geo = `{"results":[
	  {"id":1,"name":"Hamburg","latitude":53.55,"longitude":10,"country":"Deutschland","admin1":"Hamburg"},
	  {"id":2,"name":"Hamburg","latitude":42.7,"longitude":-78.8,"country":"USA","admin1":"New York"},
	  {"id":3,"name":"Broken","latitude":500,"longitude":0,"country":"X"}]}`
	h, s := newHandler(t, api, `{}`, true)
	res, err := call(t, h, "search", map[string]any{"query": "Hamburg"})
	if err != nil {
		t.Fatal(err)
	}
	results := res["results"].([]any)
	if len(results) != 2 { // the one with impossible coordinates is dropped
		t.Fatalf("results %v", results)
	}
	r0 := results[0].(map[string]any)
	if r0["name"] != "Hamburg" || r0["region"] != "Deutschland" || r0["latitude"] != 53.55 {
		t.Errorf("result %v", r0)
	}
	if q := api.last().URL.Query(); q.Get("name") != "Hamburg" || q.Get("language") != "de" || q.Get("count") != "10" {
		t.Errorf("geocoding query %v", q)
	}
	if ua := api.last().Header.Get("User-Agent"); ua != "HomeSphere-Weather/"+version {
		t.Errorf("User-Agent %q", ua)
	}
	added, err := call(t, h, "add", map[string]any{"name": "Hamburg", "detail": "Hamburg, Deutschland", "latitude": 53.55, "longitude": 10})
	if err != nil {
		t.Fatal(err)
	}
	id := added["id"].(string)
	if _, ok := s.device("weather-" + id); !ok {
		t.Fatal("no device for the added place")
	}
	if _, err := call(t, h, "add", map[string]any{"name": "Nochmal", "latitude": 53.5501, "longitude": 10.0001}); errCodeOf(err) != "duplicate" {
		t.Errorf("same place again: %v", err)
	}
	if _, err := call(t, h, "add", map[string]any{"name": "Augsburg", "latitude": 48.37, "longitude": 10.9}); err != nil {
		t.Fatal(err)
	}
	// Sorted by name, the home as "Zuhause" among them.
	list, _ := call(t, h, "list", nil)
	var names []string
	for _, p := range list["places"].([]any) {
		names = append(names, p.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "Augsburg,Hamburg,Zuhause" {
		t.Errorf("order %v", names)
	}
	// Persistence: file mode, content, a new handler reads it back.
	path := filepath.Join(h.dataDir, storeFile)
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("places.json: %v %v", fi, err)
	}
	if left, _ := filepath.Glob(filepath.Join(h.dataDir, "*.tmp")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
	s2 := newSink()
	h2 := &handler{api: api.client(), manual: true, dataDir: h.dataDir, locale: "de", now: h.now}
	if err := h2.start(context.Background(), s2, nil, 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if len(s2.devices) != 2 {
		t.Errorf("after a restart: %d devices", len(s2.devices))
	}
	// Remove.
	if _, err := call(t, h, "remove", map[string]any{"id": id}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.device("weather-" + id); ok {
		t.Error("device stays after removing")
	}
	if len(s.removed) != 1 || s.removed[0] != "weather-"+id {
		t.Errorf("removed %v", s.removed)
	}
	if _, err := call(t, h, "remove", map[string]any{"id": id}); errCodeOf(err) != "not_found" {
		t.Errorf("remove twice: %v", err)
	}
	if _, err := call(t, h, "remove", map[string]any{"id": "home"}); errCodeOf(err) != "home_fixed" {
		t.Errorf("remove home: %v", err)
	}
	places, _, err := store{h.dataDir}.load()
	if err != nil || len(places) != 1 || places[0].Name != "Augsburg" {
		t.Errorf("stored %v %v", places, err)
	}
}

func TestAddAndSearchValidation(t *testing.T) {
	api := newAPI(t)
	h, _ := newHandler(t, api, `{}`, false)
	bad := []map[string]any{
		{"name": "x", "latitude": 91, "longitude": 0},
		{"name": "x", "latitude": 0, "longitude": 181},
		{"name": "x"},
		{"name": strings.Repeat("a", 101), "latitude": 1, "longitude": 1},
		{"name": "a\x01b", "latitude": 1, "longitude": 1},
	}
	for _, p := range bad {
		if _, err := call(t, h, "add", p); err == nil {
			t.Errorf("accepted %v", p)
		}
	}
	if _, err := h.Action(context.Background(), "add", json.RawMessage(`{"name":"x","latitude":1,"longitude":1,"extra":1}`)); errCodeOf(err) != "invalid_args" {
		t.Errorf("unknown field: %v", err)
	}
	// No name: the coordinates name the place.
	res, err := call(t, h, "add", map[string]any{"latitude": 12.5, "longitude": -3.25})
	if err != nil || res["name"] != "12.5, -3.25" {
		t.Errorf("%v %v", res, err)
	}
	for _, q := range []string{"", "a", strings.Repeat("x", 101)} {
		if _, err := call(t, h, "search", map[string]any{"query": q}); errCodeOf(err) != "query_length" {
			t.Errorf("query %q: %v", q, err)
		}
	}
	api.setFail(true)
	if _, err := call(t, h, "search", map[string]any{"query": "Berlin"}); errCodeOf(err) != "search_failed" {
		t.Errorf("failing geocoding: %v", err)
	}
	if _, err := h.Action(context.Background(), "nope", nil); errCodeOf(err) != "unknown_action" {
		t.Errorf("unknown action: %v", err)
	}
	// The limit.
	api.setFail(false)
	for i := 0; i < maxPlaces; i++ {
		_, _ = call(t, h, "add", map[string]any{"name": "p", "latitude": float64(i) + 20, "longitude": 5})
	}
	if _, err := call(t, h, "add", map[string]any{"name": "p", "latitude": 80, "longitude": 5}); errCodeOf(err) != "limit" {
		t.Errorf("limit: %v", err)
	}
}

func TestAddFailsWithoutStorage(t *testing.T) {
	api := newAPI(t)
	h, _ := newHandler(t, api, `{}`, false)
	h.dataDir = filepath.Join(h.dataDir, "file")
	if err := os.WriteFile(h.dataDir, []byte("x"), 0o600); err != nil { // a file where the directory should be
		t.Fatal(err)
	}
	if _, err := call(t, h, "add", map[string]any{"name": "x", "latitude": 1, "longitude": 1}); errCodeOf(err) != "storage" {
		t.Errorf("err %v", err)
	}
	if len(h.stored) != 0 || len(h.workers) != 0 {
		t.Error("place kept although saving failed")
	}
}

func TestUnavailableAndRecovery(t *testing.T) {
	api := newAPI(t)
	h, s := newHandler(t, api, `{}`, true)
	refreshAll(h)
	api.setFail(true)
	for i := 0; i < 5; i++ { // many failures, one warning
		refreshAll(h)
	}
	for _, id := range capIDs(place{ID: "home"}) {
		st := s.state(id)
		if st.avail != pluginsdk.Unavailable || st.reason != "Wetterdienst nicht erreichbar" || st.reported != nil {
			t.Errorf("%s = %+v", id, st)
		}
	}
	if n := s.logCount("warn"); n != 1 {
		t.Errorf("%d warnings for 5 failures: %v", n, s.logs)
	}
	list, _ := call(t, h, "list", nil)
	if list["places"].([]any)[0].(map[string]any)["status"] != "error" {
		t.Errorf("status %v", list)
	}
	api.setFail(false)
	refreshAll(h)
	if st := s.state("weather-home/weather"); st.avail != pluginsdk.Available || st.reason != "" {
		t.Errorf("after recovery: %+v", st)
	}
	if s.logCount("info") != 1 {
		t.Errorf("recovery not logged once: %v", s.logs)
	}
	// And a second outage warns again (one per state change).
	api.setFail(true)
	refreshAll(h)
	if n := s.logCount("warn"); n != 2 {
		t.Errorf("%d warnings after the second outage", n)
	}
	for _, l := range s.logs {
		if strings.Contains(l, "48.137") {
			t.Errorf("log names the position: %s", l)
		}
	}
}

func TestPollSchedule(t *testing.T) {
	api := newAPI(t)
	now := testNow
	s := newSink()
	h := &handler{api: api.client(), now: func() time.Time { return now }, manual: true, dataDir: t.TempDir(), locale: "de"}
	if err := h.start(context.Background(), s, json.RawMessage(`{"current_minutes":15,"forecast_minutes":60}`), 48.1, 11.5, true); err != nil {
		t.Fatal(err)
	}
	full := func() int { return api.count("/v1/forecast") }
	refreshAll(h) // first: full
	hasHourly := func() bool { return api.last().URL.Query().Get("hourly") != "" }
	if !hasHourly() {
		t.Error("the first request has no forecast")
	}
	for i := 1; i <= 3; i++ { // 15, 30, 45 minutes: current only
		now = testNow.Add(time.Duration(i) * 15 * time.Minute)
		refreshAll(h)
		if hasHourly() {
			t.Errorf("request after %d min asked for the forecast", i*15)
		}
	}
	now = testNow.Add(60 * time.Minute)
	refreshAll(h)
	if !hasHourly() {
		t.Error("the forecast is not refreshed after an hour")
	}
	if full() != 5 {
		t.Errorf("%d requests", full())
	}
	// Forecast of another day: refreshed at once (the fixture's current time stays, so only the cache check matters).
	w := h.workers["home"]
	w.mu.Lock()
	w.fc.Daily = w.fc.Daily[1:]
	w.mu.Unlock()
	if !w.needFull(now) {
		t.Error("a forecast without today is kept")
	}
}

func TestStartIgnoresInvalidConfigAndStoredJunk(t *testing.T) {
	api := newAPI(t)
	dir := t.TempDir()
	junk := `{"places":[{"name":"Ok","latitude":50,"longitude":8},{"name":"","latitude":1,"longitude":1},{"name":"Far","latitude":95,"longitude":1},{"name":"Ok2","latitude":50.0001,"longitude":8.0001}]}`
	if err := os.WriteFile(filepath.Join(dir, storeFile), []byte(junk), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newSink()
	h := &handler{api: api.client(), manual: true, dataDir: dir, locale: "de"}
	if err := h.start(context.Background(), s, json.RawMessage(`{"source":"bogus"}`), 0, 0, false); err != nil {
		t.Fatal(err)
	}
	if len(s.devices) != 1 || h.cfg != defaultConfig() {
		t.Errorf("devices %d cfg %+v", len(s.devices), h.cfg)
	}
	if s.logCount("warn") != 4 { // configuration + three skipped places
		t.Errorf("logs %v", s.logs)
	}
	if err := os.WriteFile(filepath.Join(dir, storeFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s = newSink()
	h = &handler{api: api.client(), manual: true, dataDir: dir, locale: "de"}
	_ = h.start(context.Background(), s, nil, 0, 0, false)
	if len(s.devices) != 0 || s.logCount("warn") != 1 {
		t.Errorf("corrupt file: %v", s.logs)
	}
}

func TestCommandAndSnapshotUnsupported(t *testing.T) {
	h := &handler{}
	if err := h.Command(context.Background(), "a/b", "x", nil); errCodeOf(err) != "unsupported" {
		t.Error(err)
	}
	if _, _, err := h.Snapshot(context.Background(), "a"); errCodeOf(err) != "unsupported" {
		t.Error(err)
	}
}

func TestRealLoopRunsAndStops(t *testing.T) {
	api := newAPI(t)
	s := newSink()
	h := &handler{api: api.client(), dataDir: t.TempDir(), locale: "de"}
	ctx, cancel := context.WithCancel(context.Background())
	if err := h.start(ctx, s, nil, 48.1, 11.5, true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for s.state("weather-home/weather").avail != pluginsdk.Available {
		if time.Now().After(deadline) {
			t.Fatal("the loop never reported the weather")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	h.mu.Lock()
	w := h.workers["home"]
	h.mu.Unlock()
	select {
	case <-w.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker does not stop with the context")
	}
}
