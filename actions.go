package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

func errCode(code, msg string) error { return pluginsdk.Errorf(code, "%s", msg) }

// decode reads an object payload and rejects unknown fields.
func decode(raw json.RawMessage, v any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errCode("invalid_args", "payload is not the expected JSON object")
	}
	return nil
}

// Action implements the actions of the UI pages (all admin-only, see
// plugin.yaml): list, search, add, remove.
func (h *handler) Action(ctx context.Context, action string, payload json.RawMessage) (json.RawMessage, error) {
	var (
		res any
		err error
	)
	switch action {
	case "list":
		res = h.actionList()
	case "search":
		res, err = h.actionSearch(ctx, payload)
	case "add":
		res, err = h.actionAdd(payload)
	case "remove":
		res, err = h.actionRemove(payload)
	default:
		return nil, pluginsdk.Errorf("unknown_action", "unknown action %q", action)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(res)
}

type placeInfo struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Detail    string  `json:"detail"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Home      bool    `json:"home"`
	Status    string  `json:"status"` // ok, error or pending
}

// actionList lists the places sorted by name; the home comes first in the
// sort like any other place (it is just named "Zuhause").
func (h *handler) actionList() any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var ps []place
	for _, p := range h.desired() {
		ps = append(ps, p)
	}
	sortPlaces(ps)
	out := []placeInfo{}
	for _, p := range ps {
		st := "pending"
		if w := h.workers[p.ID]; w != nil {
			w.mu.Lock()
			switch {
			case w.failing:
				st = "error"
			case w.fc != nil:
				st = "ok"
			}
			w.mu.Unlock()
		}
		out = append(out, placeInfo{ID: p.ID, Name: p.Name, Detail: p.Detail, Latitude: p.Latitude, Longitude: p.Longitude,
			Home: p.ID == homeID, Status: st})
	}
	return map[string]any{"places": out, "home_available": h.home != nil, "home_enabled": h.cfg.UseHome}
}

func (h *handler) actionSearch(ctx context.Context, payload json.RawMessage) (any, error) {
	var in struct {
		Query string `json:"query"`
	}
	if err := decode(payload, &in); err != nil {
		return nil, err
	}
	q := strings.TrimSpace(in.Query)
	if utf8.RuneCountInString(q) < 2 || utf8.RuneCountInString(q) > 100 {
		return nil, errCode("query_length", "the search text needs 2 to 100 characters")
	}
	h.mu.Lock()
	api, lang := h.api, normalizeLocale(h.locale)
	h.mu.Unlock()
	res, err := api.search(ctx, q, lang)
	if err != nil {
		return nil, errCode("search_failed", "the place search is not available")
	}
	return map[string]any{"results": res}, nil
}

// actionAdd adds a place by name and coordinates; the page takes both from a
// search result (coordinates typed by hand are the optional fallback).
func (h *handler) actionAdd(payload json.RawMessage) (any, error) {
	var in struct {
		Name      string   `json:"name"`
		Detail    string   `json:"detail"`
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
	}
	if err := decode(payload, &in); err != nil {
		return nil, err
	}
	if in.Latitude == nil || in.Longitude == nil || !validCoords(*in.Latitude, *in.Longitude) {
		return nil, errCode("invalid_coordinates", "latitude must be -90 to 90 and longitude -180 to 180")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = formatCoords(*in.Latitude, *in.Longitude)
	}
	if err := checkName(name); err != nil {
		return nil, errCode("invalid_name", err.Error())
	}
	detail := strings.TrimSpace(in.Detail)
	if utf8.RuneCountInString(detail) > maxNameLen {
		detail = ""
	}
	p := place{ID: placeID(*in.Latitude, *in.Longitude), Name: name, Detail: detail, Latitude: *in.Latitude, Longitude: *in.Longitude}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.workers == nil {
		return nil, errCode("not_ready", "the plugin is still starting")
	}
	for _, s := range h.stored {
		if s.ID == p.ID {
			return nil, errCode("duplicate", "this place is already added")
		}
	}
	if len(h.stored) >= maxPlaces {
		return nil, errCode("limit", "too many places")
	}
	next := append(append([]place{}, h.stored...), p)
	if err := (store{h.dataDir}).save(next); err != nil {
		h.out.Logf("warn", "saving the places failed: %v", err)
		return nil, errCode("storage", "the place could not be saved")
	}
	h.stored = next
	h.reconcile()
	return map[string]any{"id": p.ID, "name": p.Name}, nil
}

func (h *handler) actionRemove(payload json.RawMessage) (any, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := decode(payload, &in); err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if in.ID == homeID {
		return nil, errCode("home_fixed", "the home location is set under Settings and in the plugin configuration")
	}
	var next []place
	var name string
	found := false
	for _, s := range h.stored {
		if s.ID == in.ID {
			found, name = true, s.Name
			continue
		}
		next = append(next, s)
	}
	if !found {
		return nil, errCode("not_found", "unknown place")
	}
	if err := (store{h.dataDir}).save(next); err != nil {
		h.out.Logf("warn", "saving the places failed: %v", err)
		return nil, errCode("storage", "the place could not be saved")
	}
	h.stored = next
	h.reconcile()
	return map[string]any{"name": name}, nil
}

func formatCoords(lat, lon float64) string {
	return strings.TrimRight(strings.TrimRight(strconvF(lat), "0"), ".") + ", " + strings.TrimRight(strings.TrimRight(strconvF(lon), "0"), ".")
}
