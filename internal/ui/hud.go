package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
)

// Рамка партии: верхняя строка с запасами и временем, полоса разделов слева, слои карты и сообщения.

const (
	topH   = 64
	railW  = 72             // полоса разделов
	panelW = 408            // панель открытого раздела
	leftW  = railW + panelW // где начинается свободная карта, когда панель открыта
	infoW  = 390
	infoH  = 410
)

// leftEdge — где сейчас начинается свободная от панелей карта.
func (g *Game) leftEdge() int {
	if g.panelOff {
		return railW
	}
	return leftW
}

// flushPanel — подложка, прижатая к краю экрана: без скруглений.
func (u *UI) flushPanel(x, y, w, h int, tint float32) {
	auditRect(float64(x), float64(y), float64(w), float64(h))
	if u.on {
		u.glassPanel(float32(x), float32(y), float32(w), float32(h), 0, tint)
	} else {
		fillRect(u.screen, float64(x), float64(y), float64(w), float64(h), colPanel)
		strokeRect(u.screen, float64(x), float64(y), float64(w), float64(h), colBorder, 1)
	}
	u.blockUI(x, y, w, h)
}

// ---------------------------------------------------------------------
// Верхняя строка.

var resIcons = [data.NumRes]rune{icCurrencyRubel, icBarrel, icBox, icCpu, icBomb}

func (g *Game) drawTopBar() {
	u := &g.ui
	v := g.view
	u.flushPanel(0, 0, u.W, topH, 0.9)

	// Сторона игрока.
	drawFlag(u.screen, v.Side, railW/2-17, 12, 34, 22)
	drawText(u.screen, data.SideNames[v.Side], railW/2, 40, 12, colText, 1)
	x := float64(railW + 14)
	if v.Sandbox && !v.Solo {
		if u.IconButton(railW+4, 14, 36, 36, icArrowsExchange, false, true, "Песочница: перейти на другую сторону") {
			// Новое представление придёт со следующим кадром.
			g.sess.SetSide(1 - v.Side)
			g.sel = Selection{}
			g.mode = modeNone
			g.evSeen, g.evInit = 0, false
			g.rend.lastFog = nil
		}
		x += 42
	}
	rx := g.drawTimeBlock()

	// Ячейки показателей: значок с подписью, под ними значение и изменение в час.
	cell := func(icon rune, label, value string, vc color.Color, extra string, ec color.Color, minW float64, tip string) {
		w := math.Max(minW, math.Max(19+textWidth(label, 12), textWidth(value, 17)+6+textWidth(extra, 12))+18)
		if x+w > float64(rx)+14 {
			return // на узком окне последняя ячейка уступает место времени
		}
		drawIcon(u.screen, icon, x+7, 19, 16, colDim)
		drawText(u.screen, label, x+19, 11, 12, colDim, 0)
		drawBold(u.screen, value, x, 30, 17, vc, 0)
		if extra != "" {
			drawText(u.screen, extra, x+textWidth(value, 17)+8, 35, 12, ec, 0)
		}
		u.Tooltip(int(x)-4, 6, int(w)-6, topH-12, tip)
		x += w
	}
	for i := 0; i < data.NumRes; i++ {
		rc := colDim
		switch {
		case v.Rates[i] < -0.05:
			rc = colBad
		case v.Rates[i] > 0.05:
			rc = colGood
		}
		name := data.ResName(i, v.Side)
		if i == data.ResMoney {
			icon := rune(icCurrencyRubel)
			if v.Side == data.UA {
				icon = icCurrencyHryvnia
			}
			rate := data.MoneyShort(v.Side, v.Rates[i])
			if v.Rates[i] >= 0 {
				rate = "+" + rate
			}
			cell(icon, name, data.MoneyShort(v.Side, v.Res[i]), colText, rate+"/ч", rc, 124, g.moneyTip(i))
			continue
		}
		tip := fmt.Sprintf("%s: %.0f, чистое изменение %.1f в час (с учётом госзаказа, ремонта и науки)", name, v.Res[i], v.Rates[i])
		vc := colText
		if key := resStorageKey(i); key != "" {
			if capK := v.StorageCap[key]; capK > 0 {
				tip += fmt.Sprintf("\nСклады: %.0f / %.0f (скрытые, неуничтожимые: %.0f)", v.Res[i], capK, v.HiddenCap[key])
				if v.Res[i] >= 0.98*capK {
					vc = colWarn
					tip += "\nСклады полны: излишек продаётся автоматически. При ударе по складам сгорает запас сверх скрытой вместимости."
				}
			}
		}
		cell(resIcons[i], name, fmtNum(v.Res[i]), vc, fmtRate(v.Rates[i])+"/ч", rc, 108, tip)
	}
	cell(icHeart, "Мораль", fmt.Sprintf("%.0f", v.Morale), colorForFrac(v.Morale/100), "", colDim, 76,
		g.moraleEffects()+"\nПадает от потерь, блэкаутов, потери городов, мобилизации; растёт от помощи, взятия городов, поражения ключевых объектов врага и пропаганды.")
	cell(icUsers, "Резерв", fmt.Sprintf("%.0fk", v.People), colText, "", colDim, 76,
		fmt.Sprintf("Мобилизационный резерв, тыс. человек. Потеря рабочей силы: %.0f%%", v.LaborLoss*100))
	ec := colGood
	if v.Blackout > 0.05 {
		ec = colBad
	}
	etip := fmt.Sprintf("Генерация / потребление, МВт. Без света: %.0f%% населения", v.Blackout*100)
	enemy := ""
	if len(v.EnemyPower) > 0 {
		etip += fmt.Sprintf("\nПротивник (оценка по разведданным): ≈%.0f / ≈%.0f МВт. Подробно — раздел «Разведка».", v.EnemyGen, v.EnemyUse)
		enemy = fmt.Sprintf("враг ≈%.0f/%.0f", v.EnemyGen, v.EnemyUse)
		val := fmt.Sprintf("%.0f/%.0f", v.Power[0], v.Power[1])
		if x+textWidth(val, 17)+textWidth(enemy, 12)+24 > float64(rx) {
			enemy = ""
		}
	}
	cell(icBolt, "Энергия, МВт", fmt.Sprintf("%.0f/%.0f", v.Power[0], v.Power[1]), ec, enemy, colDim, 110, etip)
}

