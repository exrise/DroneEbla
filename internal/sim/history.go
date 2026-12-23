package sim

import (
	"math"
)

// HistPoint — снимок партии стороны для графиков.
type HistPoint struct {
	Time   float64 // игровое время, мин
	Tiles  int     // своих тайлов
	Income float64 // доход, в час
	Losses float64 // потери людей на фронте с начала партии, тыс.
}

const (
	histEveryMin = 180 // раз в 3 игровых часа
	histMax      = 240 // при переполнении остаётся каждый второй снимок
)

// history пополняет графики обеих сторон.
func (w *World) history() {
	if !w.War() {
		return
	}
	for s := 0; s < 2; s++ {
		sd := w.Sides[s]
		if n := len(sd.History); n > 0 && w.Time-sd.History[n-1].Time < histEveryMin {
			continue
		}
		tiles := 0
		for i := range w.Owner {
			if w.OwnerSide(i) == s {
				tiles++
			}
		}
		sd.History = append(sd.History, HistPoint{Time: w.Time, Tiles: tiles, Income: sd.Income, Losses: sd.Stats.LostMen})
		if len(sd.History) > histMax {
			keep := sd.History[:0]
			for i := len(sd.History) % 2; i < len(sd.History); i += 2 {
				keep = append(keep, sd.History[i])
			}
			sd.History = keep
		}
	}
}

// estimateError — насколько разведка может ошибаться в силе противника на фронте.
const estimateError = 0.2

// estimateEnemy обновляет разведывательную оценку силы противника на направлениях. Оценка грубая: с ошибкой до
// estimateError и округлением, поэтому точных чужих данных игрок не получает. Случайность берётся из зерна партии и
// времени, а не из общего генератора, чтобы оценки не влияли на ход игры.
func (w *World) estimateEnemy(s int) {
	sd := w.Sides[s]
	e := w.Sides[1-s]
	for d := 0; d < NumDir; d++ {
		h := uint64(w.Seed) ^ uint64(w.Time)*2654435761 ^ uint64(s*NumDir+d+1)*11400714819323198485
		h ^= h >> 31
		h *= 0x9E3779B97F4A7C15
		h ^= h >> 29
		k := 1 + estimateError*(float64(h%2001)/1000-1)
		v := e.Dirs[d].Power * k
		if e.Dirs[d].Tiles == 0 {
			v = 0
		}
		// Две значащие цифры.
		if v >= 10 {
			step := math.Pow(10, math.Floor(math.Log10(v))-1)
			v = math.Round(v/step) * step
		} else {
			v = math.Round(v)
		}
		sd.EnemyEst[d] = v
	}
	sd.EnemyEstAt = w.Time
}
