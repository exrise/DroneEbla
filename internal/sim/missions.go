package sim

import (
	"fmt"
	"sort"
	"strings"

	"github.com/exrise/droneebla/internal/data"
)

// MissionView — задание для интерфейса.
type MissionView struct {
	ID       string
	Title    string
	Hint     string
	Progress float64
	Target   float64
	Done     bool
	Failed   bool
	Reward   string
	Group    string
}

func missionCount(m *data.MissionDef) int {
	if m.Count < 1 {
		return 1
	}
	return m.Count
}

func missionFrac(m *data.MissionDef) float64 {
	if m.HpFrac <= 0 {
		return 0.1
	}
	return m.HpFrac
}

// matches — подходит ли здание под задание.
func (w *World) missionMatches(m *data.MissionDef, b *Building) bool {
	switch m.Kind {
	case "disable_building":
		return b.Name == m.Target
	case "disable_type":
		if b.Type != m.Target {
			return false
		}
	case "hit_region":
		if m.Target != "" && b.Type != m.Target {
			return false
		}
	default:
		return false
	}
	if m.RadiusKm > 0 {
		x, y := w.m.Project(m.Lon, m.Lat)
		return dist(b.X, b.Y, x, y) <= m.RadiusKm
	}
	return true
}

// missionBuildingHit вызывается, когда здание b противника получило урон.
func (w *World) missionBuildingHit(attacker int, b *Building, hpBefore float64) {
	sd := w.Sides[attacker]
	for _, a := range w.cat.Sides[attacker].Aid {
		m := a.Mission
		if m == nil || sd.AidDone[a.ID] || sd.MissionFail[a.ID] || !buildingMission(m.Kind) {
			continue
		}
		if w.countHit(sd, a.ID, m, b, hpBefore) {
			w.grantAid(attacker, a, "Задание выполнено: ")
		}
	}
	w.sanctionBuildingHit(attacker, b, hpBefore)
}

// cityOwner — владелец города по названию (-1, если нет такого).
func (w *World) cityOwner(name string) int {
	for _, c := range w.m.Cities {
		if c.Name == name {
			if i := w.tileOf(c.X, c.Y); i >= 0 {
				return w.OwnerSide(i)
			}
		}
	}
	return -1
}

// missionTick проверяет задания на удержание.
func (w *World) missionTick(s int, a data.AidPackage) {
	sd := w.Sides[s]
	m := a.Mission
	if (m.Kind != "hold" && m.Kind != "protect") || sd.AidDone[a.ID] || sd.MissionFail[a.ID] || w.HoursSinceWar() < m.Hours {
		return
	}
	if m.Kind == "protect" {
		w.grantAid(s, a, "Задание выполнено: ") // провал фиксирует missionLost
		return
	}
	if w.cityOwner(m.Target) == s {
		w.grantAid(s, a, "Задание выполнено: ")
		return
	}
	sd.MissionFail[a.ID] = true
	w.Log(s, 2, "Задание провалено: "+missionTitle(a))
}

func missionTitle(a data.AidPackage) string {
	if a.Title != "" {
		return a.Title
	}
	return a.Name
}

func (w *World) rewardText(s int, a data.AidPackage) string {
	var parts []string
	ids := make([]string, 0, len(a.Items))
	for id := range a.Items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if id == "res:money" {
			parts = append(parts, "Деньги "+data.MoneyText(s, a.Items[id]))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s ×%.0f", w.cat.ItemName(id), a.Items[id]))
	}
	if a.Morale != 0 {
		parts = append(parts, fmt.Sprintf("мораль %+.0f", a.Morale))
	}
	return strings.Join(parts, ", ")
}

// missionViews — задания стороны для интерфейса.
func (w *World) missionViews(s int) []MissionView {
	sd := w.Sides[s]
	var out []MissionView
	for _, a := range w.cat.Sides[s].Aid {
		m := a.Mission
		if m == nil {
			continue
		}
		mv := MissionView{ID: a.ID, Title: missionTitle(a), Hint: a.Hint, Done: sd.AidDone[a.ID], Failed: sd.MissionFail[a.ID], Reward: w.rewardText(s, a)}
		switch m.Kind {
		case "hold", "protect":
			mv.Target = m.Hours
			mv.Progress = w.HoursSinceWar()
			if mv.Progress > mv.Target {
				mv.Progress = mv.Target
			}
		case "shoot_down":
			mv.Target = float64(missionCount(m))
			mv.Progress = float64(sd.MissionCount[a.ID])
			if mv.Done {
				mv.Progress = mv.Target
			}
		case "repel":
			mv.Target = float64(missionCount(m))
			if sd.Wave.Hits == 0 {
				mv.Progress = float64(sd.Wave.Downed)
			}
			if mv.Done {
				mv.Progress = mv.Target
			}
		case "recapture":
			mv.Target = 1
			if mv.Done {
				mv.Progress = 1
			}
		default:
			mv.Target = float64(missionCount(m))
			mv.Progress = float64(len(sd.MissionSeen[a.ID]))
			if mv.Done {
				mv.Progress = mv.Target
			}
		}
		mv.Group = a.Group
		out = append(out, mv)
	}
	return out
}