// drawTimeBlock — правая часть верхней строки: игровое время, пауза и скорость, сохранение и меню.
// Возвращает x своего левого края.
func (g *Game) drawTimeBlock() int {
	u := &g.ui
	v := g.view
	rx := u.W - 12 - 40
	if u.IconButton(rx, 12, 40, 40, icMenu2, g.menuOpen, true, "Меню (Esc)") {
		g.toggleGameMenu()
	}
	if g.sess.IsHost() {
		rx -= 46
		if u.IconButton(rx, 12, 40, 40, icDeviceFloppy, false, true, "Сохранить игру (F5)") {
			g.quickSave()
		}
	}
	const w, sw = 264, 29 // ширина столбца времени и кнопки скорости
	x := rx - 14 - w
	fillRect(u.screen, float64(x-14), 12, 1, topH-24, color.RGBA{30, 30, 30, 30})

	tc := colText
	if v.Paused {
		tc = colAccent
	}
	drawDisplay(u.screen, capFirst(sim.FmtTime(v.Time)), float64(x), 5, 21, tc, 0)
	st := ""
	switch {
	case !v.War:
		st = "до войны " + fmtMin(v.PrepEnd-v.Time)
	case v.Paused:
		st = "пауза"
	case !v.Sandbox && v.TimeLocked:
		st = fmt.Sprintf("×%d, хост", int(sim.SpeedMult[min(max(v.Speed, 1), 5)]))
	}
	sc := colDim
	if !v.War {
		sc = colWarn
	}
	drawText(u.screen, st, float64(x+w), 11, 12, sc, 2)

	pw := w - 5*(sw+3)
	label, icon, kind := "Пауза", rune(icPlayerPause), btnPlain
	if v.Pausing {
		label, icon, kind = "Продолжить", icPlayerPlay, btnPrimary
	}
	s, dy, hit := u.btn(kind, x, 33, pw-3, 24, false, !v.TimeLocked)
	lw := textWidth(label, 12)
	lx := float64(x) + (float64(pw-3)-lw-16)/2
	drawIcon(u.screen, icon, lx+6, 45+dy, 14, s.text)
	drawText(u.screen, label, lx+16, 37.5+dy, 12, s.text, 0)
	if hit {
		p := 1
		if v.Pausing {
			p = 0
		}
		g.send(sim.Command{Kind: sim.CmdPause, Int: p})
	}
	tip := "Клавиша Пробел."
	if !v.Sandbox {
		tip = "Паузой управляет хост. Клавиша Пробел."
	}
	u.Tooltip(x, 33, pw-3, 24, tip+lockNote(v))
	for k := 1; k <= 5; k++ {
		bx := x + pw + (k-1)*(sw+3) + 3
		if u.ButtonState(bx, 33, sw, 24, fmt.Sprintf("×%d", int(sim.SpeedMult[k])), v.MySpeed == k, !v.TimeLocked) {
			g.send(sim.Command{Kind: sim.CmdSpeed, Int: k})
		}
		u.Tooltip(bx, 33, sw, 24, fmt.Sprintf("Скорость ×%.0f. Клавиши [ и ] — медленнее и быстрее.%s", sim.SpeedMult[k], lockNote(v)))
	}
	return x - 14
}

