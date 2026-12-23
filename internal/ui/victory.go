package ui

import (
	"fmt"
	"image/color"
	"math"

	"github.com/exrise/droneebla/internal/netplay"
	"github.com/exrise/droneebla/internal/sim"
)

// victoryRow — строка таблицы итогов: подпись и значение счётчика одной стороны.
// Подписи — с точки зрения стороны столбца: «противник» для столбца противника — это игрок.
type victoryRow struct {
	label string
	val   func(s *sim.Stats) string
}

func cnt(n int) string { return fmt.Sprint(n) }

var victoryRows = []victoryRow{
	{"Боеприпасов запущено", func(s *sim.Stats) string { return cnt(s.Launched) }},
	{"…из них долетело", func(s *sim.Stats) string { return cnt(s.Arrived) }},
	{"…из них сбито противником", func(s *sim.Stats) string { return cnt(s.ShotDown) }},
	{"Сбито боеприпасов противника", func(s *sim.Stats) string { return cnt(s.Intercepted) }},
	{"Израсходовано перехватчиков", func(s *sim.Stats) string { return cnt(s.Interceptors) }},
	{"Потери людей, тыс.", func(s *sim.Stats) string { return fmt.Sprintf("%.1f", s.LostMen) }},
	{"Потери бронетехники", func(s *sim.Stats) string { return fmt.Sprintf("%.0f", s.LostArmor) }},
	{"Потери артиллерии", func(s *sim.Stats) string { return fmt.Sprintf("%.0f", s.LostArtillery) }},
	{"Потеряно юнитов", func(s *sim.Stats) string { return cnt(s.UnitsLost) }},
	{"Уничтожено юнитов противника", func(s *sim.Stats) string { return cnt(s.UnitsKilled) }},
	{"Потеряно объектов", func(s *sim.Stats) string { return cnt(s.BuildingsLost) }},
	{"Выведено из строя объектов противника", func(s *sim.Stats) string { return cnt(s.BuildingsDown) }},
	{"Взято тайлов", func(s *sim.Stats) string { return cnt(s.TilesTaken) }},
	{"Потеряно тайлов", func(s *sim.Stats) string { return cnt(s.TilesLost) }},
}

// drawVictory — экран итогов: победа или поражение, причина, длительность и таблица счётчиков «вы / противник».
func (g *Game) drawVictory() {
	u := &g.ui
	v := g.view
	w := 700.0
	h := math.Min(float64(u.H)-24, 610)
	x, y := math.Round(float64(u.W)/2-w/2), math.Round(float64(u.H)/2-h/2)
	g.glassPrep(u.screen)
	fillRect(u.screen, 0, 0, float64(u.W), float64(u.H), color.RGBA{4, 6, 8, 130})
	u.PanelT(int(x), int(y), int(w), int(h), 0.9)
	title, c, icon := "Поражение", colBad, rune(icFlag)
	if v.Winner == v.Side {
		title, c, icon = "Победа", colAccent, icTrophy
	}
	drawIcon(u.screen, icon, x+56, y+58, 46, c)
	drawDisplay(u.screen, title, x+96, y+22, 44, c, 0)
	dur := "Партия длилась " + fmtMin(v.Time)
	if v.PrepEnd > 0 && v.Time > v.PrepEnd {
		dur += ", из них война — " + fmtMin(v.Time-v.PrepEnd)
	}
	drawText(u.screen, dur, x+97, y+78, 13, colDim, 0)
	ly := y + 112
	for _, l := range wrap(v.WinReason, 16, w-64) {
		drawText(u.screen, l, x+32, ly, 16, colText, 0)
		ly += 22
	}
	ly += 12
	btnY := y + h - 66
	if f := v.Final; f != nil {
		g.drawVictoryTable(x, ly, w, btnY-10, f)
	}
	if u.ActionButton(btnPlain, int(x)+32, int(btnY), int(w)/2-38, 46, icMap2, "Смотреть карту", true) {
		g.victoryHidden = true
	}
	if u.ActionButton(btnPrimary, int(x+w/2)+6, int(btnY), int(w)/2-38, 46, icDoorExit, "В главное меню", true) {
		g.leaveGame()
	}
}

// drawVictoryTable рисует таблицу счётчиков в прямоугольнике от top до bottom.
func (g *Game) drawVictoryTable(x, top, w, bottom float64, f *sim.FinalStats) {
	u := &g.ui
	rh := math.Min(21, (bottom-top-26)/float64(len(victoryRows)))
	size := 14.0
	if rh < 18 {
		size = 12
	}
	colMe, colEn := x+w-170, x+w-36
	drawBold(u.screen, "Вы", colMe, top, 14, colText, 2)
	drawBold(u.screen, "Противник", colEn, top, 14, colText, 2)
	fillRect(u.screen, x+28, top+21, w-56, 1, color.RGBA{50, 50, 50, 50}) // предумноженный белый
	y := top + 26
	for i, r := range victoryRows {
		if i%2 == 1 {
			fillRect(u.screen, x+28, y-2, w-56, rh, color.RGBA{12, 12, 12, 12})
		}
		drawText(u.screen, r.label, x+34, y, size, colText, 0)
		drawText(u.screen, r.val(&f.Mine), colMe, y, size, colText, 2)
		drawText(u.screen, r.val(&f.Enemy), colEn, y, size, colText, 2)
		y += rh
	}
}

// drawVictoryTab — после «Смотреть карту» маленькая кнопка возвращает окно итогов.
func (g *Game) drawVictoryTab() {
	u := &g.ui
	const label = "Итоги партии"
	w := chipW(label)
	x, y := (g.leftEdge()+u.W-w)/2, topH+56 // под слоями карты
	if g.sess != nil && g.sess.Status() != "" {
		y += 44 // ниже плашки состояния связи
	}
	if u.chip(x, y, w, icTrophy, label) {
		g.victoryHidden = false
	}
}

// surrenderState — показывать ли «Сдаться» и можно ли: в песочнице и после конца партии кнопки нет;
// в сетевой игре сдаваться может только тот, кто один на своей стороне (иначе решает не он один).
func (g *Game) surrenderState() (show, ok bool, why string) {
	v := g.view
	if v == nil || g.sess == nil || (v.Sandbox && !v.Solo) || v.Winner >= 0 {
		return false, false, ""
	}
	if lob := g.sess.Lobby(); lob != nil && lob.Count(v.Side) > 1 {
		return true, false, netplay.SurrenderTeamMsg
	}
	return true, true, ""
}
