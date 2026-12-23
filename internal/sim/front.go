package sim

import (
	"fmt"
	"math"

	"github.com/exrise/droneebla/internal/data"
)

// updateFrontTiles пересчитывает фронтовые тайлы обеих сторон.
func (w *World) updateFrontTiles() {
	if w.m == nil {
		return
	}
	w.frontT[0], w.frontT[1] = w.frontT[0][:0], w.frontT[1][:0]
	for i := range w.Owner {
		if !w.groundTile(i) {
			continue
		}
		s := w.OwnerSide(i)
		front := false
		w.neighbors4(i, func(j int) {
			if w.groundTile(j) && w.Owner[j] != w.Owner[i] {
				front = true
			}
		})
		if front {
			w.frontT[s] = append(w.frontT[s], i)
		}
	}
}

// FrontTiles — фронтовые тайлы стороны.
func (w *World) FrontTiles(s int) []int { return w.frontT[s] }

// dirPower — боевая мощь пула направления (без снабжения).
func (w *World) dirPower(s, d int) float64 {
	sd := w.Sides[s]
	f := sd.Dirs[d]
	art := f.Artillery * 0.05
	if sd.Res[data.ResAmmo] < 1 {
		art *= 0.2
	}
	armor := f.Armor * 0.03
	if sd.Res[data.ResFuel] < 1 {
		armor *= 0.3
	}
	fpv := f.FPVPow * 0.003
	return f.Men + armor + art + fpv
}

// supply — снабжение направления: доля целых логистических узлов.
func (w *World) supply(s, d int) float64 {
	cur, max := 0.0, 0.0
	for _, b := range w.buildingsByID() {
		if b.Side != s {
			continue
		}
		bt := w.cat.BuildingByID[b.Type]
		if bt.Supply <= 0 || b.Built < 1 {
			continue
		}
		bd := b.Dir
		if bd < 0 {
			bd = w.PointDir(b.X, b.Y)
		}
		if bd != d {
			continue
		}
		cur += bt.Supply * b.frac()
		max += bt.Supply
	}
	if max == 0 {
		return w.cat.Rules.SupplyMin
	}
	return clamp(cur/max, w.cat.Rules.SupplyMin, 1)
}

// airSupport — бонус тактической авиации и потери от ПВО.
func (w *World) airSupport(s, d int, cx, cy float64, dtH float64) float64 {
	r := w.cat.Rules
	planes := 0.0
	var fields []*Building
	for _, b := range w.buildingsByID() {
		if b.Side != s || b.Aircraft == nil || b.Aircraft["tactical"] <= 0 || !b.Operational() {
			continue
		}
		if dist(b.X, b.Y, cx, cy) <= r.AirBonusKm {
			planes += b.Aircraft["tactical"] * b.frac()
			fields = append(fields, b)
		}
	}
	// Вражеское ПВО у фронта.
	ad := 0
	for _, u := range w.unitsByID() {
		if u.Side == s || u.State != UnitDeployed {
			continue
		}
		ut := w.cat.UnitByID[u.Type]
		if ut.Kind == "ad" && ut.RangeKm >= 20 && dist(u.X, u.Y, cx, cy) <= 120 {
			ad++
		}
	}
	supp := math.Min(0.8, 0.1*float64(ad))
	bonus := planes * r.AirBonusPerPlane * (1 - supp)
	// Потери самолётов.
	if ad > 0 && planes > 0 && len(fields) > 0 && w.War() {
		loss := r.AirLossPerAD * float64(ad) * dtH
		for _, b := range fields {
			share := b.Aircraft["tactical"] * b.frac() / planes
			b.Aircraft["tactical"] = math.Max(0, b.Aircraft["tactical"]-loss*share)
		}
	}
	return 1 + bonus
}

