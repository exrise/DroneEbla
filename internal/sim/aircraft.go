package sim

import (
	"fmt"
	"math"
	"sort"
)

// aircraftMax — сколько самолётов рода kind помещается на площадке здания b.
func (w *World) aircraftMax(b *Building, kind string) float64 {
	bt := w.cat.BuildingByID[b.Type]
	return float64(max(bt.AircraftMax[kind], bt.Aircraft[kind]))
}

// evacuateAircraft перегоняет самолёты захватываемого аэродрома на ближайшие свои площадки с местом; часть машин
// (rules.capture_aircraft_loss) теряется, трофеев захватчику не достаётся.
func (w *World) evacuateAircraft(from *Building) {
	if len(from.Aircraft) == 0 {
		return
	}
	var bases []*Building
	for _, b := range w.buildingsByID() {
		if b.ID != from.ID && b.Side == from.Side && b.Operational() && b.Aircraft != nil {
			bases = append(bases, b)
		}
	}
	sort.SliceStable(bases, func(i, j int) bool {
		return dist(from.X, from.Y, bases[i].X, bases[i].Y) < dist(from.X, from.Y, bases[j].X, bases[j].Y)
	})
	kinds := make([]string, 0, len(from.Aircraft))
	for k := range from.Aircraft {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	saved, total := 0.0, 0.0
	for _, k := range kinds {
		n := from.Aircraft[k]
		total += n
		left := n * (1 - w.cat.Rules.CaptureAircraftLoss)
		for _, b := range bases {
			if left <= 0 {
				break
			}
			room := math.Max(0, w.aircraftMax(b, k)-b.Aircraft[k])
			move := math.Min(room, left)
			if move > 0 {
				b.Aircraft[k] += move
				left -= move
				saved += move
			}
		}
		from.Aircraft[k] = 0
	}
	if total >= 1 {
		w.LogAt(from.Side, 2, fmt.Sprintf("Эвакуация авиации (%s): спасено %.0f из %.0f самолётов", from.Name, saved, total), from.X, from.Y)
	}
}
