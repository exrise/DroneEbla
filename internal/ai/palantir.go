package ai

import (
	"github.com/exrise/droneebla/internal/sim"
)

// palantir — «ИИ Палантир» (только Украина): подписка оформляется, когда ЦОД построен, а потом раз в полчаса
// бот просит у планировщика предложения и отправляет залпы по лучшим из них.
func (a *AI) palantir(w *sim.World, v *sim.View) {
	def := a.cat.Sides[a.side].Palantir
	if def == nil || !v.Palantir.Has || !v.War {
		return
	}
	if !v.Palantir.Sub {
		for _, b := range v.Buildings {
			if b.Type == def.Building && b.Built >= 1 {
				a.cmd(w, sim.Command{Kind: sim.CmdPalantir, Int: 1})
				return
			}
		}
		return
	}
	if !v.Palantir.Active || !a.due("palantir", v.Time, 30) {
		return
	}
	if a.cmd(w, sim.Command{Kind: sim.CmdPalantirSuggest}) != "" {
		return
	}
	pv := w.BuildView(a.side, 0).Palantir
	sent := 0
	for _, p := range pv.Suggest {
		if sent >= 2 {
			break
		}
		// Только свежая разведка и залп хотя бы наполовину укомплектованный.
		if p.Age < 0 || p.Age > 240 || p.Total*2 < p.Count {
			continue
		}
		if a.cmd(w, sim.Command{Kind: sim.CmdPalantirStrike, Item: p.Item, Count: p.Count, X: p.X, Y: p.Y}) == "" {
			sent++
		}
	}
}