// front — шаг наземной войны.
func (w *World) front(dtMin float64) {
	r := w.cat.Rules
	w.FrontAcc += dtMin
	if w.FrontAcc < r.FrontStepMin {
		return
	}
	step := w.FrontAcc
	w.FrontAcc = 0
	w.frontSummary(step)
	dtH := step / 60
	w.updateFrontTiles()

	// Центры направлений и плотность сил.
	var dens [2][NumDir]float64
	for s := 0; s < 2; s++ {
		sd := w.Sides[s]
		var cnt [NumDir]int
		var sx, sy [NumDir]float64
		for _, i := range w.frontT[s] {
			d := w.TileDir(i)
			cnt[d]++
			cx, cy := w.m.TileCenter(i%w.m.W, i/w.m.W)
			sx[d] += cx
			sy[d] += cy
		}
		w.flowIdle(s, cnt, step)
		for d := 0; d < NumDir; d++ {
			f := &sd.Dirs[d]
			f.Tiles = cnt[d]
			f.Supply = w.supply(s, d)
			if cnt[d] > 0 {
				f.Air = w.airSupport(s, d, sx[d]/float64(cnt[d]), sy[d]/float64(cnt[d]), dtH)
			} else {
				f.Air = 1
			}
			mor := MoraleFront(r, sd.Morale)
			f.Power = w.dirPower(s, d) * f.Supply * mor * f.Air
			if cnt[d] > 0 {
				dens[s][d] = f.Power / float64(cnt[d])
			}
		}
	}
	if !w.War() {
		return
	}

	// Атаки по тайлам: для каждого тайла противника берётся лучшее
	// соотношение сил среди соседних атакующих тайлов.
	thr := r.FrontThreshold
	if thr <= 0 {
		thr = 1.25
	}
	type cap struct{ tile, side int }
	var captures []cap
	best := map[int]float64{}
	for s := 0; s < 2; s++ {
		sd := w.Sides[s]
		attKs := []float64{0, 0.5, 1.0}
		defKs := []float64{1.3, 1.0, 0.85}
		e := 1 - s
		ed := w.Sides[e]
		for k := range best {
			delete(best, k)
		}
		for _, i := range w.frontT[s] {
			d := w.TileDir(i)
			attK := attKs[sd.DirPosture[d]]
			if attK == 0 {
				continue
			}
			att := dens[s][d] * attK * w.mainEffort(s, i) * (0.75 + 0.5*w.rng.Float64())
			w.neighbors4(i, func(j int) {
				if !w.groundTile(j) || w.OwnerSide(j) != e {
					return
				}
				dj := w.TileDir(j)
				def := dens[e][dj] * defKs[ed.DirPosture[dj]] * w.mainEffort(e, j) * w.terrain(j)
				if def <= 0 {
					def = 0.01
				}
				if ratio := att / def; ratio > best[j] {
					best[j] = ratio
				}
			})
		}
		for _, j := range sortedKeys(best) { // порядок захватов влияет на исход
			ratio := best[j]
			if ratio <= thr {
				continue
			}
			w.Pressure[j] += float32(math.Min(0.25, r.FrontAttack*(ratio-thr)) * step / r.FrontStepMin)
			if w.Pressure[j] >= float32(r.FrontCapture) {
				captures = append(captures, cap{j, s})
			}
		}
	}
	// Затухание давления.
	for i := range w.Pressure {
		if w.Pressure[i] > 0 {
			w.Pressure[i] = float32(math.Max(0, float64(w.Pressure[i])-0.002*step/r.FrontStepMin))
		}
	}
	for _, c := range captures {
		if w.OwnerSide(c.tile) != c.side {
			w.captureTile(c.tile, c.side)
		}
	}

	// Потери: пропорциональны силе противника на направлении.
	for s := 0; s < 2; s++ {
		sd := w.Sides[s]
		e := 1 - s
		for d := 0; d < NumDir; d++ {
			f := &sd.Dirs[d]
			if f.Tiles == 0 {
				continue
			}
			ep := w.Sides[e].Dirs[d].Power
			ratio := 1.0
			if f.Power > 0 {
				ratio = clamp(ep/f.Power, r.FrontLossRatioMin, r.FrontLossRatioMax)
			}
			k := r.FrontLoss * ratio * step / r.FrontStepMin * MoraleLosses(r, sd.Morale)
			if sd.DirPosture[d] == PostureOffense {
				k *= 1.6
			} else if sd.DirPosture[d] == PostureDefense {
				k *= 0.7
			}
			if w.Sides[e].DirPosture[d] == PostureOffense {
				k *= 1.3
			}
			men := f.Men * k
			f.Men -= men
			f.Losses += men
			sd.LossAcc += men
			sd.Stats.LostMen += men
			sd.Stats.LostArmor += f.Armor * k * 0.8
			sd.Stats.LostArtillery += f.Artillery * k * 0.5
			f.Armor -= f.Armor * k * 0.8
			f.Artillery -= f.Artillery * k * 0.5
			lost := math.Min(0.5, k*8)
			f.FPV -= f.FPV * lost
			f.FPVPow -= f.FPVPow * lost
		}
	}
}

