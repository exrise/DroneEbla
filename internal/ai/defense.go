package ai

import (
	"math"
	"sort"

	"github.com/exrise/droneebla/internal/sim"
)

// defense — прикрытие ценных объектов ПВО и очерёдность ремонта.
func (a *AI) defense(w *sim.World, v *sim.View) {
	if a.due("defense", v.Time, a.cfg.AdEveryMin) {
		a.coverKeyObjects(w, v)
	}
	a.repairOrder(w, v)
	if a.due("pullback", v.Time, 60) {
		a.pullBack(w, v)
	}
	if a.cfg.FireNoDrones && a.due("fire", v.Time, 60) {
		a.fireDiscipline(w, v)
	}
}

// fireDiscipline: тяжёлая ПВО (С-300/400, Patriot…) берегёт дорогие ракеты от дронов, если рядом есть
// лёгкая ПВО, МОГ или дроны-перехватчики; без прикрытия она стреляет по всему.
func (a *AI) fireDiscipline(w *sim.World, v *sim.View) {
	var light []sim.Unit
	for _, u := range v.Units {
		if ut := a.cat.UnitByID[u.Type]; ut != nil && ut.Kind == "ad" && !ut.Heavy {
			light = append(light, u)
		}
	}
	for _, u := range v.Units {
		ut := a.cat.UnitByID[u.Type]
		if ut == nil || ut.Kind != "ad" || !ut.Heavy || u.Fire == 2 {
			continue
		}
		want := 0
		for _, l := range light {
			if dist(u.X, u.Y, l.X, l.Y) <= ut.RangeKm {
				want = 1
				break
			}
		}
		if u.Fire != want {
			a.cmd(w, sim.Command{Kind: sim.CmdFireMode, ID: u.ID, Int: want})
		}
	}
}

func (a *AI) desiredCover(weight float64) int {
	if weight >= 8 {
		return 2
	}
	return 1
}

// coverKeyObjects переставляет ПВО к объектам, у которых прикрытия нет.
func (a *AI) coverKeyObjects(w *sim.World, v *sim.View) {
	type ad struct {
		u    sim.Unit
		x, y float64 // где юнит будет стоять (конец маршрута, если он в пути)
		rng  float64
	}
	var units []ad
	for _, u := range v.Units {
		ut := a.cat.UnitByID[u.Type]
		if ut != nil && ut.Kind == "ad" && ut.RangeKm > 0 {
			x, y := u.X, u.Y
			if n := len(u.Path); n > 0 {
				x, y = u.Path[n-1].X, u.Path[n-1].Y
			}
			units = append(units, ad{u, x, y, ut.RangeKm * 0.8})
		}
	}
	if len(units) == 0 {
		return
	}
	var keys []sim.Building
	for _, b := range v.Buildings {
		if b.Built >= 1 && a.cfg.Protect[b.Type] > 0 {
			keys = append(keys, b)
		}
	}
	covers := func(i int, b sim.Building) bool {
		return dist(units[i].x, units[i].y, b.X, b.Y) <= units[i].rng
	}
	cover := make([]int, len(keys))
	for k, b := range keys {
		for i := range units {
			if covers(i, b) {
				cover[k]++
			}
		}
	}
	// Самые ценные объекты без нужного прикрытия.
	var need []int
	for k, b := range keys {
		if cover[k] < a.desiredCover(a.cfg.Protect[b.Type]) {
			need = append(need, k)
		}
	}
	sort.Slice(need, func(i, j int) bool {
		wi, wj := a.cfg.Protect[keys[need[i]].Type], a.cfg.Protect[keys[need[j]].Type]
		if wi != wj {
			return wi > wj
		}
		return keys[need[i]].ID < keys[need[j]].ID
	})
	moves := 0
	used := map[int]bool{}
	for _, k := range need {
		if moves >= a.cfg.AdMovesMax {
			break
		}
		b := keys[k]
		best, bestD := -1, math.Inf(1)
		for i := range units {
			u := units[i].u
			if used[i] || u.State != sim.UnitDeployed || v.Time-a.lastMove[u.ID] < a.cfg.AdMoveCooldown {
				continue
			}
			// Побитый комплекс к фронту не посылаем: пусть чинится.
			if a.damaged(u) && a.nearFront(w, b.X, b.Y) {
				continue
			}
			d := dist(u.X, u.Y, b.X, b.Y)
			// Юнит, который ничего не прикрывает (только что выпущен на заводе далеко от нужных объектов),
			// едет на любое расстояние; занятые — не дальше ad_move_max_km.
			if d >= bestD || (d > a.cfg.AdMoveMaxKm && !a.idleAD(i, keys, covers)) {
				continue
			}
			if !a.leavesGap(units[i].u, i, keys, cover, covers) {
				best, bestD = i, d
			}
		}
		if best < 0 {
			continue
		}
		u := units[best].u
		// Время записываем и при отказе («нет пути»): иначе бот шлёт тот же приказ каждый цикл.
		a.lastMove[u.ID] = v.Time
		if a.cmd(w, sim.Command{Kind: sim.CmdMove, ID: u.ID, X: b.X, Y: b.Y}) == "" {
			used[best] = true
			moves++
		}
	}
}

