// Command plugin-weather shows the weather at the home and at further places
// as HomeSphere devices (see plugin/plugin.yaml). Data: Open-Meteo.com (CC BY
// 4.0), optionally its DWD ICON model for Germany.
package main

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// sink is what the plugin reports to (the SDK client).
type sink interface {
	UpsertDevice(pluginsdk.Device) error
	RemoveDevice(extID string) error
	StateWithReason(extCapID string, avail pluginsdk.Availability, reason string, reported any) error
	Logf(level, format string, args ...any)
}

type handler struct {
	mu      sync.Mutex
	out     sink
	ctx     context.Context
	locale  string
	cfg     config
	stored  []place // added in the UI (places.json)
	home    *place  // the HomeSphere location, nil if none
	dataDir string
	workers map[string]*worker

	api    *omClient
	now    func() time.Time
	manual bool // no background loops: tests call refresh themselves
}

func main() { pluginsdk.Run("weather", &handler{}) }

func (h *handler) clock() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

func (h *handler) Start(ctx context.Context, c *pluginsdk.Client, raw json.RawMessage) error {
	h.mu.Lock()
	h.locale = c.Locale()
	if h.dataDir == "" {
		h.dataDir = os.Getenv(pluginsdk.EnvData)
	}
	h.mu.Unlock()
	lat, lon, _, ok := c.Location()
	return h.start(ctx, c, raw, lat, lon, ok)
}

// start returns at once; the first requests happen in the workers.
func (h *handler) start(ctx context.Context, out sink, raw json.RawMessage, lat, lon float64, hasLoc bool) error {
	cfg, err := parseConfig(raw)
	if err != nil {
		out.Logf("warn", "Weather plugin configuration invalid, using defaults: %v", err)
		cfg = defaultConfig()
	}
	places, skipped, lerr := store{h.dataDir}.load()
	if lerr != nil {
		out.Logf("warn", "reading the places added in the UI failed: %v", lerr)
	}
	for _, s := range skipped {
		out.Logf("warn", "skipped a stored place, %s", s)
	}
	h.mu.Lock()
	h.out, h.ctx = out, ctx
	if h.api == nil {
		h.api = newClient()
	}
	h.cfg, h.stored = cfg, places
	h.workers = map[string]*worker{}
	h.setHome(lat, lon, hasLoc)
	h.reconcile()
	h.mu.Unlock()
	return nil
}

func (h *handler) setHome(lat, lon float64, ok bool) {
	if !ok || !validCoords(lat, lon) {
		h.home = nil
		return
	}
	h.home = &place{ID: homeID, Name: text(h.locale, "home"), Latitude: lat, Longitude: lon}
}

// LocationChanged applies a new home location at once.
func (h *handler) LocationChanged(_ context.Context, lat, lon float64, _ string, ok bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.workers == nil { // before Start finished: Start reads the location itself
		return nil
	}
	h.setHome(lat, lon, ok)
	h.reconcile()
	return nil
}

// ConfigChanged applies a new configuration live; an invalid one is rejected.
func (h *handler) ConfigChanged(_ context.Context, raw json.RawMessage) error {
	cfg, err := parseConfig(raw)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cfg = cfg
	h.reconcile()
	return nil
}

// desired is the places that should have a device: the home (unless turned
// off in the configuration) and the stored ones; a stored place at the home's
// coordinates is still its own device.
func (h *handler) desired() []place {
	var out []place
	if h.cfg.UseHome && h.home != nil {
		out = append(out, *h.home)
	}
	return append(out, h.stored...)
}

// reconcile starts workers for new or changed places, stops those no longer
// wanted (removing their devices) and restarts all when the configuration
// changed. The caller holds h.mu.
func (h *handler) reconcile() {
	want := map[string]place{}
	for _, p := range h.desired() {
		want[p.ID] = p
	}
	for id, w := range h.workers {
		p, ok := want[id]
		if ok && w.place == p && w.cfg == h.cfg && w.locale == h.locale {
			continue
		}
		w.stop()
		delete(h.workers, id)
		if !ok {
			if err := h.out.RemoveDevice(deviceID(w.place)); err != nil {
				h.out.Logf("warn", "removing a device failed: %v", err)
			}
		}
	}
	for _, p := range h.desired() {
		if _, ok := h.workers[p.ID]; ok {
			continue
		}
		w := newWorker(h, p)
		h.workers[p.ID] = w
		if err := h.out.UpsertDevice(device(h.locale, h.cfg.Source, p, nil, time.Time{})); err != nil {
			h.out.Logf("warn", "reporting the weather of %s failed: %v", p.Name, err)
		}
		if !h.manual {
			w.start(h.ctx)
		}
	}
}

func (h *handler) Command(_ context.Context, extCapID, name string, _ map[string]any) error {
	return pluginsdk.Errorf("unsupported", "the weather has no commands (%s/%s)", extCapID, name)
}

func (h *handler) Snapshot(context.Context, string) ([]byte, string, error) {
	return nil, "", pluginsdk.Errorf("unsupported", "the weather plugin has no snapshots")
}
