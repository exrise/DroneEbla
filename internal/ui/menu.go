package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"net"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/netplay"
	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/version"
)

// Меню вне партии. Слева всегда логотип и список пунктов, справа — панель выбранного экрана: между экранами
// переходят одним щелчком, без возврата назад. В главном меню справа видна карта. Клавиши: стрелки и Enter
// в списке, Esc — назад к карте, Enter на экране — его главное действие.

// menuNav — состояние списка пунктов.
type menuNav struct {
	idx  int     // пункт под фокусом клавиатуры
	keys bool    // фокус виден: последним было нажатие клавиши, а не движение мыши
	k    float64 // 0 — главное меню, 1 — открыт экран (логотип маленький)
	mx   int     // где был курсор при последнем нажатии клавиши
	my   int
	hint string // пояснение к пункту под курсором
}

type navItem struct {
	icon  rune
	label string
	hint  string
	scene int // −1 — «Продолжить», −2 — «Выход»
}

const (
	navContinue = -1
	navQuit     = -2
	navW        = 330 // ширина списка пунктов
	navRow      = 46
)

func (g *Game) navItems() []navItem {
	var out []navItem
	if g.contSave != "" {
		out = append(out, navItem{icPlayerPlay, "Продолжить", "Загрузить последнее сохранение", navContinue})
	}
	return append(out,
		navItem{icRobot, "Одиночная игра", "Партия против компьютера за любую из сторон", sceneSolo},
		navItem{icUsersGroup, "Сетевая игра", "До шести игроков, до трёх за сторону", sceneConnect},
		navItem{icAdjustments, "Песочница", "Обе стороны под вашим управлением", sceneSandbox},
		navItem{icFolderOpen, "Загрузить", "Все сохранения партий", sceneLoad},
		navItem{icSettings, "Настройки", "Экран, интерфейс, управление, имя в сети", sceneSettings},
		navItem{icDoorExit, "Выход", "Закрыть игру", navQuit},
	)
}

// navScene — какой пункт списка отвечает за экран (создание сетевой игры живёт на экране «Сетевая игра»).
func navScene(scene int) int {
	if scene == sceneHostSetup {
		return sceneConnect
	}
	return scene
}

// openScene переходит на экран меню.
func (g *Game) openScene(scene int) {
	g.scene, g.menuErr, g.delArm = scene, "", ""
	g.ipField.Focused, g.portField.Focused, g.nameField.Focused = false, false, false
	if scene == sceneLoad {
		g.refreshSaves()
	}
}

func (g *Game) navGo(it navItem) {
	switch it.scene {
	case navContinue:
		g.continueGame()
	case navQuit:
		g.quitReq = true
	default:
		g.openScene(it.scene)
	}
}

// menuKeys — клавиатура вне партии; вызывается из Update раз за тик.
func (g *Game) menuKeys() {
	enter := (inpututil.IsKeyJustPressed(ebiten.KeyEnter) && !ebiten.IsKeyPressed(ebiten.KeyAlt)) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter)
	if g.scene != sceneMenu {
		if enter {
			g.ui.in.enter = true
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyEscape) && g.scene != sceneLobby {
			g.menuEscape()
		}
		return
	}
	step := 0
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowDown):
		step = 1
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowUp):
		step = -1
	}
	if step != 0 {
		g.navStep(step)
	}
	if enter && g.nav.keys {
		if items := g.navItems(); g.nav.idx < len(items) {
			g.navGo(items[g.nav.idx])
		}
	}
}

// navStep двигает фокус по списку (по кругу); первое нажатие только показывает его.
func (g *Game) navStep(step int) {
	n := len(g.navItems())
	if g.nav.keys {
		g.nav.idx = (g.nav.idx + step + n) % n
	} else {
		g.nav.keys, g.nav.idx = true, min(g.nav.idx, n-1)
	}
	g.nav.mx, g.nav.my = g.ui.in.mx, g.ui.in.my
}

// menuEscape — Esc на экране меню: сначала снимает фокус с поля ввода или вопрос об удалении, затем возвращает в главное меню.
func (g *Game) menuEscape() {
	for _, f := range []*TextField{&g.ipField, &g.portField, &g.nameField} {
		if f.Focused {
			f.Focused = false
			return
		}
	}
	if g.delArm != "" { // передумали удалять сохранение
		g.delArm = ""
		return
	}
	g.openScene(sceneMenu)
}