// nearFront — есть ли фронтовой тайл стороны s не дальше km от точки (x, y).
func (w *World) nearFront(s int, x, y, km float64) bool {
	for _, f := range w.frontT[s] {
		fx, fy := w.m.TileCenter(f%w.m.W, f/w.m.W)
		if dist(fx, fy, x, y) <= km {
			return true
		}
	}
	return false
}

// mainEffort — множитель направления главного удара.
func (w *World) mainEffort(s, i int) float64 {
	sd := w.Sides[s]
	if !sd.HasMain {
		return 1
	}
	cx, cy := w.m.TileCenter(i%w.m.W, i/w.m.W)
	if dist(cx, cy, sd.MainX, sd.MainY) <= w.cat.Rules.MainEffortKm {
		return w.cat.Rules.MainEffortMult
	}
	if w.PointDir(sd.MainX, sd.MainY) == w.TileDir(i) {
		return 0.8
	}
	return 1
}

// terrain — оборонительный множитель тайла.
func (w *World) terrain(i int) float64 {
	r := w.cat.Rules
	k := 1.0
	if w.m.Flags[i]&1 != 0 {
		k *= r.RiverDefense
	}
	if w.m.Flags[i]&8 != 0 {
		k *= r.UrbanDefense
	}
	if f := w.Fort[i]; f > 0 {
		k *= 1 + float64(f)*r.FortPerLevel
	}
	return k
}

// captureTile передаёт тайл стороне s.
func (w *World) captureTile(i, s int) {
	r := w.cat.Rules
	old := w.OwnerSide(i)
	w.Owner[i] = uint8(s + 1)
	w.nextVictory = 0
	d := w.TileDir(i)
	w.Sides[s].Dirs[d].Gained++
	w.Sides[s].Stats.TilesTaken++
	if old >= 0 {
		w.Sides[old].Dirs[d].Lost++
		w.Sides[old].Stats.TilesLost++
	}
	w.Captures = append(w.Captures, Capture{Tile: int32(i), Side: int8(s), Time: float32(w.Time)})
	w.Pressure[i] = 0
	w.Fort[i] = 0
	delete(w.FortJobs, i)
	cx, cy := w.m.TileCenter(i%w.m.W, i/w.m.W)
	half := w.m.TileKm / 2
	for _, b := range w.buildingsByID() {
		if math.Abs(b.X-cx) <= half && math.Abs(b.Y-cy) <= half && b.Side != s {
			w.missionCaptured(b)
			w.evacuateAircraft(b)
			b.HP *= 1 - r.CaptureDamage
			b.Side = s
			b.Masked = false
			w.LogAt(s, 1, "Захвачен объект: "+b.Name, b.X, b.Y)
			w.LogAt(old, 2, "Потерян объект: "+b.Name, b.X, b.Y)
			delete(w.Sides[s].Known, b.ID)
			w.Sides[old].Known[b.ID] = &Contact{ID: b.ID, Type: b.Type, X: b.X, Y: b.Y, Seen: w.Time, HP: b.frac(), Source: "потерян"}
		}
	}
	for _, u := range w.unitsByID() {
		id := u.ID
		if u.Side != s && w.tileOf(u.X, u.Y) == i {
			w.retreat(id, u, i)
			delete(w.Sides[s].Known, id) // старая метка на захваченной территории не нужна
		}
	}
	if ci, ok := w.cityAt[i]; ok {
		c := w.m.Cities[ci]
		if c.Pop >= 20000 {
			k := r.MoraleCity * math.Max(0.3, float64(c.Pop)/500000)
			if w.Sides[s].CitySeen[ci] > 0 {
				k *= r.MoraleCityRepeat // повторный захват того же города — малая награда
			}
			w.Sides[s].CitySeen[ci]++
			w.missionCityTaken(s, ci)
			w.addMorale(s, w.moraleGain(s, "city", k))
			if old >= 0 {
				w.addMorale(old, -k)
				w.LogAt(old, 2, fmt.Sprintf("Потерян город: %s", c.Name), c.X, c.Y)
			}
			w.LogAt(s, 1, fmt.Sprintf("Взят город: %s", c.Name), c.X, c.Y)
		}
	}
}

