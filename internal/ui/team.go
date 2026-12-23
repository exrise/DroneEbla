package ui

import (
	"fmt"
	"image/color"
	"math"
	"time"

	"github.com/exrise/droneebla/internal/sim"
)

// Командная игра: журнал приказов союзников и метки на карте.

const (
	markLife  = 30 * time.Second // сколько метка видна на карте
	teamShown = 12               // строк приказов в журнале
)

// trackMarks запоминает, когда метка впервые показана: возраст меток не зависит от скорости игры.
// Метки, уже бывшие при входе в партию, не показываются.
func (g *Game) trackMarks(v *sim.View, now time.Time) {
	first := g.marks == nil
	if first {
		g.marks = map[uint64]time.Time{}
	}
	for _, n := range v.Team {
		if !n.Mark {
			continue
		}
		if _, ok := g.marks[n.ID]; ok {
			continue
		}
		at := now
		if first {
			at = now.Add(-markLife)
		} else {
			g.toastAt(n.Name+": метка на карте", true, n.X, n.Y)
			g.mm.addMark(n.X, n.Y, now)
			g.sound(sndMessage)
		}
		g.marks[n.ID] = at
	}
}

// drawMarks рисует свежие метки пульсирующими кольцами.
func (g *Game) drawMarks(dst imageDst) {
	now := time.Now()
	for _, n := range g.view.Team {
		at, ok := g.marks[n.ID]
		if !n.Mark || !ok || now.Sub(at) >= markLife {
			continue
		}
		x, y := g.cam.ToScreen(n.X, n.Y)
		t := math.Mod(now.Sub(at).Seconds(), 1.2) / 1.2
		circle(dst, x, y, 6+t*18, color.RGBA{230, 160, 0, 255}, 2)
		disc(dst, x, y, 4, color.RGBA{230, 160, 0, 255})
		drawTextHalo(dst, n.Name, x+10, y-8, 13, colMapText, color.White, 0)
	}
}

// timesWord — «раз» или «раза» после числа.
func timesWord(n int) string {
	if d, h := n%10, n%100; d >= 2 && d <= 4 && (h < 12 || h > 14) {
		return "раза"
	}
	return "раз"
}

// teamBlock — метка союзникам и последние приказы команды на вкладке журнала.
func (g *Game) teamBlock(x, y, w int) int {
	u := &g.ui
	v := g.view
	y = g.header("Команда", x, y)
	if v.Mates > 1 {
		if u.ButtonState(x, y, w, 26, "Метка союзникам (G)", g.mode == modeMark, true) {
			g.mode = modeMark
		}
		u.Tooltip(x, y, w, 26, "Щёлкните место на карте: союзники увидят метку с вашим именем.")
		y += 32
	}
	if len(v.Team) == 0 {
		return g.para("Здесь видно, кто что приказал.", x, y, w, colDim) + 8
	}
	for i := len(v.Team) - 1; i >= 0 && i >= len(v.Team)-teamShown; i-- {
		n := v.Team[i]
		text := n.Name + " — " + n.Text
		if n.Count > 1 {
			text += fmt.Sprintf(" (%d %s)", n.Count, timesWord(n.Count))
		}
		lines := wrap(text, 13, float64(w-60))
		h := len(lines)*17 + 4
		if n.HasPos && u.mouseIn(x, y-2, w, h) {
			u.rowHi(float64(x-4), float64(y-2), float64(w+8), float64(h))
		}
		drawText(u.screen, fmt.Sprintf("%02d:%02d", (int(n.Time)%1440)/60, int(n.Time)%60), float64(x), float64(y), 12, colDim, 0)
		for k, l := range lines {
			drawText(u.screen, l, float64(x+50), float64(y+k*17), 13, colText, 0)
		}
		if n.HasPos && u.clicked(x, y-2, w, h) {
			g.centerOn(n.X, n.Y)
		}
		y += h
	}
	return y + 8
}