// sideX — левый отступ меню.
func (g *Game) sideX() int { return max(48, min(120, g.ui.W*45/1000)) }

// drawSidebar рисует логотип и список пунктов (nav=false — только логотип: в лобби пункты недоступны).
// Возвращает y под последним элементом.
func (g *Game) drawSidebar(nav bool) int {
	u := &g.ui
	x := g.sideX()
	target := 1.0
	if g.scene == sceneMenu {
		target = 0
	}
	if g.auto != nil {
		g.nav.k = target
	}
	g.nav.k += (target - g.nav.k) * 0.18
	if math.Abs(target-g.nav.k) < 0.004 {
		g.nav.k = target
	}
	mix := func(a, b float64) float64 { return a + (b-a)*g.nav.k }
	lh := mix(math.Min(logoMaxH, float64(u.H)*0.105), 44)
	ly := mix(float64(u.H)*0.12, 64)
	g.drawLogo(float64(x), ly, lh)
	if a := 1 - 2*g.nav.k; a > 0 {
		drawText(u.screen, "Война на истощение: экономика, дроны и ПВО", float64(x+2), ly+lh+16, 16, withAlpha(colDim, uint8(255*a)), 0)
	}
	drawText(u.screen, "Версия "+version.Version, float64(x), float64(u.H-36), 12, colDim, 0)
	y := int(ly + lh + mix(66, 44))
	if !nav {
		return y
	}

	if g.nav.keys && (abs(u.in.mx-g.nav.mx) > 3 || abs(u.in.my-g.nav.my) > 3) {
		g.nav.keys = false // мышь снова главная
	}
	g.refreshContinue()
	hint := ""
	for i, it := range g.navItems() {
		h := navRow
		if it.scene == navContinue {
			h = 64
		}
		if it.scene == sceneSettings {
			y += 12
		}
		hover := u.mouseIn(x, y, navW, h)
		focus := (g.nav.keys && g.scene == sceneMenu && g.nav.idx == i) || (!g.nav.keys && hover)
		if hover && !g.nav.keys {
			g.nav.idx = i
		}
		active := it.scene >= 0 && navScene(g.scene) == it.scene
		if g.drawNavItem(it, x, y, h, focus, active) {
			g.navGo(it)
			return y
		}
		if focus {
			hint = it.hint
		}
		y += h + 2
		if it.scene == navContinue {
			y += 8
		}
	}
	if hint != "" && g.scene == sceneMenu {
		drawText(u.screen, hint, float64(x+2), float64(y+16), 14, colDim, 0)
	}
	if g.menuErr != "" && g.scene == sceneMenu {
		ey := float64(y + 44)
		for _, l := range wrap(g.menuErr, 14, 460) {
			drawText(u.screen, l, float64(x+2), ey, 14, colBad, 0)
			ey += 20
		}
	}
	return y
}

func (g *Game) drawNavItem(it navItem, x, y, h int, focus, active bool) bool {
	u := &g.ui
	fy := float64(y) + float64(h)/2
	if it.scene == navContinue {
		s, dy, hit := u.btn(btnPrimary, x, y, navW, h, false, true)
		if focus && g.nav.keys {
			u.box(float64(x-3), float64(y-3), navW+6, float64(h+6), radPanel, [4]float32{}, rgba4(colText, 0.9))
		}
		drawIcon(u.screen, it.icon, float64(x+30), fy+dy, 26, s.text)
		drawDisplay(u.screen, strings.ToUpper(it.label), float64(x+58), float64(y+9)+dy, 23, s.text, 0)
		drawText(u.screen, fitText(g.contLabel, 12, navW-70), float64(x+58), float64(y+38)+dy, 12, s.text, 0)
		return hit
	}
	tc, ic := color.RGBA{204, 211, 215, 255}, colDim
	switch {
	case active:
		u.box(float64(x), float64(y), navW, float64(h), radBox, rgba4(colAccent, 0.16), rgba4(colAccent, 0.5))
		tc, ic = colOnText, colAccent
	case focus:
		u.box(float64(x), float64(y), navW, float64(h), radBox, [4]float32{1, 1, 1, 0.1}, [4]float32{1, 1, 1, 0.16})
		tc, ic = color.RGBA{255, 255, 255, 255}, colAccent
	}
	drawIcon(u.screen, it.icon, float64(x+30), fy, 24, ic)
	drawDisplay(u.screen, strings.ToUpper(it.label), float64(x+58), fy-23*0.573, 23, tc, 0)
	return u.clicked(x, y, navW, h)
}