// frontSummary раз в игровой час подводит итоги по направлениям.
func (w *World) frontSummary(step float64) {
	// Подсветка захватов живёт 3 игровых часа.
	keep := w.Captures[:0]
	for _, c := range w.Captures {
		if w.Time-float64(c.Time) < 180 {
			keep = append(keep, c)
		}
	}
	w.Captures = keep
	w.FrontHour += step
	if w.FrontHour < 60 {
		return
	}
	w.FrontHour = 0
	for s := 0; s < 2; s++ {
		sd := w.Sides[s]
		text := ""
		lvl := 0
		for d := 0; d < NumDir; d++ {
			f := &sd.Dirs[d]
			f.GainedH, f.LostH = f.Gained, f.Lost
			f.Gained, f.Lost = 0, 0
			if f.GainedH == 0 && f.LostH == 0 {
				continue
			}
			if text != "" {
				text += "; "
			}
			text += fmt.Sprintf("%s: +%d / −%d км²", DirNames[d], f.GainedH*25, f.LostH*25)
			if f.LostH-f.GainedH >= 4 {
				lvl = 1 // всплывает только заметная потеря (≥ 100 км² за час)
			}
		}
		if text != "" {
			w.Log(s, lvl, "Фронт за час — "+text)
		}
	}
}

// retreat отводит юнит с захваченного противником тайла на ближайший свой в радиусе retreat_tiles
// (с потерей части прочности); если своего тайла рядом нет (окружение) — юнит гибнет.
func (w *World) retreat(id uint32, u *Unit, from int) {
	r := w.cat.Rules
	ut := w.cat.UnitByID[u.Type]
	fx, fy := from%w.m.W, from/w.m.W
	best, bd := -1, math.Inf(1)
	for dy := -r.RetreatTiles; dy <= r.RetreatTiles; dy++ {
		for dx := -r.RetreatTiles; dx <= r.RetreatTiles; dx++ {
			if !w.m.In(fx+dx, fy+dy) {
				continue
			}
			j := w.m.Idx(fx+dx, fy+dy)
			if w.m.Terrain[j] != 1 || w.OwnerSide(j) != u.Side {
				continue
			}
			if d := float64(dx*dx + dy*dy); d < bd {
				best, bd = j, d
			}
		}
	}
	u.HP -= ut.HP * r.RetreatDamage
	if best < 0 || u.HP <= 0 {
		w.Sides[u.Side].Stats.UnitsLost++
		w.Sides[1-u.Side].Stats.UnitsKilled++
		w.LogAt(u.Side, 2, "Юнит уничтожен при отступлении: "+ut.Name, u.X, u.Y)
		w.delUnit(id)
		w.sens.valid = false
		return
	}
	cx, cy := w.m.TileCenter(best%w.m.W, best/w.m.W)
	w.LogAt(u.Side, 2, "Юнит отошёл с потерянной позиции: "+ut.Name, cx, cy)
	u.X, u.Y = cx, cy
	u.Path, u.PathRail, u.PathWait = nil, nil, nil
	u.State, u.Timer = UnitDeploying, ut.DeployMin
	u.Busy = 0
	w.sens.valid = false
}

// idleFlowPerHour — доля лишних сил направления, которая за час переходит к соседям.
const idleFlowPerHour = 0.2

// shortFrontTiles — направление с меньшим числом фронтовых тайлов считается коротким: держит силы не выше
// shortFrontDensity средней плотности остальных направлений на тайл, остальное уходит к соседям.
const (
	shortFrontTiles   = 5
	shortFrontDensity = 2.0
)

