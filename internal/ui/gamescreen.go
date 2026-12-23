package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
)

// hoverItem — объект под курсором.
type hoverItem struct {
	kind string
	id   uint32
	idx  int
	x, y float64 // км
	d    float64 // расстояние в пикселях
}

func (g *Game) gameKeys() {
	if g.sess == nil {
		return
	}
	if g.menuOpen {
		if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
			g.gameMenuEsc()
		}
		return
	}
	if g.helpOpen {
		if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || inpututil.IsKeyJustPressed(ebiten.KeyF1) {
			g.helpOpen = false
		}
		return
	}
	pan := 600 / g.cam.Z / 60
	moved := false
	if ebiten.IsKeyPressed(ebiten.KeyW) || ebiten.IsKeyPressed(ebiten.KeyArrowUp) {
		g.cam.CY -= pan
		moved = true
	}
	if ebiten.IsKeyPressed(ebiten.KeyS) || ebiten.IsKeyPressed(ebiten.KeyArrowDown) {
		g.cam.CY += pan
		moved = true
	}
	if ebiten.IsKeyPressed(ebiten.KeyA) || ebiten.IsKeyPressed(ebiten.KeyArrowLeft) {
		g.cam.CX -= pan
		moved = true
	}
	if ebiten.IsKeyPressed(ebiten.KeyD) || ebiten.IsKeyPressed(ebiten.KeyArrowRight) {
		g.cam.CX += pan
		moved = true
	}
	if moved { // клавиши перебивают перелёт и инерцию (зум продолжается)
		g.camMo.fly, g.camMo.vx, g.camMo.vy = false, 0, 0
		if g.camMo.anchor {
			g.camMo.awx, g.camMo.awy = g.cam.ToWorld(g.camMo.ax, g.camMo.ay)
		}
	}
	zoomOK := !ctrlHeld() // Ctrl+«+»/«−» меняют масштаб интерфейса
	if zoomOK && (inpututil.IsKeyJustPressed(ebiten.KeyEqual) || inpututil.IsKeyJustPressed(ebiten.KeyKPAdd)) {
		g.zoomAt(1.25, float64(g.cam.X+g.cam.W/2), float64(g.cam.Y+g.cam.H/2))
	}
	if zoomOK && (inpututil.IsKeyJustPressed(ebiten.KeyMinus) || inpututil.IsKeyJustPressed(ebiten.KeyKPSubtract)) {
		g.zoomAt(0.8, float64(g.cam.X+g.cam.W/2), float64(g.cam.Y+g.cam.H/2))
	}
	if inpututil.IsKeyJustPressed(ebiten.KeySpace) && g.view != nil && !g.view.TimeLocked {
		p := 1
		if g.view.Pausing {
			p = 0
		}
		g.send(sim.Command{Kind: sim.CmdPause, Int: p})
	}
	g.speedKeys()
	g.voiceKeys()
	if inpututil.IsKeyJustPressed(ebiten.KeyM) && !ctrlHeld() {
		g.toggleMinimap()
	}
	g.helpKey()
	g.groupKeys()
	if inpututil.IsKeyJustPressed(ebiten.KeyF) {
		g.strikeHotkey()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyT) && g.view != nil {
		g.techOpen = !g.techOpen
		return
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) && !ebiten.IsKeyPressed(ebiten.KeyAlt) {
		g.panelOff = !g.panelOff
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyQ) {
		g.openTab((g.tab + len(tabs) - 1) % len(tabs))
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyE) {
		g.openTab((g.tab + 1) % len(tabs))
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		if g.techOpen {
			g.techOpen = false
		} else if g.mode != modeNone {
			g.mode = modeNone
			g.strike = strikePlan{}
		} else if g.sel.Kind != "" || g.multi != nil {
			g.sel = Selection{}
			g.multi = nil
		} else {
			g.toggleGameMenu()
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyF5) {
		g.quickSave()
	}
}

// lockNote — пояснение для игрока без управления временем.
func lockNote(v *sim.View) string {
	if v.TimeLocked {
		return " Скоростью и паузой управляет хост."
	}
	return ""
}