// menuPanel рисует боковое меню и панель экрана высотой ph; возвращает координаты содержимого и y нижнего ряда.
func (g *Game) menuPanel(title, sub string, ph int, nav bool) (x, y, w, foot int) {
	u := &g.ui
	scene := g.scene
	g.drawSidebar(nav)
	if g.scene != scene {
		scene = -1 // щёлкнули другой пункт: этот кадр дорисовывается, ввод уже забран
	}
	px := g.sideX() + navW + 48
	pw := min(1040, u.W-px-g.sideX())
	py := 64
	ph = min(ph, u.H-py-48)
	u.PanelT(px, py, pw, ph, 0.86)
	x, w = px+32, pw-64
	drawDisplay(u.screen, title, float64(x), float64(py+22), 32, colText, 0)
	y = py + 66
	if sub != "" {
		drawText(u.screen, sub, float64(x), float64(y), 14, colDim, 0)
		y += 26
	}
	return x, y + 14, w, py + ph - 68
}

// menuFoot — нижний ряд экрана: ошибка слева и главное действие справа (его же нажимает Enter).
func (g *Game) menuFoot(x, y, w int, icon rune, label string, enabled bool) bool {
	u := &g.ui
	const bw = 240
	if g.menuErr != "" {
		lines := wrap(g.menuErr, 14, float64(w-bw-50))
		if len(lines) > 2 {
			lines = lines[:2]
		}
		drawIcon(u.screen, icAlertTriangle, float64(x+10), float64(y+22), 20, colBad)
		for i, l := range lines {
			drawText(u.screen, l, float64(x+28), float64(y+22-9*len(lines)+i*19), 14, colBad, 0)
		}
	}
	return u.ActionButton(btnPrimary, x+w-bw, y, bw, 44, icon, label, enabled) || (enabled && u.in.enter)
}

func (g *Game) drawMenu() {
	g.drawSidebar(true)
	g.drawNotices()
}

// drawNotices — сообщения при запуске (обновлённые файлы, прошлый сбой) карточкой справа внизу.
func (g *Game) drawNotices() {
	if len(g.notices) == 0 || g.scene != sceneMenu {
		return
	}
	u := &g.ui
	const w = 440
	var lines []string
	for i, n := range g.notices {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, wrap(n, 13, w-40)...)
	}
	h := 52 + len(lines)*18 + 12
	x, y := u.W-w-32, u.H-h-32
	u.Panel(x, y, w, h)
	drawIcon(u.screen, icInfoCircle, float64(x+28), float64(y+27), 20, colAccent)
	drawDisplay(u.screen, "При запуске", float64(x+46), float64(y+15), 19, colText, 0)
	if u.closeButton(x+w-38, y+12) {
		g.notices = nil
		return
	}
	for i, l := range lines {
		drawText(u.screen, l, float64(x+20), float64(y+50+i*18), 13, colDim, 0)
	}
}

// ---------------------------------------------------------------------
// Выбор стороны.

// sideInfo — чем играют за сторону и что нужно для победы.
func (g *Game) sideInfo(side int) (about, goal string) {
	if side == data.RU {
		return "Больше техники, ракет и людей. По ходу войны против вас растут санкции.",
			"Удерживать одновременно: " + strings.Join(g.cat.Rules.RuVictoryCities, ", ") + "."
	}
	return "Меньше запасов на старте, зато приходят помощь партнёров и награды за задания.",
		"Освободить всю территорию, включая Крым."
}

const sideCardsH = 196

