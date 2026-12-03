package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// fakeSink records everything the plugin reports.
type fakeSink struct {
	mu      sync.Mutex
	devices map[string]pluginsdk.Device
	removed []string
	states  map[string]fakeState
	logs    []string
}

type fakeState struct {
	avail    pluginsdk.Availability
	reason   string
	reported map[string]any
}

func newSink() *fakeSink {
	return &fakeSink{devices: map[string]pluginsdk.Device{}, states: map[string]fakeState{}}
}

func (s *fakeSink) UpsertDevice(d pluginsdk.Device) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices[d.ExternalID] = d
	return nil
}

func (s *fakeSink) RemoveDevice(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.devices, id)
	s.removed = append(s.removed, id)
	return nil
}

func (s *fakeSink) StateWithReason(id string, a pluginsdk.Availability, reason string, rep any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := fakeState{avail: a, reason: reason}
	if rep != nil {
		b, _ := json.Marshal(rep) // as the SDK does: what the core sees
		_ = json.Unmarshal(b, &st.reported)
	}
	s.states[id] = st
	return nil
}

func (s *fakeSink) Logf(level, format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = append(s.logs, level+": "+fmt.Sprintf(format, args...))
}

func (s *fakeSink) state(id string) fakeState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[id]
}

func (s *fakeSink) device(id string) (pluginsdk.Device, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[id]
	return d, ok
}

func (s *fakeSink) logCount(level string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, l := range s.logs {
		if strings.HasPrefix(l, level+":") {
			n++
		}
	}
	return n
}

// fakeAPI serves Open-Meteo, DWD and geocoding answers.
type fakeAPI struct {
	srv      *httptest.Server
	mu       sync.Mutex
	fail     bool
	requests []*http.Request
	temp     func(hour int) float64 // hourly temperature by hour of the first day
	precip   func(hour int) float64
	curTemp  float64
	curPrec  float64
	curCode  int
	curWind  float64
	geo      string // raw geocoding answer
}

func newAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{curTemp: 7.4, curCode: 61, curWind: 14.2, geo: `{"results":[]}`,
		temp:   func(int) float64 { return 6 },
		precip: func(int) float64 { return 0 }}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) client() *omClient {
	c := newClient()
	c.forecast, c.dwd, c.geo = f.srv.URL+"/v1/forecast", f.srv.URL+"/v1/dwd-icon", f.srv.URL+"/v1/search"
	return c
}

func (f *fakeAPI) setFail(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = v
}

func (f *fakeAPI) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if r.URL.Path == path {
			n++
		}
	}
	return n
}

func (f *fakeAPI) last() *http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r)
	fail := f.fail
	f.mu.Unlock()
	if fail {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if r.URL.Path == "/v1/search" {
		fmt.Fprint(w, f.geo)
		return
	}
	q := r.URL.Query()
	if q.Get("latitude") == "999.0000" {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":true,"reason":"Latitude must be in range of -90 to 90"}`)
		return
	}
	body := map[string]any{"utc_offset_seconds": 3600, "timezone": "Europe/Berlin",
		"current": map[string]any{"time": "2026-12-03T10:15", "temperature_2m": f.curTemp, "relative_humidity_2m": 81,
			"apparent_temperature": 4.9, "is_day": 1, "precipitation": f.curPrec, "weather_code": f.curCode,
			"pressure_msl": 1012.34, "wind_speed_10m": f.curWind, "wind_direction_10m": 240, "wind_gusts_10m": 30.1, "uv_index": 1.0}}
	if q.Get("hourly") != "" {
		var times, codes, days []any
		var temps, probs, precs []any
		for i := 0; i < 7*24; i++ {
			ts := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Hour)
			times = append(times, ts.Format("2006-01-02T15:04"))
			temps = append(temps, f.temp(i))
			precs = append(precs, f.precip(i))
			probs = append(probs, 40)
			codes = append(codes, 3)
			if h := ts.Hour(); h >= 8 && h < 16 {
				days = append(days, 1)
			} else {
				days = append(days, 0)
			}
		}
		body["hourly"] = map[string]any{"time": times, "temperature_2m": temps, "precipitation_probability": probs,
			"precipitation": precs, "weather_code": codes, "is_day": days}
		var dt, dc, dmax, dmin, sr, ss, dps, dpp, dw []any
		for i := 0; i < 7; i++ {
			d := time.Date(2026, 12, 3+i, 0, 0, 0, 0, time.UTC)
			dt = append(dt, d.Format("2006-01-02"))
			dc = append(dc, 61)
			dmax = append(dmax, 8.1)
			dmin = append(dmin, 2.3)
			sr = append(sr, d.Format("2006-01-02")+"T08:00")
			ss = append(ss, d.Format("2006-01-02")+"T16:20")
			dps = append(dps, 4.2)
			dpp = append(dpp, 80)
			dw = append(dw, 25.0)
		}
		body["daily"] = map[string]any{"time": dt, "weather_code": dc, "temperature_2m_max": dmax, "temperature_2m_min": dmin,
			"sunrise": sr, "sunset": ss, "precipitation_sum": dps, "precipitation_probability_max": dpp, "wind_speed_10m_max": dw}
	}
	_ = json.NewEncoder(w).Encode(body)
}

// testNow is 10:15 local time (UTC+1) on the fixture's first day.
var testNow = time.Date(2026, 12, 3, 9, 15, 0, 0, time.UTC)

// newHandler returns a started handler with manual refreshes and the fake API.
func newHandler(t *testing.T, api *fakeAPI, cfg string, home bool) (*handler, *fakeSink) {
	t.Helper()
	s := newSink()
	h := &handler{api: api.client(), now: func() time.Time { return testNow }, manual: true, dataDir: t.TempDir(), locale: "de"}
	var lat, lon float64
	if home {
		lat, lon = 48.137, 11.575
	}
	if err := h.start(context.Background(), s, json.RawMessage(cfg), lat, lon, home); err != nil {
		t.Fatal(err)
	}
	return h, s
}

// refreshAll refreshes every worker once.
func refreshAll(h *handler) {
	h.mu.Lock()
	ws := make([]*worker, 0, len(h.workers))
	for _, w := range h.workers {
		ws = append(ws, w)
	}
	h.mu.Unlock()
	for _, w := range ws {
		w.refresh(context.Background())
	}
}

func call(t *testing.T, h *handler, action string, payload any) (map[string]any, error) {
	t.Helper()
	b, _ := json.Marshal(payload)
	raw, err := h.Action(context.Background(), action, b)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out, nil
}

func errCodeOf(err error) string {
	if e, ok := err.(*pluginsdk.Error); ok {
		return e.Code
	}
	return ""
}
