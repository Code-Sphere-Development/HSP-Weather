package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlaceID(t *testing.T) {
	if placeID(53.5501, 10.0001) != placeID(53.55, 10) {
		t.Error("nearby coordinates must give the same place")
	}
	if placeID(53.55, 10) == placeID(53.56, 10) {
		t.Error("different places share an ID")
	}
	if !strings.HasPrefix(placeID(1, 2), "wx") {
		t.Error("ID format")
	}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := store{dir}
	if p, sk, err := s.load(); p != nil || sk != nil || err != nil {
		t.Errorf("empty store: %v %v %v", p, sk, err)
	}
	in := []place{{Name: "Köln", Detail: "NRW, Deutschland", Latitude: 50.94, Longitude: 6.96}}
	if err := s.save(in); err != nil {
		t.Fatal(err)
	}
	out, skipped, err := s.load()
	if err != nil || len(skipped) != 0 || len(out) != 1 || out[0].Name != "Köln" || out[0].ID != placeID(50.94, 6.96) || out[0].Detail != "NRW, Deutschland" {
		t.Errorf("%v %v %v", out, skipped, err)
	}
	if err := (store{}).save(in); err == nil {
		t.Error("saving without a directory")
	}
	if p, _, err := (store{}).load(); p != nil || err != nil {
		t.Error("loading without a directory")
	}
	// Saving an empty list keeps a valid file.
	if err := s.save(nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, storeFile))
	if !strings.Contains(string(raw), `"places": []`) {
		t.Errorf("file %s", raw)
	}
}

func TestSortPlaces(t *testing.T) {
	ps := []place{{ID: "b", Name: "berlin"}, {ID: "a", Name: "Zuhause"}, {ID: "c", Name: "Aachen"}, {ID: "a2", Name: "Berlin"}}
	sortPlaces(ps)
	var got []string
	for _, p := range ps {
		got = append(got, p.ID)
	}
	if strings.Join(got, ",") != "c,a2,b,a" {
		t.Errorf("order %v", got)
	}
}