// sideCards — две карточки сторон; щелчок выбирает. Возвращает y под ними.
func (g *Game) sideCards(x, y, w int) int {
	u := &g.ui
	cw := (w - 16) / 2
	for side := 0; side < 2; side++ {
		cx := x + side*(cw+16)
		on := g.menuSide == side
		hover := u.mouseIn(cx, y, cw, sideCardsH)
		fill, rim := [4]float32{1, 1, 1, 0.04}, [4]float32{1, 1, 1, 0.13}
		switch {
		case on:
			fill, rim = rgba4(colAccent, 0.12), rgba4(colAccent, 0.9)
		case hover:
			fill, rim = [4]float32{1, 1, 1, 0.09}, [4]float32{1, 1, 1, 0.3}
		}
		u.box(float64(cx), float64(y), float64(cw), sideCardsH, radBox, fill, rim)
		auditRect(float64(cx), float64(y), float64(cw), sideCardsH)
		drawFlag(u.screen, side, float64(cx+20), float64(y+22), 42, 28)
		drawDisplay(u.screen, data.SideNames[side], float64(cx+76), float64(y+18), 30, colText, 0)
		if on {
			drawIcon(u.screen, icCheck, float64(cx+cw-28), float64(y+36), 24, colAccent)
		}
		about, goal := g.sideInfo(side)
		ty := float64(y + 68)
		for _, l := range wrap(about, 14, float64(cw-40)) {
			drawText(u.screen, l, float64(cx+20), ty, 14, colDim, 0)
			ty += 20
		}
		ty += 8
		drawText(u.screen, "Цель", float64(cx+20), ty, 12, colDim, 0)
		ty += 17
		for _, l := range wrap(goal, 14, float64(cw-40)) {
			drawText(u.screen, l, float64(cx+20), ty, 14, colText, 0)
			ty += 20
		}
		if u.clicked(cx, y, cw, sideCardsH) {
			g.menuSide = side
		}
	}
	return y + sideCardsH + 20
}

// paraMenu — абзац меню с переносом; возвращает следующий y.
func (g *Game) paraMenu(s string, x, y, w int, c color.Color) int {
	for _, l := range wrap(s, 14, float64(w)) {
		drawText(g.ui.screen, l, float64(x), float64(y), 14, c, 0)
		y += 21
	}
	return y
}

// centerText рисует абзац по центру с переносом по ширине w и возвращает следующий y.
func (g *Game) centerText(text string, cx int, y float64, w float64, size float64, c color.Color) float64 {
	for _, l := range wrap(text, size, w) {
		drawText(g.ui.screen, l, float64(cx), y, size, c, 1)
		y += size + 7
	}
	return y
}

// ---------------------------------------------------------------------
// Одиночная игра и песочница.

func (g *Game) drawSoloSetup() {
	x, y, w, foot := g.menuPanel("Одиночная игра", "Выберите сторону — за другую играет компьютер.", 470, true)
	y = g.sideCards(x, y, w)
	g.paraMenu("Противник играет по тем же правилам: видит только то, что нашла его разведка, и отдаёт те же приказы.", x, y, w, colDim)
	if g.menuFoot(x, foot, w, icPlayerPlay, "Начать", true) {
		g.startSolo(sim.New(g.cat, g.m, true), g.menuSide)
	}
}

func (g *Game) drawSandboxSetup() {
	u := &g.ui
	x, y, w, foot := g.menuPanel("Песочница", "Противник стоит на месте. Сторону можно менять прямо во время игры.", 500, true)
	y = g.sideCards(x, y, w)
	if u.Check(x, y, w, 32, "Всё открыто: технологии изучены, производство и стройка мгновенны и бесплатны", g.menuCheat) {
		g.menuCheat = !g.menuCheat
	}
	if g.menuFoot(x, foot, w, icPlayerPlay, "Начать", true) {
		sw := sim.New(g.cat, g.m, true)
		if g.menuCheat {
			sw.EnableCheat()
		}
		g.startGame(netplay.NewSandbox(sw, g.menuSide))
	}
}

// ---------------------------------------------------------------------
// Сетевая игра.

// netTabs — переключатель «Найти / Создать» в шапке экрана сетевой игры.
func (g *Game) netTabs(x, y, w int) int {
	cur := 0
	if g.scene == sceneHostSetup {
		cur = 1
	}
	if i := g.ui.Segments(x, y, 360, 34, []string{"Найти игру", "Создать игру"}, cur, nil); i >= 0 && i != cur {
		g.openScene([]int{sceneConnect, sceneHostSetup}[i])
	}
	return y + 54
}