// ---------------------------------------------------------------------
// Полоса разделов.

// tab — раздел левой панели: подпись на полосе, заголовок панели и значок.
type tab struct {
	name, title string
	icon        rune
}

var tabs = []tab{
	{"Фронт", "Фронт", icCrosshair},
	{"Госзаказ", "Госзаказ", icClipboardList},
	{"Арсенал", "Арсенал", icRocket},
	{"Стройка", "Строительство", icCrane},
	{"Наука", "Исследования", icFlask},
	{"Импорт", "Закупки за рубежом", icShip},
	{"Разведка", "Разведка", icBinoculars},
	{"Журнал", "Журнал событий", icNotebook},
	{"Задания", "Задания", icListCheck},
}

// Номера разделов, к которым обращаются из других мест.
const (
	tabIDScience  = 4
	tabIDMissions = 8
)

// tabInfo — раздел i; у стороны под санкциями вместо заданий — санкции.
func (g *Game) tabInfo(i int) tab {
	if i == tabIDMissions && g.view != nil && len(g.view.Sanctions) > 0 {
		return tab{"Санкции", "Санкции", icBan}
	}
	return tabs[i]
}

// openTab открывает раздел (и разворачивает панель, если она была свёрнута).
func (g *Game) openTab(i int) { g.tab, g.panelOff = i, false }

func (g *Game) drawRail() {
	u := &g.ui
	h := u.H - topH
	u.flushPanel(0, topH, railW, h, 0.92)
	const footH = 52
	rh := min(62, (h-footH-8)/len(tabs))
	for i := range tabs {
		t := g.tabInfo(i)
		y := topH + 6 + i*rh
		on := g.tab == i && !g.panelOff
		hover := u.mouseIn(0, y, railW, rh)
		c, lc := colDim, colDim
		switch {
		case on:
			fillRect(u.screen, 1, float64(y), railW-2, float64(rh-2), color.RGBA{34, 25, 7, 34})
			fillRect(u.screen, 0, float64(y), 3, float64(rh-2), colAccent)
			c, lc = colAccent, colText
		case hover:
			u.rowHi(1, float64(y), railW-2, float64(rh-2))
			c, lc = colText, colText
		}
		cy := float64(y) + float64(rh)/2
		drawIcon(u.screen, t.icon, railW/2, cy-9, 25, c)
		drawText(u.screen, t.name, railW/2, cy+8, 12, lc, 1)
		if u.clicked(0, y, railW, rh) {
			if on {
				g.panelOff = true // повторный щелчок по открытому разделу сворачивает панель
			} else {
				g.openTab(i)
			}
		}
		if i == tabIDScience && g.view != nil {
			g.drawResearchBadge(4, y+4, railW-14)
		}
		g.tutTabDot(i, 4, y+4, railW-14)
	}
	icon, tip := rune(icLayoutSidebarLeftCollapse), "Свернуть панель (Tab)"
	if g.panelOff {
		icon, tip = icLayoutSidebarLeftExpand, "Показать панель (Tab)"
	}
	s, dy, hit := u.btn(btnGhost, 14, u.H-footH+4, railW-28, 40, false, true)
	drawIcon(u.screen, icon, railW/2, float64(u.H-footH+24)+dy, 24, s.text)
	u.Tooltip(14, u.H-footH+4, railW-28, 40, tip)
	if hit {
		g.panelOff = !g.panelOff
	}
}