func (g *Game) drawGame() {
	u := &g.ui
	t0 := time.Now()
	v0 := g.sess.View()
	msgs := g.sess.Messages()
	g.perf.noteWait(time.Since(t0))
	g.frameDT = g.camDT(t0)
	if v0 != nil {
		g.view = v0
	}
	for _, m := range msgs {
		g.toast(m)
	}
	g.cam.X, g.cam.Y = g.leftEdge(), topH
	g.cam.W, g.cam.H = u.W-g.leftEdge(), u.H-topH
	if u.on {
		// Стекло: карта идёт под панели, чтобы их было чем размывать.
		g.cam.X, g.cam.Y, g.cam.W, g.cam.H = 0, 0, u.W, u.H
	}
	g.camMo.step(&g.cam, g.frameDT, g.m.WidthKm(), g.m.HeightKm())
	if g.view == nil {
		st := g.sess.Status()
		if st == "" {
			st = "Загрузка…"
		}
		drawDisplay(u.screen, st, float64(u.W/2), float64(u.H/2-20), 26, colText, 1)
		if u.ActionButton(btnPlain, u.W/2-120, u.H/2+30, 240, 44, 0, "В главное меню", true) {
			g.leaveGame()
		}
		return
	}
	v := g.view
	// Новые события → всплывающие сообщения для важных.
	for _, e := range v.Events {
		if e.ID > g.evSeen {
			if e.Level >= 1 && g.evInit {
				g.toastAt(e.Text, e.HasPos, e.X, e.Y)
				g.toasts[len(g.toasts)-1].level = e.Level
			}
			if e.Level >= 2 && e.HasPos && g.evInit {
				g.mm.addMark(e.X, e.Y, time.Now())
			}
			g.evSeen = e.ID
		}
	}
	g.evInit = true
	g.rend.update(v)
	g.smooth.update(v, time.Now())
	g.autosaveTick()
	g.pruneMulti()

	// Карта.
	mapImg := u.sub(g.cam.X, g.cam.Y, g.cam.W, g.cam.H)
	mapImg.Fill(colSea)
	g.rend.drawBase(mapImg, &g.cam, g.layers, v)
	hov := g.drawEntities(mapImg)
	g.drawSelRect()

	g.glassPrep(u.screen)
	var live input
	frozen := g.menuOpen || g.helpOpen || (v.Winner >= 0 && !g.victoryHidden)
	if frozen {
		live = u.freezeInput()
	}
	// Панели. Кнопка «Меню» может завершить игру посреди кадра.
	g.drawTopBar()
	if g.sess == nil {
		return
	}
	g.drawRail()
	if !g.panelOff {
		g.drawLeftPanel()
	}
	if g.rightTop == 0 {
		g.rightTop = u.H
	}
	g.rightTopCur = u.H
	g.drawInfoPanel()
	g.rightTop = g.rightTopCur
	g.drawLayerButtons()
	g.drawMinimap()
	g.drawToasts()
	g.drawTechTree()
	g.drawStatusPlate()

	// Окна поверх партии: пока они открыты, ввод достаётся только им.
	if frozen {
		u.in = live
		switch {
		case g.menuOpen:
			g.drawGameMenu()
		case g.helpOpen:
			g.drawKeysHelp()
		default:
			g.drawVictory()
		}
		return
	}
	if v.Winner >= 0 {
		g.drawVictoryTab()
	}

	// Ввод карты.
	g.edgeScroll(g.frameDT)
	g.mapInput(hov)
}

func (g *Game) leaveGame() {
	if g.sess != nil {
		g.sess.Close()
	}
	g.sess = nil
	g.view = nil
	g.menuOpen, g.menuPage, g.menuPaused = false, 0, false
	g.camMo.stop()
	g.dragging = false
	g.mm = miniMap{}
	g.victoryHidden = false
	g.scene = sceneMenu
}

// ---------------------------------------------------------------------
// Объекты на карте.

func (g *Game) bName(t string) string {
	if b := g.cat.BuildingByID[t]; b != nil {
		return b.Name
	}
	return t
}

func (g *Game) bShort(t string) string {
	if b := g.cat.BuildingByID[t]; b != nil {
		return b.Short
	}
	return "?"
}

func (g *Game) uName(t string) string {
	if u := g.cat.UnitByID[t]; u != nil {
		return u.Name
	}
	return t
}

func withAlpha(c color.RGBA, a uint8) color.RGBA {
	k := float64(a) / 255
	return color.RGBA{uint8(float64(c.R) * k), uint8(float64(c.G) * k), uint8(float64(c.B) * k), a}
}

func (g *Game) visibleOnScreen(sx, sy float64) bool {
	return sx > float64(g.cam.X-40) && sy > float64(g.cam.Y-40) && sx < float64(g.cam.X+g.cam.W+40) && sy < float64(g.cam.Y+g.cam.H+40)
}