// parsePort читает порт из поля; при ошибке заполняет menuErr.
func (g *Game) parsePort() (int, bool) {
	port, err := strconv.Atoi(strings.TrimSpace(g.portField.Text))
	if err != nil || port < 1 || port > 65535 {
		g.menuErr = "Неверный порт: нужно число от 1 до 65535"
		return 0, false
	}
	return port, true
}

func (g *Game) drawHostSetup() {
	u := &g.ui
	x, y, w, foot := g.menuPanel("Сетевая игра", "До шести игроков, до трёх за сторону. Свободные места могут занять боты.", 640, true)
	y = g.netTabs(x, y, w)
	if g.scene != sceneHostSetup {
		return
	}
	y = g.sideCards(x, y, w)
	// Слева порт, справа адреса для тех, у кого не сработал автопоиск.
	drawText(u.screen, "Порт", float64(x), float64(y), 13, colDim, 0)
	g.portField.Draw(u, x, y+22, 120, 36)
	ax := x + 160
	drawText(u.screen, "Ваши адреса — если друзья не видят игру в списке, продиктуйте адрес Radmin VPN (26.x.x.x)", float64(ax), float64(y), 13, colDim, 0)
	bx := ax
	for i, ip := range g.localIPs() {
		iw := int(textWidth(ip, 15)) + 24
		if i > 5 || bx+iw > x+w {
			break
		}
		c := colText
		if strings.HasPrefix(ip, "26.") {
			c = colAccent
		}
		u.box(float64(bx), float64(y+22), float64(iw), 36, radBox, [4]float32{1, 1, 1, 0.05}, [4]float32{1, 1, 1, 0.12})
		drawText(u.screen, ip, float64(bx+iw/2), float64(y+31), 15, c, 1)
		bx += iw + 8
	}
	if g.menuFoot(x, foot, w, icUsersGroup, "Создать лобби", true) {
		port, ok := g.parsePort()
		if !ok {
			return
		}
		h, err := netplay.NewHost(sim.New(g.cat, g.m, false), g.menuSide, port, g.dataHash)
		if err != nil {
			g.menuErr = "Не удалось открыть порт: " + err.Error()
			return
		}
		g.openLobby(h)
	}
}

func (g *Game) connectTo(addr string) {
	cl, err := netplay.Connect(addr, g.dataHash)
	if err != nil {
		g.menuErr = "Не удалось подключиться: " + err.Error()
		return
	}
	g.openLobby(cl)
}

func (g *Game) drawConnect() {
	u := &g.ui
	if g.disc == nil {
		g.disc = netplay.NewDiscovery(g.dataHash)
	}
	x, y, w, foot := g.menuPanel("Сетевая игра", "До шести игроков, до трёх за сторону. Версия игры и папка data у всех должны совпадать.", 640, true)
	y = g.netTabs(x, y, w)
	if g.scene != sceneConnect {
		return
	}
	const rowH = 56
	list := g.disc.List()
	listH := foot - 92 - y
	area := image.Rect(x, y, x+w, y+listH)
	if len(list) == 0 {
		u.box(float64(x), float64(y), float64(w), float64(listH), radBox, [4]float32{0, 0, 0, 0.18}, [4]float32{1, 1, 1, 0.08})
		title, text := "Ищем игры в сети", "Хост должен создать игру в той же локальной сети или сети Radmin VPN. Она появится здесь сама."
		if err := g.disc.Err(); err != nil {
			title, text = "Автопоиск недоступен", "Введите адрес хоста вручную. Причина: "+err.Error()
		} else {
			title += strings.Repeat(".", 1+u.in.tick/30%3)
		}
		cy := float64(y + listH/2)
		drawIcon(u.screen, icWifi, float64(x+w/2), cy-52, 34, colDim)
		drawDisplay(u.screen, title, float64(x+w/2)-displayWidth(strings.TrimRight(title, "."), 21)/2, cy-24, 21, colText, 0)
		g.centerText(text, x+w/2, cy+10, float64(w-120), 14, colDim)
	}
	for i, f := range list {
		ry := y + i*rowH
		if ry+rowH > area.Max.Y {
			break
		}
		hover := f.Compatible && u.mouseIn(x, ry, w, rowH-6)
		fill := [4]float32{1, 1, 1, 0.05}
		if hover {
			fill[3] = 0.11
		}
		u.box(float64(x), float64(ry), float64(w), rowH-6, radBox, fill, [4]float32{1, 1, 1, 0.12})
		state, sc := "Набор игроков", colGood
		switch {
		case !f.Compatible:
			state, sc = "Другая версия или данные", colBad
		case f.Started:
			state, sc = "Партия идёт", colWarn
		}
		nc := colText
		if !f.Compatible {
			nc = colOff
		}
		drawDisplay(u.screen, fitDisplay(f.Name, 20, 260), float64(x+18), float64(ry+13), 20, nc, 0)
		drawText(u.screen, f.IP, float64(x+300), float64(ry+16), 14, colDim, 0)
		drawText(u.screen, state, float64(x+450), float64(ry+16), 14, sc, 0)
		drawIcon(u.screen, icUsers, float64(x+w-190), float64(ry+25), 18, colDim)
		drawText(u.screen, fmt.Sprintf("%d/6", f.Players), float64(x+w-174), float64(ry+16), 14, colText, 0)
		if u.ActionButton(btnPlain, x+w-122, ry+8, 114, 34, 0, "Войти", f.Compatible) {
			g.connectTo(net.JoinHostPort(f.IP, strconv.Itoa(f.Port)))
			return
		}
	}
	fy := foot - 72
	drawText(u.screen, "Адрес хоста вручную — порт можно указать через двоеточие", float64(x), float64(fy), 13, colDim, 0)
	g.ipField.Draw(u, x, fy+22, 340, 38)
	if g.menuFoot(x, foot, w, 0, "Подключиться", strings.Trim(g.ipField.Text, "26. ") != "") {
		g.connectTo(strings.TrimSpace(g.ipField.Text))
	}
}

