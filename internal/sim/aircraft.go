package sim

import (
	"fmt"
	"github.com/exrise/droneebla/internal/data"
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

// AircraftRoom — сколько самолётов вида kind ещё поместится на работающих аэродромах стороны
// с учётом тех, что уже в пути.
func AircraftRoom(cat *data.Catalog, buildings []Building, deliveries []Delivery, side int, kind string) float64 {
	room := 0.0
	for i := range buildings {
		b := &buildings[i]
		bt := cat.BuildingByID[b.Type]
		if b.Side != side || !b.Operational() || bt == nil {
			continue
		}
		room += math.Max(0, float64(max(bt.AircraftMax[kind], bt.Aircraft[kind]))-b.Aircraft[kind])
	}
	for _, d := range deliveries {
		if k, ok := data.AircraftKind(d.Item); ok && k == kind {
			room -= d.Amount
		}
	}
	return math.Max(0, room)
}

// AircraftReason — почему самолёт нельзя заказать сейчас ("" — можно). Общая проверка для симуляции и интерфейса.
func AircraftReason(o data.AircraftOrder, side int, res data.Res, used int, room float64) string {
	if o.Limit > 0 && used >= o.Limit {
		return fmt.Sprintf("Больше машин на хранении нет (не больше %d за партию)", o.Limit)
	}
	if room < 1-1e-9 {
		return "Нет своего аэродрома со свободным местом"
	}
	cost := data.ToRes(o.Cost)
	if res[data.ResMoney] < cost[data.ResMoney] {
		return "Нужно " + data.MoneyText(side, cost[data.ResMoney])
	}
	if !res.Covers(cost, 1) {
		return "Не хватает ресурсов"
	}
	return ""
}

// ownBuildings — копии зданий стороны в порядке номеров.
func (w *World) ownBuildings(s int) []Building {
	var out []Building
	for _, b := range w.buildingsByID() {
		if b.Side == s {
			out = append(out, *b)
		}
	}
	return out
}

// orderAircraft — приказ заказать самолёт: плата сразу, машина придёт через срок заказа.
func (w *World) orderAircraft(s int, id string) string {
	sd := w.Sides[s]
	for _, o := range w.cat.Sides[s].AircraftOrders {
		if o.ID != id {
			continue
		}
		room := AircraftRoom(w.cat, w.ownBuildings(s), sd.Deliveries, s, o.Kind)
		if e := AircraftReason(o, s, sd.Res, sd.AirUsed[o.LimitKey()], room); e != "" {
			return e
		}
		cost := data.ToRes(o.Cost)
		sd.Res.Add(cost, -1)
		w.spend(s, SpendOrders, cost[data.ResMoney])
		if sd.AirUsed == nil {
			sd.AirUsed = map[string]int{}
		}
		sd.AirUsed[o.LimitKey()]++
		at := w.Time + o.Days*24*60
		if w.Cheat {
			at = w.Time
		}
		sd.Deliveries = append(sd.Deliveries, Delivery{Name: o.Name, Item: "ac:" + o.Kind, Amount: 1, At: at})
		w.Log(s, 0, fmt.Sprintf("Заказано: %s, будет через %s", o.Name, fmtHours(o.Days*24)))
		return ""
	}
	return "Нет такого заказа"
}

// addAircraft сажает до n самолётов вида kind на свои работающие аэродромы, начиная с самого свободного.
// Возвращает, сколько не поместилось, и аэродром, принявший первые машины.
func (w *World) addAircraft(s int, kind string, n float64) (left float64, at *Building) {
	for n > 1e-9 {
		var best *Building
		room := 0.0
		for _, b := range w.buildingsByID() {
			if b.Side != s || !b.Operational() {
				continue
			}
			if r := w.aircraftMax(b, kind) - b.Aircraft[kind]; r > room+1e-9 {
				best, room = b, r
			}
		}
		if best == nil || room < 1-1e-9 {
			break
		}
		move := math.Min(n, room)
		if best.Aircraft == nil {
			best.Aircraft = map[string]float64{}
		}
		best.Aircraft[kind] += move
		n -= move
		if at == nil {
			at = best
		}
	}
	return math.Max(0, n), at
}

// aircraftArrives принимает поставку самолётов. false — часть машин ждёт места на аэродроме.
func (w *World) aircraftArrives(s int, d *Delivery) bool {
	kind, _ := data.AircraftKind(d.Item)
	left, at := w.addAircraft(s, kind, d.Amount)
	if at != nil {
		w.LogAt(s, 1, fmt.Sprintf("Самолёты прибыли: %s → %s", d.Name, at.Name), at.X, at.Y)
	}
	if left < 1e-9 {
		return true
	}
	d.Amount, d.At = left, w.Time+60
	if !d.Held {
		d.Held = true
		w.Log(s, 2, "Самолётам негде сесть: нет своего аэродрома со свободным местом — "+d.Name)
	}
	return false
}