// buildingMission — задание засчитывается по поражению зданий противника.
func buildingMission(kind string) bool {
	switch kind {
	case "disable_building", "disable_type", "hit_region":
		return true
	}
	return false
}

// missionLost вызывается, когда здание b получило урон: потеря охраняемого объекта проваливает задание «защитить».
func (w *World) missionLost(b *Building, hpBefore float64) {
	sd := w.Sides[b.Side]
	for _, a := range w.cat.Sides[b.Side].Aid {
		m := a.Mission
		if m == nil || m.Kind != "protect" || sd.AidDone[a.ID] || sd.MissionFail[a.ID] || b.Type != m.Target {
			continue
		}
		frac := missionFrac(m)
		if hpBefore > b.MaxHP*frac && b.HP <= b.MaxHP*frac {
			sd.MissionFail[a.ID] = true
			w.Log(b.Side, 2, "Задание провалено: "+missionTitle(a)+" ("+b.Name+")")
		}
	}
}

// missionCaptured вызывается до передачи здания противнику: захват охраняемого объекта проваливает задание «защитить».
func (w *World) missionCaptured(b *Building) {
	sd := w.Sides[b.Side]
	for _, a := range w.cat.Sides[b.Side].Aid {
		m := a.Mission
		if m == nil || m.Kind != "protect" || sd.AidDone[a.ID] || sd.MissionFail[a.ID] || b.Type != m.Target {
			continue
		}
		sd.MissionFail[a.ID] = true
		w.Log(b.Side, 2, "Задание провалено: "+missionTitle(a)+" ("+b.Name+" захвачен)")
	}
}

// missionDowned вызывается, когда сторона by сбила боеприпас m.
func (w *World) missionDowned(by int, m *data.MunitionType) {
	if m.Kind == "decoy" || m.Kind == "recon" {
		return
	}
	sd := w.Sides[by]
	for _, a := range w.cat.Sides[by].Aid {
		t := a.Mission
		if t == nil || t.Kind != "shoot_down" || sd.AidDone[a.ID] {
			continue
		}
		switch t.Target {
		case "", "any":
		case "drone", "cruise", "ballistic", "rocket":
			if m.Kind != t.Target {
				continue
			}
		default:
			if m.ID != t.Target {
				continue
			}
		}
		sd.MissionCount[a.ID]++
		if sd.MissionCount[a.ID] >= missionCount(t) {
			w.grantAid(by, a, "Задание выполнено: ")
		}
	}
}

// waveEvent учитывает событие налёта на сторону s: сбитую цель или долетевший боеприпас.
func (w *World) waveEvent(s int, downed bool) {
	wv := &w.Sides[s].Wave
	if downed {
		wv.Downed++
	} else {
		wv.Hits++
	}
	wv.Last = w.Time
}

// waveTick закрывает волну, когда налёт стих на raidQuietMin минут: полностью отбитая волна засчитывается заданиям «отбить налёт».
func (w *World) waveTick(s int) {
	sd := w.Sides[s]
	wv := sd.Wave
	if wv.Downed+wv.Hits == 0 || w.Time-wv.Last < raidQuietMin {
		return
	}
	sd.Wave = Wave{}
	if wv.Hits > 0 {
		return
	}
	for _, a := range w.cat.Sides[s].Aid {
		if t := a.Mission; t != nil && t.Kind == "repel" && !sd.AidDone[a.ID] && wv.Downed >= missionCount(t) {
			w.grantAid(s, a, "Задание выполнено: ")
		}
	}
}

// startSide — кому принадлежал тайл на начало войны (-1 — никому).
func (w *World) startSide(i int) int { return int(w.m.Initial[i]) - 1 }

// missionCityTaken вызывается, когда сторона s взяла город ci: заданиям «вернуть город» засчитываются
// только города, бывшие у противника на начало войны.
func (w *World) missionCityTaken(s, ci int) {
	sd := w.Sides[s]
	c := w.m.Cities[ci]
	if i := w.tileOf(c.X, c.Y); i < 0 || w.startSide(i) != 1-s {
		return
	}
	for _, a := range w.cat.Sides[s].Aid {
		t := a.Mission
		if t == nil || t.Kind != "recapture" || sd.AidDone[a.ID] {
			continue
		}
		if t.Target == c.Name || (t.Target == "" && c.Pop >= 200000) {
			w.grantAid(s, a, "Задание выполнено: ")
		}
	}
}