func (g *Game) drawEntities(dst *ebiten.Image) *hoverItem {
	v := g.view
	u := &g.ui
	mx, my := float64(u.in.mx), float64(u.in.my)
	var hov *hoverItem
	consider := func(kind string, id uint32, idx int, x, y float64, sx, sy float64) {
		d := math.Hypot(sx-mx, sy-my)
		if d < 12 && (hov == nil || d < hov.d) {
			hov = &hoverItem{kind: kind, id: id, idx: idx, x: x, y: y, d: d}
		}
	}
	z := g.cam.Z
	my2 := v.Side
	en := 1 - my2
	g.labels = g.labels[:0]
	mapLineK = lineK(z) // на малом зуме контуры значков и кольца тоньше
	defer func() { mapLineK = 1 }()

	// Недавно захваченные тайлы: яркая подсветка, гаснет за 3 игровых часа.
	for _, c := range v.Captures {
		i := int(c.Tile)
		age := v.Time - float64(c.Time)
		if age < 0 || age > 180 {
			continue
		}
		tx, ty := i%g.m.W, i/g.m.W
		x0, y0 := g.cam.ToScreen(float64(tx)*g.m.TileKm, float64(ty)*g.m.TileKm)
		ts := g.m.TileKm * z
		if !g.visibleOnScreen(x0, y0) {
			continue
		}
		k := 1 - age/180
		// Палитра, различимая при нарушении цветового зрения: свои захваты — голубые, потери — оранжевые
		// с диагональной штриховкой (различие не только цветом).
		col := color.RGBA{86, 180, 233, 255}
		mine := int(c.Side) == my2
		if !mine {
			col = color.RGBA{230, 120, 0, 255}
		}
		tileK := math.Max(0.3, math.Min(1, ts/4)) // тайл мельче 4 px — бледнее, чтобы полоса у фронта не забивала карту
		fillRect(dst, x0, y0, ts, ts, withAlpha(col, uint8((30+120*k)*tileK)))
		if age < 30 && ts >= 6 {
			strokeRect(dst, x0, y0, ts, ts, withAlpha(col, 230), 1.5)
		}
		if !mine && ts >= 4 {
			line(dst, x0, y0+ts, x0+ts, y0, withAlpha(col, 200), 1)
		}
	}

	// Зоны ПВО.
	if g.layers["ad"] {
		for _, un := range v.Units {
			ut := g.cat.UnitByID[un.Type]
			if ut.Kind != "ad" && ut.Kind != "reb" {
				continue
			}
			if ut.Kind == "ad" && !g.adHasAmmo(&un, ut) {
				continue // стрелять нечем: зона поражения не показывается
			}
			sx, sy := g.cam.ToScreen(un.X, un.Y)
			r := ut.RangeKm
			c := withAlpha(sideColor(my2), 90)
			if ut.Kind == "reb" {
				r = ut.RebKm
				c = color.RGBA{120, 60, 140, 110}
			}
			if r*z < 3 {
				continue
			}
			if un.State != sim.UnitDeployed {
				c = color.RGBA{110, 110, 110, 90}
			}
			circle(dst, sx, sy, r*z, c, 1.2)
		}
		for _, c := range v.Contacts {
			ut := g.cat.UnitByID[c.Type]
			if c.Kind != 1 || ut == nil || ut.Kind != "ad" {
				continue
			}
			sx, sy := g.cam.ToScreen(c.X, c.Y)
			age := v.Time - c.Seen
			a := uint8(140)
			if age > 120 {
				a = 70
			}
			circle(dst, sx, sy, ut.RangeKm*z, withAlpha(sideColor(en), a), 1.2)
		}
	}
	// Логистика.
	if g.layers["logistics"] {
		for _, b := range v.Buildings {
			bt := g.cat.BuildingByID[b.Type]
			if bt.Supply <= 0 {
				continue
			}
			sx, sy := g.cam.ToScreen(b.X, b.Y)
			d := b.Dir
			if d < 0 {
				d = g.dirAt(b.X, b.Y)
			}
			drawTextHalo(dst, sim.DirNames[d], sx, sy+10, 12, mapAccent, color.Black, 1)
			circle(dst, sx, sy, 9, mapAccent, 2)
		}
	}
	// Укрепления.
	if z > 0.9 {
		for i, f := range v.Fort {
			if f == 0 {
				continue
			}
			cx, cy := g.m.TileCenter(i%g.m.W, i/g.m.W)
			sx, sy := g.cam.ToScreen(cx, cy)
			if !g.visibleOnScreen(sx, sy) {
				continue
			}
			s := g.m.TileKm * z * 0.3
			for k := 0; k < int(f); k++ {
				line(dst, sx-s, sy-s+float64(k)*4, sx+s, sy-s+float64(k)*4, color.RGBA{110, 80, 40, 220}, 1.5)
			}
		}
		for _, i := range v.FortJobs {
			cx, cy := g.m.TileCenter(i%g.m.W, i/g.m.W)
			sx, sy := g.cam.ToScreen(cx, cy)
			s := g.m.TileKm * z * 0.4
			strokeRect(dst, sx-s, sy-s, 2*s, 2*s, color.RGBA{150, 110, 50, 200}, 1)
		}
	}
	// Города.
	for ci, c := range g.m.Cities {
		need := 1000000
		switch {
		case z > 3:
			need = 0
		case z > 1.6:
			need = 80000
		case z > 0.9:
			need = 200000
		case z > 0.55:
			need = 400000
		}
		if c.Pop < need {
			continue
		}
		sx, sy := g.cam.ToScreen(c.X, c.Y)
		if !g.visibleOnScreen(sx, sy) {
			continue
		}
		r := 2.0 + math.Min(4, float64(c.Pop)/400000)
		disc(dst, sx, sy, r, colMapText)
		size := 12.0
		if c.Pop > 500000 {
			size = 14
		}
		drawTextHalo(dst, c.Name, sx+r+3, sy-size*0.65, size, colMapText, color.RGBA{240, 236, 222, 255}, 0)
		// Название города занимает место первым: подписи значков его не перекрывают.
		tw := textWidth(c.Name, size)
		g.labels = append(g.labels, image.Rect(int(sx-r-2), int(sy-size*0.65), int(sx+r+5+tw), int(sy+size*0.45)))
		consider("city", 0, ci, c.X, c.Y, sx, sy)
	}
	// Контакты (разведданные о противнике).
	for _, c := range v.Contacts {
		sx, sy := g.cam.ToScreen(c.X, c.Y)
		if !g.visibleOnScreen(sx, sy) {
			continue
		}
		age := v.Time - c.Seen
		a := uint8(255)
		if c.Seen < 0 || age > 360 {
			a = 140
		} else if age > 60 {
			a = 200
		}
		col := withAlpha(sideColor(en), a)
		label := "?"
		if c.Kind == 0 {
			if c.Type != "" {
				label = g.bShort(c.Type)
			}
			s := math.Max(4.5, math.Min(13, z*4))
			if bt := g.cat.BuildingByID[c.Type]; bt != nil {
				drawBuildingIcon(dst, bt, sx, sy, s, col, false)
			} else {
				strokeRect(dst, sx-s/2, sy-s/2, s, s, col, 2)
			}
			if c.HP >= 0 && c.HP < 0.99 {
				fillRect(dst, sx-s/2, sy+s/2+1, s*c.HP, 2, mapBad)
			}
		} else {
			if ut := g.cat.UnitByID[c.Type]; ut != nil {
				label = ut.Short
			} else if c.Class != "" {
				label = "техн."
			}
			s := math.Max(4.5, math.Min(10, z*3))
			sx, sy = math.Round(sx), math.Round(sy)
			ring := math.Min(2.5, math.Max(1, s*0.25)) * mapLineK
			diamond(dst, sx, sy, s, col)
			diamond(dst, sx, sy, s-ring, color.RGBA{245, 240, 225, a})
			if ut := g.cat.UnitByID[c.Type]; ut != nil && s >= 7 {
				unitGlyph(dst, ut, sx, sy, (s-ring)*0.55, col)
			}
		}
		if z > 0.7 || (hov != nil && hov.id == c.ID) {
			g.mapLabel(dst, label, sx, sy-20, col, hov != nil && hov.id == c.ID)
		}
		consider("contact", c.ID, 0, c.X, c.Y, sx, sy)
	}
	// Свои здания.
	for _, b := range v.Buildings {
		sx, sy := g.cam.ToScreen(b.X, b.Y)
		if !g.visibleOnScreen(sx, sy) {
			continue
		}
		bt := g.cat.BuildingByID[b.Type]
		s := math.Max(4.5, math.Min(14, z*4))
		col := sideColor(my2)
		if b.Built < 1 {
			strokeRect(dst, sx-s/2, sy-s/2, s, s, col, 1.5)
			fillRect(dst, sx-s/2, sy+s/2-s*b.Built, s, s*b.Built, withAlpha(col, 150))
		} else {
			c := col
			if b.HP <= b.MaxHP*0.1 {
				c = color.RGBA{60, 60, 60, 255}
			}
			drawBuildingIcon(dst, bt, sx, sy, s, c, true)
			if b.Masked {
				strokeRect(dst, sx-s/2-2, sy-s/2-2, s+4, s+4, color.RGBA{60, 120, 50, 255}, 1.5)
			}
		}
		if f := b.HP / b.MaxHP; f < 0.99 && b.Built >= 1 {
			fillRect(dst, sx-s/2, sy+s/2+1, s, 3, color.RGBA{40, 40, 40, 200})
			fillRect(dst, sx-s/2, sy+s/2+1, s*f, 3, mapFrac(f))
		}
		if z > 1.3 || (hov != nil && hov.id == b.ID) {
			g.mapLabel(dst, bt.Short, sx, sy-s/2-15, col, (hov != nil && hov.id == b.ID) || g.sel.ID == b.ID)
		}
		if g.sel.Kind == "building" && g.sel.ID == b.ID {
			strokeRect(dst, sx-s/2-4, sy-s/2-4, s+8, s+8, mapAccent, 2)
		}
		consider("building", b.ID, 0, b.X, b.Y, sx, sy)
	}
	// Свои юниты.
	now := time.Now()
	for _, un := range v.Units {
		ux, uy := g.smooth.get(false, un.ID, un.X, un.Y, now)
		sx, sy := g.cam.ToScreen(ux, uy)
		if !g.visibleOnScreen(sx, sy) {
			continue
		}
		ut := g.cat.UnitByID[un.Type]
		col := sideColor(my2)
		w, h := math.Max(7, math.Min(22, z*6)), math.Max(5, math.Min(14, z*4))
		fillRect(dst, sx-w/2, sy-h/2, w, h, color.RGBA{245, 240, 225, 255})
		strokeRect(dst, sx-w/2, sy-h/2, w, h, col, 2)
		unitGlyph(dst, ut, sx, sy, h*0.32, col)
		if un.State != sim.UnitDeployed {
			line(dst, sx-w/2, sy+h/2, sx+w/2, sy-h/2, col, 1.5)
		}
		if z > 1.1 || (hov != nil && hov.id == un.ID) {
			g.mapLabel(dst, ut.Short, sx, sy-h/2-15, col, (hov != nil && hov.id == un.ID) || g.sel.ID == un.ID || g.multi[un.ID])
		}
		if ut.Kind == "ad" && ut.Magazine > 0 && un.Ready < float64(ut.Magazine)-0.01 {
			f := un.Ready / float64(ut.Magazine)
			fillRect(dst, sx-w/2, sy+h/2+2, w, 3, color.RGBA{40, 40, 40, 220})
			c := mapWarn
			if un.Ready < 1 {
				c = mapBad
			}
			fillRect(dst, sx-w/2, sy+h/2+2, w*f, 3, c)
		}
		if len(un.Path) > 0 {
			px, py := sx, sy
			for k, p := range un.Path {
				qx, qy := g.cam.ToScreen(p.X, p.Y)
				if k < len(un.PathRail) && un.PathRail[k] {
					// участок эшелоном по железной дороге: жирнее и золотым
					line(dst, px, py, qx, qy, withAlpha(mapAccent, 220), 2.5)
				} else {
					line(dst, px, py, qx, qy, withAlpha(col, 140), 1)
				}
				px, py = qx, qy
			}
		}
		if (g.sel.Kind == "unit" && g.sel.ID == un.ID) || g.multi[un.ID] {
			strokeRect(dst, sx-w/2-4, sy-h/2-4, w+8, h+8, mapAccent, 2)
		}
		consider("unit", un.ID, 0, un.X, un.Y, sx, sy)
	}
	// Главный удар.
	if v.HasMain {
		sx, sy := g.cam.ToScreen(v.MainX, v.MainY)
		circle(dst, sx, sy, g.cat.Rules.MainEffortKm*z, color.RGBA{200, 120, 20, 200}, 2)
		drawTextHalo(dst, "ГЛАВНЫЙ УДАР", sx, sy-g.cat.Rules.MainEffortKm*z-17, 13, color.RGBA{180, 90, 10, 255}, color.White, 1)
	}
	g.drawShots(dst, v, now)
	// Летящие боеприпасы.
	for _, p := range v.Projs {
		sx, sy := g.cam.ToScreen(g.smooth.get(true, p.ID, p.X, p.Y, now))
		if p.Side == my2 && len(p.Path) > 0 && p.Engaged >= 0 {
			px, py := sx, sy
			for _, q := range p.Path {
				qx, qy := g.cam.ToScreen(q.X, q.Y)
				line(dst, px, py, qx, qy, color.RGBA{60, 60, 60, 60}, 1)
				px, py = qx, qy
			}
		}
		if p.Engaged < 0 {
			continue // ещё не стартовал
		}
		col := sideColor(p.Side)
		s := 6.0
		h := p.Heading
		x1, y1 := sx+math.Cos(h)*s, sy+math.Sin(h)*s
		x2, y2 := sx+math.Cos(h+2.5)*s*0.8, sy+math.Sin(h+2.5)*s*0.8
		x3, y3 := sx+math.Cos(h-2.5)*s*0.8, sy+math.Sin(h-2.5)*s*0.8
		triangle(dst, x1, y1, x2, y2, x3, y3, col)
		if p.Engaged > 0 {
			circle(dst, sx, sy, 8, mapWarn, 1)
		}
		consider("proj", p.ID, 0, p.X, p.Y, sx, sy)
	}
	// Спутники.
	if g.layers["sats"] {
		for i, s := range v.Sats {
			p := s.Pass
			band := withAlpha(sideColor(s.Side), 30)
			col := withAlpha(sideColor(s.Side), 160)
			x0, y0 := g.cam.ToScreen(p.X0, p.Y0)
			x1, y1 := g.cam.ToScreen(p.X0+p.DX*p.L, p.Y0+p.DY*p.L)
			line(dst, x0, y0, x1, y1, band, float32(math.Max(1, p.Swath*z)))
			line(dst, x0, y0, x1, y1, col, 1)
			lbl := s.Name
			if p.Active {
				sx, sy := g.cam.ToScreen(p.X, p.Y)
				disc(dst, sx, sy, 6, sideColor(s.Side))
				lbl += " — съёмка"
			} else {
				lbl += " — через " + fmtMin(p.Start-v.Time)
			}
			// подпись там, где трасса входит в видимую часть карты
			ly := math.Max(float64(g.cam.Y), topH) + 54 + float64(i%4)*15 // ниже верхней строки и кнопок слоёв
			t := (ly - y0) / (y1 - y0)
			lx := x0 + (x1-x0)*t
			drawTextHalo(dst, lbl, lx+6, ly, 11, sideColor(s.Side), color.White, 0)
		}
	}
	// План удара.
	if g.mode == modeStrike {
		g.drawStrikePlan(dst)
	}
	if g.mode == modePalantir {
		g.drawPalantirPlan(dst)
	}
	// Призрак строительства.
	if g.mode == modeBuild && !u.in.overUI {
		wx, wy := g.cam.ToWorld(mx, my)
		_ = wx
		_ = wy
		s := math.Max(8, math.Min(14, z*4))
		fillRect(dst, mx-s/2, my-s/2, s, s, withAlpha(sideColor(my2), 140))
		drawTextHalo(dst, g.bName(g.buildType), mx+12, my-8, 13, colMapText, color.White, 0)
	}
	if g.mode == modeFort {
		drawTextHalo(dst, "Укрепления: зажмите ЛКМ и ведите по своим тайлам. ПКМ/Esc — выход", mx+14, my, 12, colMapText, color.White, 0)
	}
	if g.mode == modeMain {
		drawTextHalo(dst, "Укажите направление главного удара", mx+14, my, 13, colMapText, color.White, 0)
	}
	if g.mode == modePlace && g.placeType != "" {
		if ut := g.cat.UnitByID[g.placeType]; ut != nil {
			if ut.RangeKm > 0 {
				circle(dst, mx, my, ut.RangeKm*g.cam.Z, withAlpha(sideColor(my2), 160), 1)
			}
			unitGlyph(dst, ut, mx, my, 7, sideColor(my2))
			drawTextHalo(dst, ut.Name, mx+14, my-6, 13, colMapText, color.White, 0)
		} else {
			disc(dst, mx, my, 6, withAlpha(sideColor(my2), 160))
			drawTextHalo(dst, g.bName(g.placeType), mx+14, my-6, 13, colMapText, color.White, 0)
		}
	}
	return hov
}

