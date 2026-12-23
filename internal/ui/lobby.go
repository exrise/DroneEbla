package ui

import (
	"fmt"
	"image/color"
	"strings"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/netplay"
)

// openLobby открывает лобби сетевой игры для хоста или клиента.
func (g *Game) openLobby(s netplay.Session) {
	g.sess = s
	g.scene = sceneLobby
	g.view = nil
	g.menuErr = ""
}

// leaveLobby закрывает соединение и возвращает в меню.
func (g *Game) leaveLobby() {
	if g.sess != nil {
		g.sess.Close()
	}
	g.sess = nil
	g.scene = sceneMenu
}

// drawLobby — лобби: слева под логотипом — состояние и адреса, справа — две стороны по три места.
func (g *Game) drawLobby() {
	u := &g.ui
	if g.sess == nil {
		g.scene = sceneMenu
		return
	}
	lob := g.sess.Lobby()
	if lob == nil {
		g.leaveLobby()
		return
	}
	me := lob.Me()
	// Клиент входит в игру, как только пришло представление.
	if !g.sess.IsHost() && g.sess.View() != nil {
		g.startGame(g.sess)
		return
	}
	host := g.sess.IsHost()
	for _, m := range g.sess.Messages() {
		g.menuErr = m
	}
	const slotH, slotGap = 42, 6
	ph := 66 + 26 + 14 + 64 + lob.Max*(slotH+slotGap) + 12 + 40 + 28 + 68 + 24
	x, y, w, foot := g.menuPanel("Лобби", "До шести игроков, до трёх за сторону.", ph, false)
	g.lobbyAside(host)

	cw := (w - 24) / 2
	for side := 0; side < 2; side++ {
		cx := x + side*(cw+24)
		total := lob.Count(side)
		if lob.Bots[side] {
			total++
		}
		drawFlag(u.screen, side, float64(cx), float64(y+8), 39, 26)
		drawDisplay(u.screen, data.SideNames[side], float64(cx+52), float64(y+4), 28, colText, 0)
		drawText(u.screen, fmt.Sprintf("%d из %d", total, lob.Max), float64(cx+cw), float64(y+14), 14, colDim, 2)
		sy := y + 54
		slot := func(icon rune, name string, c color.Color, filled, mine bool) {
			fill, rim := [4]float32{0, 0, 0, 0.16}, [4]float32{1, 1, 1, 0.07}
			if filled {
				fill, rim = [4]float32{1, 1, 1, 0.07}, [4]float32{1, 1, 1, 0.14}
			}
			if mine {
				fill, rim = rgba4(colAccent, 0.14), rgba4(colAccent, 0.7)
			}
			u.box(float64(cx), float64(sy), float64(cw), slotH, radBox, fill, rim)
			drawIcon(u.screen, icon, float64(cx+24), float64(sy+slotH/2), 20, c)
			drawText(u.screen, fitText(name, 15, float64(cw-110)), float64(cx+44), float64(sy+slotH/2-10), 15, c, 0)
		}
		n := 0
		for _, p := range lob.Players {
			if p.Side != side {
				continue
			}
			mine := p.ID == lob.You
			icon := rune(icUser)
			if p.Host {
				icon = icCrown
			}
			slot(icon, p.Name, colText, true, mine)
			switch {
			case mine:
				drawText(u.screen, "вы", float64(cx+cw-14), float64(sy+slotH/2-9), 13, colAccent, 2)
			case p.Host:
				drawText(u.screen, "хост", float64(cx+cw-14), float64(sy+slotH/2-9), 13, colDim, 2)
			}
			sy += slotH + slotGap
			n++
		}
		if lob.Bots[side] {
			slot(icRobot, "Бот", colText, true, false)
			if host && !lob.Started && u.ButtonState(cx+cw-84, sy+7, 76, 28, "Убрать", false, true) {
				g.sess.ToggleBot(side)
			}
			sy += slotH + slotGap
			n++
		}
		for ; n < lob.Max; n++ {
			slot(icUserPlus, "Свободно", colOff, false, false)
			sy += slotH + slotGap
		}
		sy += 6
		can := me.Side != side && lob.Count(side) < lob.Max && (!lob.Started || me.Side < 0) && !(me.Host && lob.Started)
		bw := cw
		if host && !lob.Started {
			bw = cw/2 - 4
			if u.ActionButton(btnPlain, cx+cw-bw, sy, bw, 40, icRobot, "Добавить бота", total < lob.Max && !lob.Bots[side]) {
				g.sess.ToggleBot(side)
			}
		}
		label := "Играть здесь"
		if me.Side == side {
			label = "Вы здесь"
		}
		if u.ActionButton(btnPlain, cx, sy, bw, 40, 0, label, can) {
			g.sess.PickSide(side)
		}
	}

	ok := (lob.Count(0) > 0 || lob.Bots[0]) && (lob.Count(1) > 0 || lob.Bots[1])
	msg, mc := "", color.Color(colDim)
	switch {
	case host && ok:
		msg = "Можно начинать, как только все подключатся. Паузой и скоростью управляете только вы."
	case host:
		msg = "За каждую сторону нужен игрок или бот."
	case lob.Started && me.Side < 0:
		msg, mc = "Партия уже идёт — выберите сторону со свободным местом, чтобы войти.", colWarn
	case me.Side < 0:
		msg = "Выберите сторону. Партию начнёт хост."
	default:
		msg = "Вы в игре. Ждём, пока хост начнёт партию."
	}
	if host {
		if u.ActionButton(btnPrimary, x+w-240, foot, 240, 44, icPlayerPlay, "Начать", ok) || (ok && u.in.enter) {
			g.sess.StartGame()
			if l := g.sess.Lobby(); l != nil && l.Started {
				g.startGame(g.sess)
				return
			}
		}
	}
	if u.ActionButton(btnPlain, x, foot, 190, 44, icDoorExit, "Покинуть", true) {
		g.leaveLobby()
		return
	}
	tw := w - 190 - 24
	if host {
		tw -= 240 + 24
	}
	lines := wrap(msg, 14, float64(tw))
	for i, l := range lines {
		drawText(u.screen, l, float64(x+190+24), float64(foot+22-10*len(lines)+i*20), 14, mc, 0)
	}
}

