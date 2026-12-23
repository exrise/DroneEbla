package ai

import "github.com/exrise/droneebla/internal/sim"

const assessHours = 6

// Оценка соотношения сил по итогам боёв — только из того, что видит сторона: наши захваты и потери тайлов,
// давление противника на наши тайлы и наши потери людей. Противника напрямую не оцениваем (туман войны).
const (
	assessLosing  = -1
	assessEven    = 0
	assessWinning = 1
)

// sampleFront раз в игровой час запоминает итоги боёв по направлениям и мораль.
func (a *AI) sampleFront(w *sim.World, v *sim.View) {
	if !v.War || v.Time < a.histAt+60 {
		return
	}
	a.histAt = v.Time
	for d := 0; d < sim.NumDir; d++ {
		f := v.Front[d]
		a.netHist[d] = append(a.netHist[d], float64(f.GainedH-f.LostH))
		a.lossHist[d] = append(a.lossHist[d], f.Losses-a.lastLoss[d])
		a.lastLoss[d] = f.Losses
		if len(a.netHist[d]) > assessHours {
			a.netHist[d] = a.netHist[d][1:]
			a.lossHist[d] = a.lossHist[d][1:]
		}
	}
}

// pressureByDir — среднее давление противника на наш фронтовой тайл по направлениям.
func (a *AI) pressureByDir(w *sim.World, v *sim.View) (pn [sim.NumDir]float64) {
	var cnt [sim.NumDir]int
	for _, i := range w.FrontTiles(a.side) {
		if i < 0 || i >= len(v.Pressure) {
			continue
		}
		d := w.TileDir(i)
		cnt[d]++
		pn[d] += float64(v.Pressure[i]) / 255
	}
	for d := range pn {
		if cnt[d] > 0 {
			pn[d] /= float64(cnt[d])
		}
	}
	return
}

// dirAssess оценивает направление: проигрываем, равно или выигрываем.
func (a *AI) dirAssess(v *sim.View, d int, pn float64) int {
	f := v.Front[d]
	if f.Tiles == 0 {
		return assessEven
	}
	net, loss := 0.0, 0.0
	for _, x := range a.netHist[d] {
		net += x
	}
	for _, x := range a.lossHist[d] {
		loss += x
	}
	switch {
	case net <= -3 || (net < 0 && pn >= 0.3) || (f.Men > 0 && loss > 0.25*(f.Men+loss)):
		return assessLosing
	case net >= 3 && pn < 0.1:
		return assessWinning
	}
	return assessEven
}