// flowIdle переводит силы направления без фронта (линия ушла к соседу) и излишки направления с очень коротким фронтом
// к направлениям с нормальным фронтом: сначала к ближайшим по порядку Киев–Харьков–Донбасс–Крым, иначе ко всем
// пропорционально длине линии.
func (w *World) flowIdle(s int, cnt [NumDir]int, stepMin float64) {
	sd := w.Sides[s]
	k := 1 - math.Pow(1-idleFlowPerHour, stepMin/60)
	// Средняя плотность сил на тайл у направлений с нормальным фронтом.
	var dens [5]float64
	longTiles := 0
	for d := 0; d < NumDir; d++ {
		if cnt[d] >= shortFrontTiles {
			f := sd.Dirs[d]
			longTiles += cnt[d]
			dens[0] += f.Men
			dens[1] += f.Armor
			dens[2] += f.Artillery
			dens[3] += f.FPV
			dens[4] += f.FPVPow
		}
	}
	recv := func(n int) bool {
		if longTiles > 0 {
			return cnt[n] >= shortFrontTiles
		}
		return cnt[n] > 0 // нормального фронта нет нигде: принимает любой с фронтом
	}
	moved := false
	for d := 0; d < NumDir; d++ {
		f := &sd.Dirs[d]
		vals := [5]*float64{&f.Men, &f.Armor, &f.Artillery, &f.FPV, &f.FPVPow}
		if cnt[d] >= shortFrontTiles {
			// Фронт расширился: накопленный резерв возвращается в бой.
			for i, v := range vals {
				x := f.Reserve[i] * k
				f.Reserve[i] -= x
				*v += x
			}
			continue
		}
		toReserve := longTiles > 0 && cnt[d] > 0
		var out [5]float64
		any := false
		for i, v := range vals {
			keep := 0.0
			if toReserve {
				keep = dens[i] / float64(longTiles) * float64(cnt[d]) * shortFrontDensity
			}
			x := (*v - keep) * k
			if toReserve {
				// Узкий фронт: излишек копится в резерве направления, нехватка добирается из него.
				if x < 0 {
					x = math.Max(x, -f.Reserve[i])
				}
				f.Reserve[i] += x
				*v -= x
				continue
			}
			// Резерв направления без фронта уходит вместе с пулом.
			r := f.Reserve[i] * k
			f.Reserve[i] -= r
			*v += r
			x = (*v - keep) * k
			if x > 0 {
				out[i] = x
				any = true
			}
		}
		if toReserve {
			continue
		}
		if !any || out[0]+out[1]+out[2]+out[3] < 1e-9 {
			continue
		}
		var share [NumDir]float64
		sum := 0.0
		for _, n := range []int{d - 1, d + 1} {
			if n >= 0 && n < NumDir && recv(n) {
				share[n] = float64(cnt[n])
				sum += share[n]
			}
		}
		if sum == 0 {
			for n := 0; n < NumDir; n++ {
				if n != d && recv(n) {
					share[n] = float64(cnt[n])
					sum += share[n]
				}
			}
		}
		if sum == 0 {
			continue
		}
		for i, v := range vals {
			*v -= out[i]
		}
		for n := 0; n < NumDir; n++ {
			if share[n] == 0 {
				continue
			}
			r := share[n] / sum
			t := &sd.Dirs[n]
			t.Men += out[0] * r
			t.Armor += out[1] * r
			t.Artillery += out[2] * r
			t.FPV += out[3] * r
			t.FPVPow += out[4] * r
		}
		moved = true
	}
	if moved && w.Time-sd.IdleFlowLog >= 360 {
		sd.IdleFlowLog = w.Time
		w.Log(s, 0, "Войска с направлений без фронта переходят на соседние участки")
	}
}

// fedDirs возвращает доли пополнений, оставляя только направления с фронтовыми тайлами (если они есть).
func (sd *Side) fedDirs() (alloc [NumDir]float64, sum float64) {
	any := false
	for d := range sd.Dirs {
		if sd.Dirs[d].Tiles > 0 {
			any = true
		}
	}
	for d := range alloc {
		if !any || sd.Dirs[d].Tiles > 0 {
			alloc[d] = sd.DirAlloc[d]
			sum += alloc[d]
		}
	}
	if sum <= 0 { // доли выставлены только на пустые направления — делим поровну между теми, где есть фронт
		for d := range alloc {
			if !any || sd.Dirs[d].Tiles > 0 {
				alloc[d] = 1
				sum++
			}
		}
	}
	return
}
