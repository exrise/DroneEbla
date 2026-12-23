package ui

import (
	"image/color"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
)

// Меню внутри партии.

// Страницы меню партии (Game.menuPage).
const (
	gmMain = iota
	gmSettings
	gmExit
	gmSurrender
)

// freezeInput отключает ввод для всего, что рисуется следом: пока открыто окно меню, панели игры не реагируют.
func (u *UI) freezeInput() input {
	saved := u.in
	u.in.click, u.in.rclick, u.in.dblclick = false, false, false
	u.in.down, u.in.rdown, u.in.mdown = false, false, false
	u.in.wheel = 0
	u.in.mx, u.in.my = -10000, -10000
	return saved
}

func (g *Game) toggleGameMenu() { g.setGameMenu(!g.menuOpen) }

// setGameMenu открывает или закрывает меню. В одиночной игре и песочнице открытое меню ставит игру на паузу, а при
// закрытии снимает её, если до этого паузы не было; в сетевой игре время не останавливается.
func (g *Game) setGameMenu(open bool) {
	if open == g.menuOpen {
		return
	}
	g.menuOpen, g.menuPage = open, gmMain
	if g.sess == nil {
		g.menuPaused = false
		return
	}
	if open {
		if g.sess.Sandbox() && g.view != nil && !g.view.Pausing && !g.view.TimeLocked {
			g.send(sim.Command{Kind: sim.CmdPause, Int: 1})
			g.menuPaused = true
		}
		return
	}
	if g.menuPaused {
		g.menuPaused = false
		g.send(sim.Command{Kind: sim.CmdPause, Int: 0})
	}
}

// gameMenuEsc — Esc в открытом меню: со вложенной страницы — назад к списку, со списка — в игру.
func (g *Game) gameMenuEsc() {
	switch {
	case g.nameField.Focused:
		g.nameField.Focused = false
	case g.menuPage != gmMain:
		g.menuPage = gmMain
	default:
		g.setGameMenu(false)
	}
}

// drawGameMenu рисует окно меню поверх партии.
func (g *Game) drawGameMenu() {
	u := &g.ui
	g.glassPrep(u.screen)
	fillRect(u.screen, 0, 0, float64(u.W), float64(u.H), color.RGBA{4, 6, 8, 150})
	host := g.sess != nil && g.sess.IsHost()
	if g.menuPage == gmSettings {
		w, h := min(940, u.W-80), min(660, u.H-60)
		x, y := (u.W-w)/2, (u.H-h)/2
		u.PanelT(x, y, w, h, 0.9)
		if u.IconButton(x+24, y+24, 34, 34, icArrowLeft, false, true, "Назад (Esc)") {
			g.menuPage = gmMain
		}
		drawDisplay(u.screen, "Настройки", float64(x+72), float64(y+22), 32, colText, 0)
		if u.closeButton(x+w-46, y+24) {
			g.setGameMenu(false)
			return
		}
		g.drawSettingsPage(x+28, y+80, w-56, y+h-20)
		return
	}
	switch g.menuPage {
	case gmExit:
		g.drawExitConfirm(host)
		return
	case gmSurrender:
		g.drawSurrenderConfirm()
		return
	}

	showSur, okSur, whySur := g.surrenderState()
	const w, bh = 380, 46
	n := 3
	if host {
		n++
	}
	if showSur {
		n++
	}
	h := 104 + n*(bh+8) + 20
	x, y := (u.W-w)/2, (u.H-h)/2
	u.PanelT(x, y, w, h, 0.9)
	drawDisplay(u.screen, "Меню", float64(x+28), float64(y+20), 32, colText, 0)
	st := "Игра на паузе, пока открыто меню"
	if v := g.view; v != nil && !v.Paused {
		st = "Время не остановлено"
	}
	drawText(u.screen, st, float64(x+28), float64(y+62), 13, colDim, 0)
	bx, by, bw := x+28, y+96, w-56
	// Недоступная кнопка остаётся на месте и объясняет причину подсказкой.
	item := func(kind int, icon rune, label string, enabled bool, tip string) bool {
		hit := u.menuButton(kind, bx, by, bw, bh, icon, label, enabled)
		if tip != "" {
			u.Tooltip(bx, by, bw, bh, tip)
		}
		by += bh + 8
		return hit
	}
	if item(btnPrimary, icPlayerPlay, "Продолжить", true, "") {
		g.setGameMenu(false)
	}
	if host && item(btnPlain, icDeviceFloppy, "Сохранить игру", true, "Клавиша F5") {
		g.quickSave()
	}
	if item(btnPlain, icSettings, "Настройки", true, "") {
		g.menuPage = gmSettings
	}
	if showSur && item(btnPlain, icFlag, "Сдаться", okSur, whySur) {
		g.menuPage = gmSurrender
	}
	if item(btnPlain, icDoorExit, "Выйти в главное меню", true, "") {
		if v := g.view; v != nil && v.Winner >= 0 {
			g.leaveGame() // партия окончена: сохранять и спрашивать нечего
		} else {
			g.menuPage = gmExit
		}
	}
}