// ---------------------------------------------------------------------
// Слои карты и сообщения.

var mapLayers = []struct {
	key, name, tip string
	icon           rune
}{
	{"fog", "Туман", "Затемнение неразведанных районов", icCloudFog},
	{"ad", "ПВО", "Зоны поражения своих ПВО, РЭБ и известных ПВО противника", icShield},
	{"sats", "Спутники", "Трассы ближайших пролётов спутников обеих сторон", icSatellite},
	{"logistics", "Логистика", "Логистические узлы и их направления", icRoute},
	{"energy", "Энергия", "Энергия областей: красный — дефицит (меньше 70%), жёлтый — частичная нехватка, зелёный — норма. У противника — оценка по разведданным (бледнее); нет цвета — данных нет", icBolt},
	{"deposits", "Ресурсы", "Месторождения: нефть (тёмные), газ (голубые), уголь (коричневые), руда (рыжие)", icPick},
}

// drawLayerButtons — переключатели слоёв над картой; если места мало, остаются одни значки.
func (g *Game) drawLayerButtons() {
	u := &g.ui
	const h, gap = 30, 4
	x, y := g.leftEdge()+10, topH+8
	room := u.W - infoW - 16 - x
	full := gap
	for _, l := range mapLayers {
		full += int(textWidth(l.name, 13)) + 42 + gap
	}
	names := full <= room
	if !names {
		full = len(mapLayers)*(38+gap) + gap
	}
	u.Panel(x, y, full, h+2*gap)
	x += gap
	y += gap
	for _, l := range mapLayers {
		bw := 38
		if names {
			bw = int(textWidth(l.name, 13)) + 42
		}
		s, dy, hit := u.btn(btnGhost, x, y, bw, h, g.layers[l.key], true)
		cy := float64(y+h/2) + dy
		tip := l.tip
		if names {
			drawIcon(u.screen, l.icon, float64(x+17), cy, 18, s.text)
			drawText(u.screen, l.name, float64(x+31), cy-8, 13, s.text, 0)
		} else {
			drawIcon(u.screen, l.icon, float64(x+bw/2), cy, 20, s.text)
			tip = l.name + ". " + tip
		}
		u.Tooltip(x, y, bw, h, tip)
		if hit {
			g.layers[l.key] = !g.layers[l.key]
			g.tutNote(tutLayer, false)
		}
		x += bw + gap
	}
}

// toastW — предельная ширина сообщения: оно не заходит под карточку справа.
const toastW = 470

func (g *Game) drawToasts() {
	u := &g.ui
	x := float64(g.leftEdge()) + 14
	y := float64(u.H - 14)
	now := time.Now()
	shown := 0
	for i := len(g.toasts) - 1; i >= 0 && shown < toastMax; i-- {
		t := &g.toasts[i]
		age := now.Sub(t.at).Seconds()
		if age > toastLife {
			continue
		}
		shown++
		// Последние полторы секунды сообщение гаснет, первые 0,25 с проявляется.
		k := 1.0
		if age > toastLife-1.5 {
			k = (toastLife - age) / 1.5
		}
		if age < 0.25 {
			k *= age / 0.25
		}
		if g.auto != nil {
			k = 1
		}
		a := uint8(255 * k)
		txt := t.text
		if t.count > 1 {
			txt = fmt.Sprintf("%s ×%d", t.text, t.count)
		}
		lines := wrap(txt, 14, toastW-34)
		if len(lines) > 3 {
			lines = append(lines[:2], strings.Join(lines[2:], " "))
			lines[2] = fitText(lines[2], 14, toastW-34)
		}
		w := 0.0
		for _, l := range lines {
			w = math.Max(w, textWidth(l, 14))
		}
		w += 32
		h := float64(len(lines)*19 + 13)
		y -= h
		c := colDim
		switch {
		case t.level == 1:
			c = colWarn
		case t.level >= 2:
			c = colBad
		}
		ix, iy, iw, ih := int(x), int(y), int(w), int(h)
		hover := t.has && u.mouseIn(ix, iy, iw, ih)
		if t.has {
			u.blockUI(ix, iy, iw, ih)
			if u.clicked(ix, iy, iw, ih) {
				g.centerOn(t.x, t.y)
			}
			u.Tooltip(ix, iy, iw, ih, "Показать место на карте")
		}
		rim := float32(0.16 * k)
		if hover {
			rim = float32(0.5 * k)
		}
		auditRect(x, y, w, h)
		u.box(x, y, w, h, radBox, [4]float32{0.045, 0.058, 0.07, float32(0.93 * k)}, [4]float32{1, 1, 1, rim})
		fillRect(u.screen, x+1, y+4, 3, h-8, withAlpha(c, a))
		for n, l := range lines {
			drawText(u.screen, l, x+16, y+6+float64(n)*19, 14, withAlpha(colText, a), 0)
		}
		y -= 6
	}
}

