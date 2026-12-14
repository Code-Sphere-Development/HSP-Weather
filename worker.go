package main

import (
	"context"
	"sync"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// worker polls the weather of one place: the current weather every
// CurrentMinutes, the forecast every ForecastMinutes (or when it no longer
// covers today).
type worker struct {
	h      *handler
	place  place
	cfg    config // the configuration the worker was started with
	locale string
	out    sink
	api    *omClient
	now    func() time.Time

	cancel context.CancelFunc
	done   chan struct{}

	mu      sync.Mutex // guards the fields below (refresh runs in one goroutine, tests read)
	fc      *forecast
	failing bool // the last request failed (a warning is logged once per change)
	lastErr string
}

func newWorker(h *handler, p place) *worker {
	return &worker{h: h, place: p, cfg: h.cfg, locale: h.locale, out: h.out, api: h.api, now: h.clock}
}

func (w *worker) start(ctx context.Context) {
	ctx, w.cancel = context.WithCancel(ctx)
	w.done = make(chan struct{})
	go func() {
		defer close(w.done)
		w.loop(ctx)
	}()
}

func (w *worker) stop() {
	if w.cancel != nil {
		w.cancel()
	}
}

func (w *worker) loop(ctx context.Context) {
	for {
		w.refresh(ctx)
		t := time.NewTimer(w.cfg.currentEvery())
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// needFull says whether this request has to bring the forecast.
func (w *worker) needFull(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.fc == nil || now.Sub(w.fc.At) >= w.cfg.forecastEvery() || !w.fc.covers(now.In(w.fc.zone()))
}

// refresh fetches and reports the weather once.
func (w *worker) refresh(ctx context.Context) {
	now := w.now()
	full := w.needFull(now)
	data, err := w.api.fetch(ctx, w.cfg.Source, w.place.Latitude, w.place.Longitude, full)
	if ctx.Err() != nil {
		return // shutting down or replaced: says nothing about the service
	}
	if err != nil {
		w.fail(err)
		return
	}
	w.mu.Lock()
	recovered := w.failing
	w.failing, w.lastErr = false, ""
	if data.Forecast != nil {
		data.Forecast.At = now
		w.fc = data.Forecast
	}
	d := derived{cur: data.Cur, fc: w.fc}
	if full && w.fc != nil && !w.fc.covers(data.Cur.Time) {
		d.fc = nil // an answer that lacks today is not used for today's values
	}
	w.mu.Unlock()
	if recovered {
		w.out.Logf("info", "weather of %s available again", w.place.Name)
	}
	if data.Forecast != nil {
		if err := w.out.UpsertDevice(device(w.locale, w.cfg.Source, w.place, data.Forecast, data.Cur.Time)); err != nil {
			w.out.Logf("warn", "reporting the weather of %s failed: %v", w.place.Name, err)
		}
	}
	w.report(d)
}

// fail marks every capability unavailable; the log gets one warning per
// change from working to failing.
func (w *worker) fail(err error) {
	w.mu.Lock()
	first := !w.failing
	w.failing, w.lastErr = true, err.Error()
	w.mu.Unlock()
	if first {
		w.out.Logf("warn", "weather of %s unavailable: %v", w.place.Name, err)
	}
	reason := text(w.locale, "unreachable")
	for _, id := range capIDs(w.place) {
		_ = w.out.StateWithReason(id, pluginsdk.Unavailable, reason, nil)
	}
}

func (w *worker) report(d derived) {
	id := deviceID(w.place) + "/"
	_ = w.out.StateWithReason(id+keyWeather, pluginsdk.Available, "", weatherState(d))
	for _, s := range sensors {
		v := s.value(d)
		if v == nil {
			_ = w.out.StateWithReason(id+s.key, pluginsdk.Unknown, "", nil)
			continue
		}
		_ = w.out.StateWithReason(id+s.key, pluginsdk.Available, "", map[string]any{"value": num(v)})
	}
	for _, t := range sunTimes {
		v := d.todayText(t.value)
		if v == "" {
			_ = w.out.StateWithReason(id+t.key, pluginsdk.Unknown, "", nil)
			continue
		}
		_ = w.out.StateWithReason(id+t.key, pluginsdk.Available, "", map[string]any{"value": v})
	}
	_ = w.out.StateWithReason(id+keyIsDay, pluginsdk.Available, "", map[string]any{"on": d.cur.IsDay})
	if d.fc == nil {
		_ = w.out.StateWithReason(id+keyRainNow, pluginsdk.Unknown, "", nil)
		_ = w.out.StateWithReason(id+keyFrost, pluginsdk.Unknown, "", nil)
		return
	}
	_ = w.out.StateWithReason(id+keyRainNow, pluginsdk.Available, "", map[string]any{"on": d.rainSoon()})
	_ = w.out.StateWithReason(id+keyFrost, pluginsdk.Available, "", map[string]any{"on": d.frostTonight()})
}
