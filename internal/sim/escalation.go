package sim

import (
	"fmt"
	"math"

	"github.com/exrise/droneebla/internal/data"
)

// Индекс эскалации: сторона копит очки своими ударами (урон по зданиям и сами запуски), очки затухают
// с полураспадом. Ступень индекса ускоряет таймерные пакеты санкций против неё и открывает пакеты-реакции.

// escDef — конфигурация эскалации стороны (nil — у стороны её нет).
func (w *World) escDef(s int) *data.EscalationDef {
	return w.cat.Sides[s].Escalation
}

// addEscalation начисляет стороне s очки эскалации.
func (w *World) addEscalation(s int, pts float64) {
	if pts <= 0 || w.escDef(s) == nil {
		return
	}
	w.Sides[s].Escalation += pts
}

// escalationHit — очки за урон dmg (доля HP здания) по зданию b противника.
func (w *World) escalationHit(attacker int, b *Building, frac float64) {
	e := w.escDef(attacker)
	if e == nil || frac <= 0 {
		return
	}
	k := 1.0
	if v, ok := e.Weights[b.Type]; ok {
		k = v
	}
	if e.KyivMul > 0 && w.kyiv >= 0 {
		kx, ky := w.m.TileCenter(w.kyiv%w.m.W, w.kyiv/w.m.W)
		if dist(b.X, b.Y, kx, ky) <= e.KyivKm {
			k *= e.KyivMul
		}
	}
	w.addEscalation(attacker, frac*100*k)
}

// escalationLevel — номер ступени индекса стороны s.
func (w *World) escalationLevel(s int) int {
	e := w.escDef(s)
	if e == nil {
		return 0
	}
	v := w.Sides[s].Escalation
	lvl := 0
	for i, l := range e.Levels {
		if v >= l.Min {
			lvl = i
		}
	}
	return lvl
}

// escalationAccel — на какую долю раньше вводятся таймерные санкции против s.
func (w *World) escalationAccel(s int) float64 {
	e := w.escDef(s)
	if e == nil {
		return 0
	}
	return math.Min(0.9, math.Max(0, e.Levels[w.escalationLevel(s)].Accel))
}

// escalationTick затухает индекс за dtH часов и сообщает о смене ступени.
func (w *World) escalationTick(s int, dtH float64) {
	e := w.escDef(s)
	if e == nil {
		return
	}
	sd := w.Sides[s]
	if dtH > 0 {
		sd.Escalation *= math.Pow(0.5, dtH/e.HalfLifeH)
		if sd.Escalation < 0.01 {
			sd.Escalation = 0
		}
	}
	lvl := w.escalationLevel(s)
	if lvl == sd.EscLevel {
		return
	}
	up := lvl > sd.EscLevel
	sd.EscLevel = lvl
	if !up || !w.War() {
		return
	}
	name := e.Levels[lvl].Name
	w.Log(s, 2, fmt.Sprintf("Эскалация: «%s». Запад ускоряет санкции.", name))
	w.Log(1-s, 1, fmt.Sprintf("Противник перешёл на ступень эскалации «%s»: санкции Запада ускоряются.", name))
}

// EscalationSide — сторона, у которой есть индекс эскалации (-1 — нет ни у кого).
func (w *World) EscalationSide() int {
	for s := range w.Sides {
		if w.escDef(s) != nil {
			return s
		}
	}
	return -1
}