// drawStatusPlate — состояние связи под слоями карты.
func (g *Game) drawStatusPlate() {
	st := g.sess.Status()
	if st == "" {
		return
	}
	u := &g.ui
	if g.sess.Lost() {
		st += " — выйдите в главное меню (Esc)"
	}
	w := textWidth(st, 15) + 60
	x := float64(g.leftEdge()+u.W)/2 - w/2
	u.plate(x, topH+56, w, 36, colBad)
	drawIcon(u.screen, icWifi, x+22, topH+74, 20, colBad)
	drawText(u.screen, st, x+42, topH+65, 15, colText, 0)
}

// ---------------------------------------------------------------------
// Подсказка по клавишам.

// drawKeysHelp — таблица клавиш поверх партии (F1); щелчок мимо окна закрывает её.
func (g *Game) drawKeysHelp() {
	u := &g.ui
	g.glassPrep(u.screen)
	fillRect(u.screen, 0, 0, float64(u.W), float64(u.H), color.RGBA{4, 6, 8, 120})
	const w, h = 860, 534
	x, y := (u.W-w)/2, (u.H-h)/2
	u.PanelT(x, y, w, h, 0.9)
	drawDisplay(u.screen, "Клавиши", float64(x+28), float64(y+20), 32, colText, 0)
	drawText(u.screen, "Всё доступно и мышью. Эта же таблица есть в настройках.", float64(x+28), float64(y+62), 13, colDim, 0)
	if u.closeButton(x+w-46, y+22) || (u.in.click && !u.in.consumed && !image.Pt(u.in.mx, u.in.my).In(image.Rect(x, y, x+w, y+h))) {
		u.in.consumed = true
		g.helpOpen = false
	}
	g.hotkeyTable(x+28, y+96, w-56, 2)
}

const chipH = 32

// chip — кнопка со значком на собственной подложке: на светлой карте обычная кнопка почти не видна.
func (u *UI) chip(x, y, w int, icon rune, label string) bool {
	u.Panel(x, y, w, chipH)
	s, dy, hit := u.btn(btnGhost, x+2, y+2, w-4, chipH-4, false, true)
	c := s.text
	if c == colDim {
		c = colText
	}
	drawIcon(u.screen, icon, float64(x+20), float64(y+chipH/2)+dy, 18, colAccent)
	drawText(u.screen, label, float64(x+36), float64(y+chipH/2)-8+dy, 13, c, 0)
	return hit
}

func chipW(label string) int { return int(textWidth(label, 13)) + 50 }

// drawHelpChips — справа внизу, когда ничего не выбрано: чек-лист и таблица клавиш.
func (g *Game) drawHelpChips() {
	u := &g.ui
	if g.tutEnabled() && g.tutOpen {
		g.drawTutorial()
		return
	}
	const label = "Клавиши (F1)"
	x, y := u.W-8-chipW(label), u.H-8-chipH
	if u.chip(x, y, chipW(label), icKeyboard, label) {
		g.helpOpen = true
	}
	if g.tutEnabled() {
		done, total := g.tutProgress()
		tl := fmt.Sprintf("Первые шаги: %d из %d", done, total)
		x -= chipW(tl) + 8
		if u.chip(x, y, chipW(tl), icListCheck, tl) {
			g.tutOpen = true
		}
		u.Tooltip(x, y, chipW(tl), chipH, "Что сделать в первые минуты. Пункты отмечаются сами.")
	}
}