// idleAD — юнит i не прикрывает ни одного ценного объекта.
func (a *AI) idleAD(i int, keys []sim.Building, covers func(int, sim.Building) bool) bool {
	for _, b := range keys {
		if covers(i, b) {
			return false
		}
	}
	return true
}

// leavesGap — оставит ли уход юнита i без нужного прикрытия объект, который он сейчас прикрывает.
func (a *AI) leavesGap(u sim.Unit, i int, keys []sim.Building, cover []int, covers func(int, sim.Building) bool) bool {
	for k, b := range keys {
		if covers(i, b) && cover[k]-1 < a.desiredCover(a.cfg.Protect[b.Type]) {
			return true
		}
	}
	return false
}

// repairOrder: пока ждут важные здания, малоценные не чинятся.
func (a *AI) repairOrder(w *sim.World, v *sim.View) {
	if a.cfg.RepairMinWeight <= 0 {
		return
	}
	keyWaiting := false
	for _, b := range v.Buildings {
		if b.Built >= 1 && b.Repair && !b.Repairing && b.HP < b.MaxHP-0.01 && a.cfg.Protect[b.Type] >= a.cfg.RepairMinWeight {
			keyWaiting = true
			break
		}
	}
	for _, b := range v.Buildings {
		if b.Built < 1 || b.HP >= b.MaxHP-0.01 {
			if a.repairOff[b.ID] {
				a.cmd(w, sim.Command{Kind: sim.CmdRepair, ID: b.ID, Int: 1})
				delete(a.repairOff, b.ID)
			}
			continue
		}
		low := a.cfg.Protect[b.Type] < a.cfg.RepairMinWeight
		switch {
		case keyWaiting && low && b.Repair && !b.Repairing:
			if a.cmd(w, sim.Command{Kind: sim.CmdRepair, ID: b.ID, Int: 0}) == "" {
				a.repairOff[b.ID] = true
			}
		case !keyWaiting && a.repairOff[b.ID]:
			a.cmd(w, sim.Command{Kind: sim.CmdRepair, ID: b.ID, Int: 1})
			delete(a.repairOff, b.ID)
		}
	}
}

// damaged — юнит потерял половину прочности или больше.
func (a *AI) damaged(u sim.Unit) bool {
	ut := a.cat.UnitByID[u.Type]
	return ut != nil && u.HP < ut.HP*0.5
}

// nearFront — точка так близко к фронту, что развёрнутая техника там не чинится.
func (a *AI) nearFront(w *sim.World, x, y float64) bool {
	m := w.Map()
	for _, i := range w.FrontTiles(a.side) {
		fx, fy := m.TileCenter(i%m.W, i/m.W)
		if dist(fx, fy, x, y) <= a.cat.Rules.UnitRepairKm {
			return true
		}
	}
	return false
}

// pullBack отводит побитую технику от фронта на ближайший свой объект в тылу, где она восстановится.
func (a *AI) pullBack(w *sim.World, v *sim.View) {
	var rear []sim.Building
	rearDone := false
	for _, u := range v.Units {
		if u.State != sim.UnitDeployed || !a.damaged(u) || !a.nearFront(w, u.X, u.Y) {
			continue
		}
		if !rearDone {
			rearDone = true
			for _, b := range v.Buildings {
				if b.Built >= 1 && b.Type != "bridge" && !a.nearFront(w, b.X, b.Y) {
					rear = append(rear, b)
				}
			}
		}
		best, bestD := -1, math.Inf(1)
		for i, b := range rear {
			if d := dist(u.X, u.Y, b.X, b.Y); d < bestD {
				best, bestD = i, d
			}
		}
		if best < 0 {
			continue
		}
		a.lastMove[u.ID] = v.Time
		a.cmd(w, sim.Command{Kind: sim.CmdMove, ID: u.ID, X: rear[best].X, Y: rear[best].Y})
	}
}