func colorForFrac(f float64) color.RGBA {
	switch {
	case f > 0.7:
		return colGood
	case f > 0.35:
		return colWarn
	}
	return colBad
}

// mapFrac — то же для полосок состояния на карте.
func mapFrac(f float64) color.RGBA {
	switch {
	case f > 0.7:
		return mapGood
	case f > 0.35:
		return mapWarn
	}
	return mapBad
}

func fmtMin(m float64) string {
	if m < 60 {
		return fmt.Sprintf("%.0f мин", m)
	}
	return fmt.Sprintf("%.1f ч", m/60)
}

// mapInput — клики по карте.
func (g *Game) mapInput(hov *hoverItem) {
	u := &g.ui
	in := &u.in
	overMap := u.mouseIn(g.cam.X, g.cam.Y, g.cam.W, g.cam.H) && !in.overUI
	if overMap && in.wheel != 0 {
		g.zoomAt(math.Pow(1.15, in.wheel), float64(in.mx), float64(in.my))
	}
	// Подсказка.
	if overMap && hov != nil && !g.dragging {
		u.tip = g.hoverText(hov)
	}
	// Перетаскивание карты.
	if g.dragging {
		if in.down || in.mdown {
			ox, oy := g.cam.CX, g.cam.CY
			g.camMo.stop()
			g.cam.CX = g.dragCX - float64(in.mx-g.dragX)/g.cam.Z
			g.cam.CY = g.dragCY - float64(in.my-g.dragY)/g.cam.Z
			clampCam(&g.cam, g.m.WidthKm(), g.m.HeightKm())
			g.dragTr.note(g.cam.CX-ox, g.cam.CY-oy, g.frameDT, time.Now())
			return
		}
		g.dragging = false
		vx, vy := g.dragTr.release(time.Now())
		g.camMo.fling(&g.cam, vx, vy)
		return
	}
	if in.mdown && overMap {
		g.dragging, g.dragX, g.dragY, g.dragCX, g.dragCY = true, in.mx, in.my, g.cam.CX, g.cam.CY
		g.dragTr = dragTracker{}
		g.camMo.stop()
		return
	}
	wx, wy := g.cam.ToWorld(float64(in.mx), float64(in.my))
	switch g.mode {
	case modeFort:
		if in.rclick {
			g.mode = modeNone
			return
		}
		if in.down && overMap {
			if g.fortPainted == nil {
				g.fortPainted = map[int]bool{}
			}
			tx, ty := g.m.TileAt(wx, wy)
			if g.m.In(tx, ty) {
				g.fortPainted[g.m.Idx(tx, ty)] = true
			}
			in.consumed = true
			return
		}
		if !in.down && len(g.fortPainted) > 0 {
			var pts []sim.Pt
			for i := range g.fortPainted {
				cx, cy := g.m.TileCenter(i%g.m.W, i/g.m.W)
				pts = append(pts, sim.Pt{X: cx, Y: cy})
			}
			g.send(sim.Command{Kind: sim.CmdFort, Pts: pts})
			g.fortPainted = nil
		}
		return
	}
	// Рамка выделения (Shift + ЛКМ по пустой карте).
	if g.rect != nil {
		g.rect.x1, g.rect.y1 = in.mx, in.my
		if in.down {
			in.consumed = true
			return
		}
		r := *g.rect
		g.rect = nil
		g.rectSelect(r)
		return
	}
	if !overMap || in.consumed {
		return
	}
	if in.click && g.mode == modeNone && shiftHeld() {
		if hov != nil && hov.kind == "unit" {
			g.toggleMulti(hov.id)
			return
		}
		if hov == nil {
			g.rect = &selRect{in.mx, in.my, in.mx, in.my}
			return
		}
	}
	if in.click {
		switch g.mode {
		case modeBuild:
			g.send(sim.Command{Kind: sim.CmdBuild, Item: g.buildType, X: wx, Y: wy})
			if !ebiten.IsKeyPressed(ebiten.KeyShift) {
				g.mode = modeNone
			}
			return
		case modeMain:
			g.send(sim.Command{Kind: sim.CmdMainEffort, Int: 1, X: wx, Y: wy})
			g.mode = modeNone
			return
		case modePlace:
			g.send(sim.Command{Kind: sim.CmdPlace, Item: g.placeType, X: wx, Y: wy})
			return
		case modePalantir:
			p := sim.Pt{X: wx, Y: wy}
			if hov != nil && (hov.kind == "contact" || hov.kind == "city") {
				p = sim.Pt{X: hov.x, Y: hov.y}
			}
			g.pal.Target, g.pal.HasT = p, true
			return
		case modeStrike:
			p := sim.Pt{X: wx, Y: wy}
			if hov != nil && (hov.kind == "contact" || hov.kind == "city") {
				p = sim.Pt{X: hov.x, Y: hov.y}
			}
			g.strike.Pts = append(g.strike.Pts, p)
			return
		}
		g.multi = nil
		if hov != nil {
			g.sel = Selection{Kind: hov.kind, ID: hov.id, Idx: hov.idx}
		} else {
			// Начинаем перетаскивание пустой карты.
			g.dragging, g.dragX, g.dragY, g.dragCX, g.dragCY = true, in.mx, in.my, g.cam.CX, g.cam.CY
			g.dragTr = dragTracker{}
			g.camMo.stop()
			g.sel = Selection{}
		}
		return
	}
	if in.rclick {
		switch g.mode {
		case modeStrike:
			if n := len(g.strike.Pts); n > 0 {
				g.strike.Pts = g.strike.Pts[:n-1]
			}
			return
		case modeBuild, modeMain, modePlace, modePalantir:
			g.mode = modeNone
			return
		}
		if g.view.Placement { // ПКМ по поставленному объекту возвращает его в резерв
			if hov != nil && (hov.kind == "unit" || hov.kind == "building") {
				g.send(sim.Command{Kind: sim.CmdUnplace, ID: hov.id})
			}
			return
		}
		if ids := g.multiIDs(); ids != nil {
			g.moveMulti(ids, wx, wy)
		} else if g.sel.Kind == "unit" {
			g.send(sim.Command{Kind: sim.CmdMove, ID: g.sel.ID, X: wx, Y: wy})
		}
	}
}