// ---------------------------------------------------------------------
// Загрузка сохранений.

func (g *Game) drawLoad() {
	u := &g.ui
	x, y, w, foot := g.menuPanel("Загрузить игру", "", u.H, true)
	bottom := foot + 44
	if len(g.saves) == 0 {
		drawIcon(u.screen, icFolderOpen, float64(x+w/2), float64(y+130), 40, colDim)
		drawDisplay(u.screen, "Сохранений пока нет", float64(x+w/2), float64(y+164), 21, colText, 1)
		g.centerText("В партии сохраняйтесь клавишей F5. Хосту игра сама пишет сохранение каждые шесть игровых часов и при выходе.", x+w/2, float64(y+198), 440, 14, colDim)
		return
	}
	// Список слева, подробности выбранного справа.
	dw := 300
	lw := w - dw - 28
	area := image.Rect(x, y, x+lw, bottom)
	const rowH = 58
	sc := int(g.scrollBegin("saves", area, 60))
	old := u.screen
	u.screen = u.sub(area.Min.X, area.Min.Y, area.Dx(), area.Dy())
	u.clip = area
	var cur *saveInfo
	for i := range g.saves {
		s := &g.saves[i]
		on := s.path == g.saveSel
		if on {
			cur = s
		}
		ry := y + i*rowH - sc
		if ry+rowH < area.Min.Y || ry > area.Max.Y {
			continue
		}
		rw := lw - 14
		fill, rim := [4]float32{1, 1, 1, 0.045}, [4]float32{1, 1, 1, 0.1}
		switch {
		case on:
			fill, rim = rgba4(colAccent, 0.14), rgba4(colAccent, 0.8)
		case u.mouseIn(x, ry, rw, rowH-6):
			fill, rim = [4]float32{1, 1, 1, 0.1}, [4]float32{1, 1, 1, 0.24}
		}
		u.box(float64(x), float64(ry), float64(rw), rowH-6, radBox, fill, rim)
		if s.ok {
			drawFlag(u.screen, s.meta.Side, float64(x+16), float64(ry+17), 27, 18)
		}
		drawDisplay(u.screen, fitDisplay(s.title(), 19, float64(rw-230)), float64(x+58), float64(ry+7), 19, colText, 0)
		drawText(u.screen, s.kind(), float64(x+58), float64(ry+30), 12, colDim, 0)
		if s.ok {
			drawText(u.screen, s.meta.Mode, float64(x+rw-16), float64(ry+9), 13, colText, 2)
			drawText(u.screen, s.meta.Saved, float64(x+rw-16), float64(ry+30), 12, colDim, 2)
		}
		if u.clicked(x, ry, rw, rowH-6) {
			if on && u.in.dblclick {
				g.loadOwnMode(s)
				break
			}
			g.selectSave(s)
		}
	}
	u.screen, u.clip = old, image.Rectangle{}
	g.scrollEnd("saves", area, float64(len(g.saves)*rowH), 0)
	if cur != nil && g.scene == sceneLoad {
		g.drawSaveDetails(cur, x+lw+28, y, dw, bottom)
	}
}