// lobbyAside — левый столбец лобби: кто вы здесь, адреса для друзей, состояние связи.
func (g *Game) lobbyAside(host bool) {
	u := &g.ui
	x, y := g.sideX(), 64+44+44
	if host {
		drawDisplay(u.screen, "Вы хост", float64(x), float64(y), 22, colText, 0)
		y = g.paraMenu("Игра видна в списке у всех в вашей сети. Если друг её не видит, продиктуйте адрес:", x, y+34, navW-20, colDim) + 6
		for i, ip := range g.localIPs() {
			if i > 4 {
				break
			}
			c := colText
			if strings.HasPrefix(ip, "26.") {
				c = colAccent
			}
			drawBold(u.screen, ip, float64(x), float64(y), 16, c, 0)
			if strings.HasPrefix(ip, "26.") {
				drawText(u.screen, "Radmin VPN", float64(x)+150, float64(y+2), 13, colDim, 0)
			}
			y += 25
		}
	} else {
		drawDisplay(u.screen, "Вы подключены", float64(x), float64(y), 22, colText, 0)
		y = g.paraMenu("Выберите сторону — партию начнёт хост.", x, y+34, navW-20, colDim)
	}
	y += 14
	// Состояние связи: переподключение, причина обрыва; потеря связи окончательная — красным.
	if st := g.sess.Status(); st != "" && st != netplay.StatusLobby {
		c := colWarn
		if g.sess.Lost() {
			c = colBad
		}
		y = g.paraMenu(st, x, y, navW-20, c) + 6
	}
	if g.menuErr != "" {
		g.paraMenu(g.menuErr, x, y, navW-20, colWarn)
	}
}

// localIPs — адреса этого компьютера; список сетевых карт опрашивается раз в несколько секунд.
func (g *Game) localIPs() []string {
	if t := g.ui.in.tick; g.ips == nil || t-g.ipsTick > 300 {
		g.ips, g.ipsTick = netplay.LocalIPs(), t
	}
	return g.ips
}