func (g *Game) hoverText(h *hoverItem) string {
	v := g.view
	switch h.kind {
	case "city":
		c := g.m.Cities[h.idx]
		return fmt.Sprintf("%s — %d тыс. жителей", c.Name, c.Pop/1000)
	case "building":
		if b := g.findBuilding(h.id); b != nil {
			return fmt.Sprintf("%s\nСостояние %.0f%%", b.Name, b.HP/b.MaxHP*100)
		}
	case "unit":
		if un := g.findUnit(h.id); un != nil {
			return fmt.Sprintf("%s — %s", g.uName(un.Type), sim.UnitStateNames[un.State])
		}
	case "contact":
		if c := g.findContact(h.id); c != nil {
			return g.contactTitle(c) + "\n" + ageText(v.Time, c.Seen) + " · " + c.Source
		}
	case "proj":
		for _, p := range v.Projs {
			if p.ID == h.id {
				m := g.cat.MunitionByID[p.Munition]
				s := m.Name
				if p.Side != v.Side {
					s = "Цель: " + s
				}
				return s
			}
		}
	}
	return ""
}

func (g *Game) contactTitle(c *sim.Contact) string {
	name := "Неопознанный объект"
	if c.Kind == 1 {
		name = "Неопознанная техника"
	}
	if c.Type != "" {
		if c.Kind == 0 {
			name = g.bName(c.Type)
		} else {
			name = g.uName(c.Type)
		}
	} else if c.Class != "" {
		name = capFirst(c.Class)
	}
	return name
}

