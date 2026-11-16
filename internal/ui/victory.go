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
	if g.victoryHidden {
		g.drawVictoryTab()
		return
	}
	w := 640.0
	h := math.Min(float64(u.H)-24, 540)
	x, y := float64(u.W)/2-w/2, float64(u.H)/2-h/2
	u.Panel(int(x), int(y), int(w), int(h))
	title, c := "ПОРАЖЕНИЕ", colBad
	if v.Winner == v.Side {
		title, c = "ПОБЕДА", colGood
	}
	drawBold(u.screen, title, x+w/2, y+22, 34, c, 1)
	ly := y + 72
	for _, l := range wrap(v.WinReason, 16, w-40) {
		drawText(u.screen, l, x+w/2, ly, 16, colText, 1)
		ly += 22
	}
	dur := "Партия длилась " + fmtMin(v.Time)
	if v.PrepEnd > 0 && v.Time > v.PrepEnd {
		dur += ", из них война — " + fmtMin(v.Time-v.PrepEnd)
	}
	drawText(u.screen, dur, x+w/2, ly+2, 14, colDim, 1)
	ly += 36
	btnY := y + h - 52
	if f := v.Final; f != nil {
		g.drawVictoryTable(x, ly, w, btnY-10, f)
	}
	const bw = 200
	if u.Button(int(x+w/2)-bw-8, int(btnY), bw, 34, "Смотреть карту") {
		g.victoryHidden = true
	}
	if u.Button(int(x+w/2)+8, int(btnY), bw, 34, "В главное меню") {
		g.leaveGame()
	}
	u.blockUI(int(x), int(y), int(w), int(h))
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
	w := textWidth(label, 14) + 40
	cx := float64(g.cam.X) + float64(g.cam.W)/2
	y := float64(topH + 50) // под панелью кнопок слоёв
	if g.sess != nil && g.sess.Status() != "" {
		y += 40 // ниже плашки состояния связи
	}
	u.Panel(int(cx-w/2)-6, int(y)-5, int(w)+12, 40)
	u.blockUI(int(cx-w/2)-6, int(y)-5, int(w)+12, 40)
	if u.Button(int(cx-w/2), int(y), int(w), 30, label) {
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

// drawSurrenderConfirm — подтверждение капитуляции.
func (g *Game) drawSurrenderConfirm(cx, y, bw int) {
	u := &g.ui
	y = int(g.centerText("Партия будет проиграна: победа достанется противнику. Отменить это нельзя.", cx, float64(y), 560, 15, colText)) + 12
	if u.Button(cx-bw/2, y, bw, 42, "Сдаться") {
		g.sess.Send(sim.Command{Kind: sim.CmdSurrender})
		g.setGameMenu(false)
		return
	}
	y += 50
	if u.Button(cx-bw/2, y, bw, 42, "Отмена") {
		g.menuPage = 0
	}
}
