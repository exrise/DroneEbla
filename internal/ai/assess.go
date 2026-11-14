package ai

import (
	"fmt"
	"strings"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
)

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
	a.moraleHist = append(a.moraleHist, v.Morale)
	if len(a.moraleHist) > 12 {
		a.moraleHist = a.moraleHist[1:]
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

// dirAssess оценивает направление: проигрываем, равно или выигрываем; text — пояснение для командующего.
func (a *AI) dirAssess(v *sim.View, d int, pn float64) (verdict int, text string) {
	f := v.Front[d]
	if f.Tiles == 0 {
		return assessEven, "фронта нет"
	}
	net, loss := 0.0, 0.0
	for _, x := range a.netHist[d] {
		net += x
	}
	for _, x := range a.lossHist[d] {
		loss += x
	}
	text = fmt.Sprintf("за %d ч тайлов %+.0f, наши потери %.0f тыс., давление %.2f", len(a.netHist[d]), net, loss, pn)
	switch {
	case net <= -3 || (net < 0 && pn >= 0.3) || (f.Men > 0 && loss > 0.25*(f.Men+loss)):
		return assessLosing, text
	case net >= 3 && pn < 0.1:
		return assessWinning, text
	}
	return assessEven, text
}

func verdictName(x int) string {
	switch x {
	case assessLosing:
		return "проигрываем"
	case assessWinning:
		return "выигрываем"
	}
	return "равно"
}

// alarms — тревожные факты о состоянии стороны для командующего.
func (a *AI) alarms(v *sim.View) []string {
	var out []string
	ms := a.moneyScale(v)
	if res := a.base.ImportReserve * ms; v.Res[data.ResMoney] < res {
		out = append(out, fmt.Sprintf("Казна пуста: %.0f при резерве %.0f. Пропаганда, наём и закупки недоступны; не заказывай лишнего.", v.Res[data.ResMoney], res))
	}
	if v.Res[data.ResAmmo] < 1 {
		out = append(out, "Боеприпасов нет: артиллерия воюет на 20% силы.")
	}
	if v.Res[data.ResFuel] < 1 {
		out = append(out, "Топлива нет: бронетехника воюет на 30% силы.")
	}
	if n := len(a.moraleHist); n >= 6 {
		if drop := a.moraleHist[0] - a.moraleHist[n-1]; drop >= 5 {
			out = append(out, fmt.Sprintf("Мораль упала на %.0f за %d ч (сейчас %.0f).", drop, n, v.Morale))
		}
	}
	var full []string
	for i, k := range data.ResKeys {
		if i == data.ResMoney {
			continue
		}
		if c := v.StorageCap[k]; c > 0 && v.Res[i] >= c*0.98 {
			full = append(full, k)
		}
	}
	if len(full) > 0 {
		out = append(out, "Склады переполнены ("+strings.Join(full, ", ")+"): избыток сгорает.")
	}
	return out
}

// safePosture удерживает приказ командующего в разумных пределах: наступление запрещается там, где мы проигрываем,
// и когда нет снарядов. Отказ записывается и уходит командующему в следующем запросе.
func (a *AI) safePosture(v *sim.View, d, p int) int {
	if p != sim.PostureOffense {
		return p
	}
	why := ""
	switch {
	case a.assess[d] == assessLosing:
		why = "оценка «проигрываем»"
	case v.Res[data.ResAmmo] < 1:
		why = "нет боеприпасов"
	}
	if why == "" {
		return p
	}
	a.noteFail(fmt.Sprintf("наступление на направлении %s отклонено штабом-ботом: %s", sim.DirNames[d], why))
	a.debugf("наступление %s отклонено: %s", sim.DirNames[d], why)
	return sim.PostureActive
}