func (g *Game) findBuilding(id uint32) *sim.Building {
	for i := range g.view.Buildings {
		if g.view.Buildings[i].ID == id {
			return &g.view.Buildings[i]
		}
	}
	return nil
}

func (g *Game) findUnit(id uint32) *sim.Unit {
	for i := range g.view.Units {
		if g.view.Units[i].ID == id {
			return &g.view.Units[i]
		}
	}
	return nil
}

func (g *Game) findContact(id uint32) *sim.Contact {
	for i := range g.view.Contacts {
		if g.view.Contacts[i].ID == id {
			return &g.view.Contacts[i]
		}
	}
	return nil
}

// ---------------------------------------------------------------------
// Верхняя панель.

func fmtNum(v float64) string {
	a := math.Abs(v)
	switch {
	case a >= 100000:
		return fmt.Sprintf("%.0fk", v/1000)
	case a >= 10000:
		return fmt.Sprintf("%.1fk", v/1000)
	}
	return fmt.Sprintf("%.0f", v)
}

func fmtRate(v float64) string {
	if v >= 0 {
		return "+" + fmtNum(v)
	}
	return fmtNum(v)
}

// noResearch — исследование не выбрано, хотя есть что изучать.
func (g *Game) noResearch() bool {
	v := g.view
	if v.Research != "" {
		return false
	}
	for _, t := range g.cat.Tech[data.SideKeys[v.Side]] {
		if st, _ := sim.TechStatus(v.Researched, g.cat, v.Side, t.ID); st == sim.TechOpen {
			return true
		}
	}
	return false
}