// menuButton — пункт списка: значок и подпись прижаты к левому краю, чтобы список читался столбцом.
func (u *UI) menuButton(kind, x, y, w, h int, icon rune, label string, enabled bool) bool {
	s, dy, hit := u.btn(kind, x, y, w, h, false, enabled)
	cy := float64(y) + float64(h)/2 + dy
	drawIcon(u.screen, icon, float64(x+28), cy, 22, s.text)
	drawDisplay(u.screen, label, float64(x+54), cy-20*0.573, 20, s.text, 0)
	return hit
}

// confirmBox — окно вопроса: значок, заголовок и текст; возвращает место под кнопки (rows рядов по 54).
func (g *Game) confirmBox(icon rune, c color.Color, title, text string, rows int) (x, y, w int) {
	u := &g.ui
	const pw = 460
	lines := wrap(text, 15, pw-56)
	h := 78 + len(lines)*22 + 16 + rows*54 + 18
	px, py := (u.W-pw)/2, (u.H-h)/2
	u.PanelT(px, py, pw, h, 0.9)
	drawIcon(u.screen, icon, float64(px+42), float64(py+41), 28, c)
	drawDisplay(u.screen, title, float64(px+66), float64(py+24), 28, colText, 0)
	for i, l := range lines {
		drawText(u.screen, l, float64(px+28), float64(py+78+i*22), 15, colDim, 0)
	}
	return px + 28, py + 78 + len(lines)*22 + 16, pw - 56
}

// drawExitConfirm — подтверждение выхода из партии: хост может сохранить её, чтобы продолжить позже.
func (g *Game) drawExitConfirm(host bool) {
	u := &g.ui
	if !host {
		x, y, w := g.confirmBox(icDoorExit, colAccent, "Выйти из партии?", "Вернуться можно, пока хост продолжает игру.", 1)
		if u.ActionButton(btnPlain, x, y, w/2-4, 46, 0, "Остаться", true) {
			g.menuPage = gmMain
		}
		if u.ActionButton(btnPrimary, x+w/2+4, y, w-w/2-4, 46, 0, "Выйти", true) {
			g.leaveGame()
		}
		return
	}
	text := "Сохраните партию — «Продолжить» в главном меню вернёт вас на это же место."
	if g.sess != nil && g.sess.Lobby() != nil {
		text += " Вы хост: остальные игроки будут отключены."
	}
	x, y, w := g.confirmBox(icDoorExit, colAccent, "Выйти из партии?", text, 3)
	if u.ActionButton(btnPrimary, x, y, w, 46, icDeviceFloppy, "Сохранить и выйти", true) {
		if e := g.saveOnExit(); e != "" {
			g.toast("Не удалось сохранить партию: " + e)
		} else {
			g.leaveGame()
		}
		return
	}
	if u.ActionButton(btnDanger, x, y+54, w, 46, 0, "Выйти без сохранения", true) {
		g.leaveGame()
		return
	}
	if u.ActionButton(btnGhost, x, y+108, w, 46, 0, "Отмена", true) {
		g.menuPage = gmMain
	}
}

// drawSurrenderConfirm — подтверждение капитуляции.
func (g *Game) drawSurrenderConfirm() {
	u := &g.ui
	side := 0
	if g.view != nil {
		side = g.view.Side
	}
	x, y, w := g.confirmBox(icFlag, colBad, "Сдаться?", "Партия закончится, победит "+data.SideNames[1-side]+". Отменить это нельзя.", 1)
	if u.ActionButton(btnPlain, x, y, w/2-4, 46, 0, "Продолжить бой", true) {
		g.menuPage = gmMain
	}
	if u.ActionButton(btnDanger, x+w/2+4, y, w-w/2-4, 46, 0, "Сдаться", true) {
		g.send(sim.Command{Kind: sim.CmdSurrender})
		g.setGameMenu(false)
	}
}
