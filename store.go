package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// storeFile is the list of places added in the UI, in the plugin's data
// directory.
const storeFile = "places.json"

const (
	maxPlaces  = 20
	maxNameLen = 100
)

// place is one location with a weather device.
type place struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Detail    string  `json:"detail,omitempty"` // region and country, for the overview
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

const homeID = "home"

// placeID is the stable ID of a place, derived from its coordinates (rounded
// to about 100 m) so the same place is never added twice.
func placeID(lat, lon float64) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("%.3f,%.3f", lat, lon)))
	return "wx" + hex.EncodeToString(sum[:5])
}

func validCoords(lat, lon float64) bool {
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && lat == lat && lon == lon
}

func checkName(n string) error {
	if strings.TrimSpace(n) == "" {
		return errors.New("name is required")
	}
	if utf8.RuneCountInString(n) > maxNameLen {
		return fmt.Errorf("name is longer than %d characters", maxNameLen)
	}
	for _, r := range n {
		if unicode.IsControl(r) {
			return errors.New("name contains control characters")
		}
	}
	return nil
}

func sortPlaces(p []place) {
	sort.SliceStable(p, func(i, j int) bool {
		a, b := strings.ToLower(p[i].Name), strings.ToLower(p[j].Name)
		if a != b {
			return a < b
		}
		return p[i].ID < p[j].ID
	})
}

// store persists the places added in the UI. A zero dir means no storage.
type store struct{ dir string }

func (s store) path() string { return filepath.Join(s.dir, storeFile) }

type storedList struct {
	Places []place `json:"places"`
}

// load reads the list. A missing file is an empty list; invalid records and
// repeated places are skipped and reported in skipped (no values).
func (s store) load() (places []place, skipped []string, err error) {
	if s.dir == "" {
		return nil, nil, nil
	}
	raw, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var l storedList
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, nil, fmt.Errorf("%s is not valid JSON: %w", storeFile, err)
	}
	seen := map[string]bool{}
	for i, p := range l.Places {
		switch {
		case checkName(p.Name) != nil:
			skipped = append(skipped, fmt.Sprintf("#%d: invalid name", i+1))
		case !validCoords(p.Latitude, p.Longitude):
			skipped = append(skipped, fmt.Sprintf("#%d: invalid coordinates", i+1))
		default:
			p.ID = placeID(p.Latitude, p.Longitude)
			if seen[p.ID] {
				skipped = append(skipped, fmt.Sprintf("#%d: place repeated", i+1))
				continue
			}
			seen[p.ID] = true
			places = append(places, p)
		}
	}
	return places, skipped, nil
}

// save writes the list atomically (temporary file in the same directory,
// synced, then renamed) with mode 0600.
func (s store) save(places []place) error {
	if s.dir == "" {
		return errors.New("no data directory")
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if places == nil {
		places = []place{}
	}
	raw, err := json.MarshalIndent(storedList{Places: places}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, storeFile+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path())
}