// drawResearchBadge — пульсирующая точка у вкладки «Наука», пока не выбрано исследование.
func (g *Game) drawResearchBadge(bx, by, bw int) {
	if g.techOpen || !g.noResearch() {
		return
	}
	u := &g.ui
	pulse := 0.5 + 0.5*math.Sin(float64(u.in.tick)/12)
	cx, cy := float64(bx+bw-6), float64(by+5)
	disc(u.screen, cx, cy, 5+1.5*pulse, withAlpha(colWarn, uint8(110+90*pulse)))
	disc(u.screen, cx, cy, 3.5, colWarn)
	u.Tooltip(bx, by, bw, 26, "Не выбрано исследование — откройте «Наука» и выберите, что изучать")
}

func capFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// diamond — ромб (значок техники).
func diamond(dst *ebiten.Image, x, y, s float64, c color.Color) {
	triangle(dst, x, y-s, x+s, y, x, y+s, c)
	triangle(dst, x, y-s, x-s, y, x, y+s, c)
}

// mapLabel — подпись на карте без наложения на уже нарисованные.
func (g *Game) mapLabel(dst *ebiten.Image, text string, x, y float64, col color.RGBA, force bool) {
	w := textWidth(text, 11)
	r := image.Rect(int(x-w/2)-1, int(y), int(x+w/2)+1, int(y+13))
	if !force {
		for _, o := range g.labels {
			if r.Overlaps(o) {
				return
			}
		}
	}
	g.labels = append(g.labels, r)
	drawTextHalo(dst, text, x, y, 11, col, color.RGBA{240, 236, 222, 210}, 1)
}

