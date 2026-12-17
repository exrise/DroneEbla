package sim

import (
	"fmt"
	"os"
	"testing"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/world"
)

// TestAnchorsProbe печатает число фронтовых тайлов по направлениям для набора опорных точек: на старте и в сохранении
// из DRONEEBLA_PROBE_SAVE (если задано). Нужен для подбора rules.json → directions.
func TestAnchorsProbe(t *testing.T) {
	if os.Getenv("DRONEEBLA_PROBE") == "" {
		t.Skip("DRONEEBLA_PROBE не задан")
	}
	cat, err := data.Load("")
	if err != nil {
		t.Fatal(err)
	}
	m, err := world.Load()
	if err != nil {
		t.Fatal(err)
	}
	sets := map[string][]data.DirAnchor{
		"current": cat.Rules.Directions,
		"B":       {{Name: "Киев", Lon: 30.8, Lat: 51.0}, {Name: "Харьков", Lon: 36.5, Lat: 50.0}, {Name: "Донбасс", Lon: 38.0, Lat: 48.3}, {Name: "Крым", Lon: 34.0, Lat: 46.8}},
		"C":       {{Name: "Киев", Lon: 31.0, Lat: 51.0}, {Name: "Харьков", Lon: 36.0, Lat: 50.2}, {Name: "Донбасс", Lon: 38.2, Lat: 48.4}, {Name: "Крым", Lon: 34.5, Lat: 47.0}},
		"E":       {{Name: "Киев", Lon: 30.8, Lat: 51.0}, {Name: "Харьков", Lon: 36.5, Lat: 50.0}, {Name: "Донбасс", Lon: 38.4, Lat: 48.6}, {Name: "Крым", Lon: 36.6, Lat: 46.9}},
		"F":       {{Name: "Киев", Lon: 30.8, Lat: 51.0}, {Name: "Харьков", Lon: 36.5, Lat: 50.0}, {Name: "Донбасс", Lon: 38.6, Lat: 48.7}, {Name: "Крым", Lon: 37.2, Lat: 47.0}},
		"G":       {{Name: "Киев", Lon: 30.8, Lat: 51.0}, {Name: "Харьков", Lon: 36.5, Lat: 50.0}, {Name: "Донбасс", Lon: 38.4, Lat: 48.9}, {Name: "Крым", Lon: 36.0, Lat: 47.0}},
	}
	worlds := map[string]*World{}
	worlds["start"] = New(cat, m, false)
	if p := os.Getenv("DRONEEBLA_PROBE_SAVE"); p != "" {
		w, err := Load(p, cat, m)
		if err != nil {
			t.Fatal(err)
		}
		worlds["save"] = w
	}
	for wn, w := range worlds {
		w.updateFrontTiles()
		for sn, set := range sets {
			cat.Rules.Directions = set
			w.dirMap = nil
			var cnt [2][NumDir]int
			for s := 0; s < 2; s++ {
				for _, i := range w.FrontTiles(s) {
					cnt[s][w.TileDir(i)]++
				}
			}
			fmt.Printf("%-6s %-8s RU %v UA %v\n", wn, sn, cnt[0], cnt[1])
		}
	}
}