// loadOwnMode загружает сохранение в том режиме, в котором оно сделано.
func (g *Game) loadOwnMode(s *saveInfo) { g.loadSave(s.path, !(s.ok && s.meta.Mode == modeNameNet)) }

// drawSaveDetails — правая колонка экрана загрузки: описание и действия с выбранным сохранением.
func (g *Game) drawSaveDetails(s *saveInfo, x, y, w, bottom int) {
	u := &g.ui
	isNet := s.ok && s.meta.Mode == modeNameNet
	isSolo := s.ok && s.meta.Mode == modeNameSolo
	drawDisplay(u.screen, fitDisplay(s.title(), 24, float64(w)), float64(x), float64(y), 24, colText, 0)
	y += 42
	row := func(k, v string) {
		drawText(u.screen, k, float64(x), float64(y), 14, colDim, 0)
		drawText(u.screen, v, float64(x+w), float64(y), 14, colText, 2)
		y += 24
	}
	if s.ok {
		row("Режим", s.meta.Mode)
		row("Сторона", data.SideNames[min(max(s.meta.Side, 0), 1)])
		row("Сохранено", s.meta.Saved)
		row("Как сделано", s.kind())
		if s.meta.Version != "" && s.meta.Version != version.Version {
			row("Версия игры", s.meta.Version)
		}
	} else {
		y = g.paraMenu("К этому файлу нет описания: режим и сторона неизвестны.", x, y, w, colDim)
	}
	y += 8
	if !isSolo {
		drawText(u.screen, "Ваша сторона", float64(x), float64(y), 13, colDim, 0)
		if i := u.Segments(x, y+22, w, 34, data.SideNames[:], g.menuSide, nil); i >= 0 {
			g.menuSide = i
		}
		y += 72
	}
	label := "Продолжить"
	if isNet {
		label = "Создать лобби"
	}
	if u.ActionButton(btnPrimary, x, y, w, 46, icPlayerPlay, label, true) || u.in.enter {
		g.loadOwnMode(s)
		return
	}
	y += 56
	// Второй путь: сетевую партию можно открыть без сети, остальные — предложить друзьям.
	if isNet {
		if u.ActionButton(btnPlain, x, y, w, 38, 0, "Открыть без сети", true) {
			g.loadSave(s.path, true)
			return
		}
		y += 46
	} else {
		if u.ActionButton(btnPlain, x, y, w, 38, 0, "Открыть как сетевую игру", true) {
			g.loadSave(s.path, false)
			return
		}
		y += 46
	}
	drawText(u.screen, "Порт сетевой игры", float64(x), float64(y+8), 13, colDim, 0)
	g.portField.Draw(u, x+w-90, y, 90, 34)
	y += 48
	if g.menuErr != "" {
		g.paraMenu(g.menuErr, x, y, w, colBad)
	}
	// Удаление — внизу, отдельно от загрузки, с подтверждением на том же месте.
	by := bottom - 36
	if g.delArm != s.path {
		if u.ActionButton(btnGhost, x, by, w, 36, icTrash, "Удалить сохранение", true) {
			g.delArm = s.path
		}
		return
	}
	drawText(u.screen, "Удалить без возможности вернуть?", float64(x), float64(by-24), 13, colText, 0)
	if u.ActionButton(btnDanger, x, by, w/2-4, 36, 0, "Удалить", true) {
		deleteSave(s.path)
		g.delArm, g.contInit = "", false
		g.refreshSaves()
		return
	}
	if u.ActionButton(btnPlain, x+w/2+4, by, w-w/2-4, 36, 0, "Оставить", true) {
		g.delArm = ""
	}
}