// moraleEffects — текущее влияние морали на игру (для подсказки и панели).
func (g *Game) moraleEffects() string {
	r := g.cat.Rules
	m := g.view.Morale
	return fmt.Sprintf("Мораль %.0f. Сила фронта ×%.2f, потери ×%.2f, выпуск и налоги ×%.2f, приток людей ×%.2f.",
		m, sim.MoraleFront(r, m), sim.MoraleLosses(r, m), sim.MoraleProd(r, m), sim.MoraleLevy(r, m))
}

// adHasAmmo — может ли комплекс ПВО стрелять: есть заряженные ракеты или
// запас, из которого их можно перезарядить (у пушек — боеприпасы).
func (g *Game) adHasAmmo(un *sim.Unit, ut *data.UnitType) bool {
	if un.Ready >= 1 {
		return true
	}
	if ut.Interceptor != "" {
		return g.view.Stocks[ut.Interceptor] >= 1
	}
	return g.view.Res[data.ResAmmo] >= 0.2
}

// resStorageKey — ключ вместимости складов для ресурса (пусто — не хранится на складах).
func resStorageKey(i int) string {
	switch i {
	case data.ResFuel:
		return "fuel"
	case data.ResSteel:
		return "steel"
	case data.ResAmmo:
		return "ammo"
	case data.ResElectronics:
		return "electronics"
	}
	return ""
}

var spendNames = map[string]string{
	sim.SpendOrders: "госзаказ", sim.SpendBuild: "стройка", sim.SpendImport: "закупки", sim.SpendRepair: "ремонт",
	sim.SpendPlants: "заводы (расход денег)", sim.SpendScience: "исследования", sim.SpendOther: "прочее",
}

// moneyTip — подсказка к деньгам в шапке: остаток, чистый поток, разбивка дохода и расходов.
func (g *Game) moneyTip(i int) string {
	v := g.view
	m := func(x float64) string { return data.MoneyText(v.Side, x) }
	ip := v.IncomeParts
	tip := fmt.Sprintf("%s: %s, чистое изменение %s в час", data.ResName(i, v.Side), m(v.Res[i]), m(v.Rates[i]))
	tip += fmt.Sprintf("\n\nДоход %s в час (до общего множителя):\n  база %s, города %s, торговые склады %s, экспорт %s", m(v.Income), m(ip.Base), m(ip.Cities), m(ip.Trade), m(ip.Export))
	if v.SurplusSold >= 0.5 {
		tip += fmt.Sprintf("\n  продано излишков со складов за партию: %s", m(v.SurplusSold))
	}
	if ip.SanctionLoss > 0.5 {
		tip += fmt.Sprintf("\n  санкции −%s", m(ip.SanctionLoss))
	}
	tip += fmt.Sprintf("\n  здоровье промышленности ×%.2f, общий множитель ×%.2f", ip.Industry, ip.K)
	tip += "\n\nРасходы в час:"
	total := 0.0
	for _, c := range sim.SpendCats {
		if r := v.SpendRate[c]; r >= 0.05 {
			tip += fmt.Sprintf("\n  %s %s", spendNames[c], m(r))
			total += r
		}
	}
	if total == 0 {
		tip += " нет"
	}
	return tip
}
