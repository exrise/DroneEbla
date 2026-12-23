package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/exrise/droneebla/internal/crash"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/netplay"
	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/version"
	"github.com/exrise/droneebla/internal/world"
)

// Сцены.
const (
	sceneMenu = iota
	sceneHostSetup
	sceneConnect
	sceneSandbox
	sceneSolo
	sceneLoad
	sceneLobby
	sceneSettings
	sceneGame
)

// Режимы карты.
const (
	modeNone = iota
	modeBuild
	modeFort
	modeStrike
	modeMain
	modePlace    // расстановка резерва перед стартом
	modePalantir // планирование удара через «Палантир»
	modeMark     // метка на карте для союзников
)

// Selection — выбранный объект.
type Selection struct {
	Kind string // building, unit, contact, city
	ID   uint32
	Idx  int
}

type toast struct {
	text  string
	at    time.Time
	count int // сколько раз подряд пришло одно и то же сообщение
	has   bool
	x, y  float64 // где произошло событие (км); клик по сообщению переносит туда камеру
}

// Game — ebiten.Game.
type Game struct {
	ui       UI
	scene    int
	cat      *data.Catalog
	m        *world.MapData
	dataDir  string
	saveDir  string
	dataHash string

	sess           netplay.Session
	view           *sim.View
	rend           *MapRenderer
	cam            Camera
	camMo          camMotion   // куда едет камера (плавный зум, перелёт, инерция)
	camT           time.Time   // момент прошлого кадра для плавной камеры
	frameDT        float64     // секунд с прошлого кадра игры, не больше 0,05
	dragTr         dragTracker // скорость перетаскивания карты (инерция)
	tab            int
	glass          bool // стиль «жидкое стекло»
	fxFailed       bool
	menuCheat      bool // галочка «всё открыто» в настройке песочницы
	set            Settings
	setPath        string
	conn           *connAttempt // идущее подключение к хосту (nil — нет)
	nameField      TextField    // поле «Имя игрока» в настройках
	setDirty       bool         // настройки изменены и ещё не записаны на диск
	setWrote       time.Time    // когда settings.json писался в последний раз
	winSeen        [2]int       // последний замеченный размер окна и тик, когда он появился
	winSeenAt      int
	effScale       float64 // масштаб интерфейса, который действует сейчас (1 = 100%)
	capped         bool    // выбранный масштаб урезан: интерфейс не помещается
	dsf            float64 // масштаб системы (DPI)
	layoutN        int
	renderScale    float64 // физических пикселей на логическую единицу интерфейса
	perf           perfStats
	menuOpen       bool                 // окно меню в партии
	menuPaused     bool                 // меню поставило игру на паузу (снять при закрытии)
	leftLayer      *ebiten.Image        // прозрачный слой содержимого левой панели (затухание у кромок)
	menuPage       int                  // 0 — меню, 1 — настройки, 2 — подтверждение выхода, 3 — подтверждение капитуляции
	victoryHidden  bool                 // окно итогов скрыто («Смотреть карту»)
	techOpen       bool                 // открыто окно исследований
	scroll         map[string]float64   // цель прокрутки панелей (пикселей)
	scrollV        map[string]float64   // показанное смещение: плавно догоняет цель
	sbGrab         float64              // за какую точку ползунка прокрутки взялись
	frameBottom    int                  // нижний край панели меню (логические единицы)
	mm             miniMap              // миникарта
	marks          map[uint64]time.Time // когда впервые показана метка союзника
	snd            *soundPlayer         // nil, пока устройство не открывали
	cues           soundCues
	rightTop       int // верхний край панелей справа снизу в прошлом кадре
	rightTopCur    int // то же в текущем кадре (набирается при рисовании панелей)
	sel            Selection
	mode           int
	buildType      string
	placeType      string
	strike         strikePlan
	pal            palState // планирование удара через «Палантир»
	layers         map[string]bool
	toasts         []toast
	evSeen         uint64
	infoUsed       int       // высота содержимого карточки выбранного объекта в прошлом кадре
	infoKey        string    // что выбрано (при смене высота пересчитывается)
	helpStart      time.Time // когда началась партия (плашка клавиш сворачивается через 90 с)
	helpPinned     bool      // игрок сам переключил плашку: автосворачивание отключено
	helpOpen       bool
	tutOpen        bool      // чек-лист «Первые шаги» раскрыт (иначе кнопка)
	tutInit        bool      // вид слота справа внизу выбран для этой партии
	tutPulseTab    int       // вкладка, у которой пульсирует точка после клика по пункту чек-листа
	tutPulseUntil  time.Time // до какого момента
	evInit         bool
	dragging       bool
	dragX, dragY   int
	dragCX, dragCY float64
	fortPainted    map[int]bool

	// меню
	menuSide     int
	menuLevel    string // выбранная сложность ИИ
	portField    TextField
	ipField      TextField
	disc         *netplay.Discovery // поиск лобби на экране «Подключиться»
	menuErr      string
	saves        []string
	lastW, lastH int
	auto         *autoShot
	notices      []string
	cycleSeen    map[string]map[uint32]bool
	autoNext     float64 // игровое время следующего автосохранения (0 — не задано)
	autoN        int
	autoBusy     atomic.Bool            // фоновое автосохранение ещё пишется
	autoErr      atomic.Pointer[string] // ошибка автосохранения, ещё не показанная игроку
	quitReq      bool                   // игрок нажал «Выход»: завершить игру в ближайшем Update
	contSave     string                 // новейшее сохранение для кнопки «Продолжить» (пусто — нет)
	contLabel    string                 // его подпись
	contTick     int                    // тик последней проверки папки сохранений
	contInit     bool
	delArm       string          // сохранение, у которого нажато «Удалить» (ждёт подтверждения)
	multi        map[uint32]bool // групповое выделение юнитов (два и больше)
	rect         *selRect        // рамка выделения, пока зажата кнопка
	voice        voiceNote       // голосовой дебаг-комментарий (F8)
	shotFx       shotFx          // анимация перехватчиков ПВО
	smooth       smoother        // плавное движение юнитов и боеприпасов между представлениями
	labels       []image.Rectangle
	groups       [9][]Selection // контрольные группы (клавиши 1…9)
}

type strikePlan struct {
	Source   uint32
	Munition string
	Count    int
	Pts      []sim.Pt
	Delay    float64
}

// New создаёт игру.
func New(cat *data.Catalog, m *world.MapData, dataDir, saveDir string) *Game {
	netplay.LogDir = filepath.Join(filepath.Dir(dataDir), "logs")
	netplay.EmergencyDir = saveDir
	flat := os.Getenv("DRONEEBLA_FLAT") != "" // отладка: плоский стиль без шейдеров
	g := &Game{
		glass:     !flat,
		set:       DefaultSettings(),
		dsf:       1,
		menuLevel: "normal",
		cat:       cat, m: m, dataDir: dataDir, saveDir: saveDir,
		dataHash: netplay.DataHash(dataDir),
		rend:     newMapRenderer(m),
		scroll:   map[string]float64{},
		layers:   map[string]bool{"fog": true, "ad": true, "sats": false, "logistics": false, "energy": false, "deposits": false},
	}
	g.ui.onClick = func() { g.sound(sndClick) }
	g.initAutoShot()
	g.portField.Text = strconv.Itoa(netplay.DefaultPort)
	g.portField.Max = 5
	g.portField.Allowed = func(r rune) bool { return r >= '0' && r <= '9' }
	g.ipField.Text = "26."
	g.ipField.Max = 40
	g.ipField.Allowed = func(r rune) bool { return r != ' ' }
	return g
}

// Notice — сообщение для главного меню.
func (g *Game) Notice(s string) { g.notices = append(g.notices, s) }

// Layout — размер кадра равен размеру окна в физических пикселях: интерфейс рисуется сразу в родном
// разрешении (на 4K остаётся чётким), а масштаб `rs` (авто или выбранный игроком) применяется при отрисовке.
func (g *Game) Layout(w, h int) (int, int) {
	fw, fh := g.LayoutF(float64(w), float64(h))
	return int(math.Ceil(fw)), int(math.Ceil(fh))
}

// LayoutF — то же с дробным размером (масштаб системы бывает 125% и 150%).
func (g *Game) LayoutF(w, h float64) (float64, float64) {
	if g.layoutN%30 == 0 {
		g.dsf = 1
		if m := ebiten.Monitor(); m != nil {
			g.dsf = math.Max(1, m.DeviceScaleFactor())
		}
	}
	g.layoutN++
	s := layoutScale(w, h, g.dsf, g.set.Scale)
	g.effScale = s / g.dsf
	g.capped = g.set.Scale > 0 && s < g.set.Scale*g.dsf-1e-9
	pw, ph := w*g.dsf, h*g.dsf
	q := renderQuality(pw, ph, g.set.Quality)
	g.renderScale = s * q
	rs = s * q
	return pw * q, ph * q
}

// uiScale — масштаб интерфейса: образец — окно 1440×810; шаг 0.25, чтобы картинка оставалась чёткой.
func uiScale(w, h int) float64 {
	s := math.Min(float64(w)/1440, float64(h)/810)
	s = math.Floor(s*4) / 4
	return math.Max(0.85, math.Min(2.5, s))
}

// fatal — неисправимая ошибка интерфейса: отчёт, аварийное сохранение партии хоста, окно с сообщением, выход.
func (g *Game) fatal(where string, r any) {
	crash.Fatal(where, r, g.emergencySave)
}

// Update — сбор ввода (паника превращается в отчёт и аварийное сохранение, а не в молчаливое закрытие).
func (g *Game) Update() error {
	defer func() {
		if r := recover(); r != nil {
			g.fatal("Update", r)
		}
	}()
	return g.update()
}

func (g *Game) update() error {
	if g.quitReq || ebiten.IsWindowBeingClosed() {
		g.quit()
		return ebiten.Termination
	}
	g.flushSettings(false)
	if g.snd == nil { // в первом кадре, а не в New: тестам и разбору настроек устройство не нужно
		g.snd = newSoundPlayer()
	}
	t0 := time.Now()
	defer func() { g.perf.updMs = ema(g.perf.updMs, float64(time.Since(t0).Microseconds())/1000) }()
	in := &g.ui.in
	in.tick++
	if crash.TestPanic && in.tick == 120 {
		panic("намеренный сбой (DRONEEBLA_CRASHTEST)")
	}
	cx, cy := ebiten.CursorPosition() // в физических пикселях кадра
	in.mx, in.my = int(float64(cx)/rs), int(float64(cy)/rs)
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		in.click = true
		if in.tick-in.lastClickT < 18 {
			in.dblclick = true
		}
		in.lastClickT = in.tick
	}
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) {
		in.rclick = true
	}
	in.down = ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	in.rdown = ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight)
	in.mdown = ebiten.IsMouseButtonPressed(ebiten.MouseButtonMiddle)
	_, wy := ebiten.Wheel()
	in.wheel += wy
	in.collectTextInput()
	g.settingsKeys()
	g.perfKey()
	g.watchWindow()
	g.glassKey()
	if g.scene == sceneGame {
		g.gameKeys()
	}
	return nil
}

func (g *Game) resetInput() {
	in := &g.ui.in
	in.click, in.rclick, in.dblclick, in.consumed, in.overUI = false, false, false, false, false
	in.wheel = 0
	in.chars, in.backspace, in.pasteReq = in.chars[:0], 0, false
}

// Draw — отрисовка и обработка интерфейса (непосредственный режим); паника обрабатывается, как в Update.
func (g *Game) Draw(screen *ebiten.Image) {
	defer func() {
		if r := recover(); r != nil {
			g.fatal("Draw", r)
		}
	}()
	g.draw(screen)
}

func (g *Game) draw(screen *ebiten.Image) {
	callStats = struct{ rect, stroke, line, circle, disc, text, glyphs, tri int }{}
	auditCont = image.Rectangle{}
	t0 := time.Now()
	defer func() { g.perf.drawMs = ema(g.perf.drawMs, float64(time.Since(t0).Microseconds())/1000) }()
	g.ui.screen = screen
	g.ui.W, g.ui.H = int(float64(screen.Bounds().Dx())/rs), int(float64(screen.Bounds().Dy())/rs)
	g.ui.glassK = glassTintK(g.set.GlassOpacity)
	g.ui.tipInstant = g.auto != nil
	g.fxInit()
	screen.Fill(colPanel2)
	if g.scene != sceneGame {
		g.drawBackdrop(screen)
		g.glassPrep(screen)
	}
	if g.scene != sceneConnect && g.disc != nil {
		g.disc.Close()
		g.disc = nil
	}
	if g.scene != sceneConnect {
		g.cancelConnect()
	}
	switch g.scene {
	case sceneMenu:
		g.drawMenu()
	case sceneHostSetup:
		g.drawHostSetup()
	case sceneConnect:
		g.drawConnect()
	case sceneSandbox:
		g.drawSandboxSetup()
	case sceneSolo:
		g.drawSoloSetup()
	case sceneLoad:
		g.drawLoad()
	case sceneLobby:
		g.drawLobby()
	case sceneSettings:
		g.drawSettings()
	case sceneGame:
		g.drawGame()
	}
	g.ui.drawTooltip()
	g.drawPerf()
	g.drawVoiceIndicator()
	g.voiceShot(screen)
	g.resetInput()
	if g.auto != nil {
		g.autoShotStep(screen)
	}
}

func (g *Game) toast(s string) { g.toastAt(s, false, 0, 0) }

// toastAt — сообщение с местом события: по клику камера летит туда.
func (g *Game) toastAt(s string, has bool, x, y float64) {
	now := time.Now()
	// Одинаковые сообщения подряд склеиваются в одно со счётчиком.
	for i := range g.toasts {
		t := &g.toasts[i]
		if t.text == s && now.Sub(t.at) < toastLife*time.Second {
			t.count++
			t.at = now
			if has {
				t.has, t.x, t.y = true, x, y
			}
			return
		}
	}
	g.toasts = append(g.toasts, toast{text: s, at: now, count: 1, has: has, x: x, y: y})
	if len(g.toasts) > 8 {
		g.toasts = g.toasts[len(g.toasts)-8:]
	}
}

// Всплывающие сообщения: сколько секунд живут и сколько показывается одновременно.
const (
	toastLife = 7
	toastMax  = 4
)

// ---------------------------------------------------------------------
// Меню.

func (g *Game) menuFrame(title string) (int, int) {
	u := &g.ui
	cx := u.W / 2
	g.drawLogo(float64(cx), 34)
	drawText(u.screen, "Война на истощение: экономика, дроны и ПВО", float64(cx), 104, 17, colDim, 1)
	ph := map[int]int{sceneMenu: 640, sceneHostSetup: 440, sceneConnect: 560, sceneSandbox: 400, sceneSolo: 370, sceneLoad: 640, sceneLobby: 520, sceneSettings: 770}[g.scene]
	if ph == 0 || ph > u.H-150-24 {
		ph = u.H - 150 - 24
	}
	pw := 700
	if pw > u.W-40 {
		pw = u.W - 40
	}
	u.Panel(cx-pw/2, 144, pw, ph)
	g.frameBottom = 144 + ph
	drawBold(u.screen, title, float64(cx), 164, 22, colText, 1)
	drawText(u.screen, "версия "+version.Version, float64(u.W-14), float64(u.H-24), 12, colDim, 2)
	return cx, 214
}

// menuW — ширина содержимого меню.
const menuW = 560

// centerText рисует абзац по центру с переносом по ширине w и возвращает следующий y.
func (g *Game) centerText(text string, cx int, y float64, w float64, size float64, c color.Color) float64 {
	for _, l := range wrap(text, size, w) {
		drawText(g.ui.screen, l, float64(cx), y, size, c, 1)
		y += size + 7
	}
	return y
}

// menuButtons — пара кнопок «Назад» и основное действие в ряд.
func (g *Game) menuButtons(cx, y int, ok string) (back, act bool) {
	u := &g.ui
	back = u.Button(cx-200-8, y, 200, 42, "Назад")
	act = u.Button(cx+8, y, 200, 42, ok)
	return
}

func (g *Game) menuError(cx, y int) {
	if g.menuErr != "" {
		g.centerText(g.menuErr, cx, float64(y), menuW, 15, colBad)
	}
}

func (g *Game) drawMenu() {
	u := &g.ui
	cx, y := g.menuFrame("Главное меню")
	bw := menuW - 160
	g.refreshContinue()
	if g.contSave != "" {
		if u.Button(cx-bw/2, y, bw, 42, "Продолжить") {
			g.continueGame()
		}
		u.Tooltip(cx-bw/2, y, bw, 42, g.contLabel)
		y += 50
	}
	items := []struct {
		label string
		scene int
	}{
		{"Создать сетевую игру (хост)", sceneHostSetup},
		{"Подключиться к игре", sceneConnect},
		{"Одиночная игра (против ИИ)", sceneSolo},
		{"Песочница (оба игрока вручную)", sceneSandbox},
		{"Загрузить сохранение", sceneLoad},
		{"Настройки (экран, масштаб)", sceneSettings},
	}
	for _, it := range items {
		if u.Button(cx-bw/2, y, bw, 42, it.label) {
			g.scene, g.menuErr = it.scene, ""
			if it.scene == sceneLoad {
				g.saves = g.listSaves()
			}
		}
		y += 50
	}
	if u.Button(cx-bw/2, y, bw, 42, "Выход") {
		g.quitReq = true
	}
	y += 52
	if g.menuErr != "" {
		y = int(g.centerText(g.menuErr, cx, float64(y), menuW, 15, colBad)) + 4
	} else {
		y += 6
	}
	fy := float64(y)
	fy = g.centerText("Сетевая игра до 6 игроков (до 3 за сторону) через Radmin VPN: хост создаёт игру, остальные видят его лобби в списке (при необходимости можно ввести IP из Radmin, 26.x.x.x) и выбирают сторону.", cx, fy, menuW, 13, colDim)
	if fy > float64(u.H-90) {
		return
	}
	fy = g.centerText("Игровые цифры лежат в папке data рядом с игрой — их можно править без пересборки (у всех игроков файлы должны совпадать).", cx, fy+4, menuW, 13, colDim)
	for _, n := range g.notices {
		fy = g.centerText(n, cx, fy+4, menuW, 13, colWarn)
	}
}

// sidePicker — «Ваша сторона» и две кнопки в одной строке по центру.
func (g *Game) sidePicker(cx, y int) { g.sidePickerLabel(cx, y, "Ваша сторона:") }

func (g *Game) sidePickerLabel(cx, y int, label string) {
	u := &g.ui
	drawText(u.screen, label, float64(cx-menuW/2+20), float64(y+9), 16, colText, 0)
	if u.ButtonState(cx-30, y, 130, 36, "Россия", g.menuSide == data.RU, true) {
		g.menuSide = data.RU
	}
	if u.ButtonState(cx+110, y, 130, 36, "Украина", g.menuSide == data.UA, true) {
		g.menuSide = data.UA
	}
}

func (g *Game) drawHostSetup() {
	u := &g.ui
	cx, y := g.menuFrame("Создание сетевой игры")
	g.sidePicker(cx, y)
	y += 56
	drawText(u.screen, "Порт:", float64(cx-menuW/2+20), float64(y+9), 16, colText, 0)
	g.portField.Draw(u, cx-30, y, 130, 36)
	y += 60
	fy := g.centerText("Ваши IP-адреса: сообщите игрокам адрес Radmin VPN (обычно 26.x.x.x).", cx, float64(y), menuW, 13, colDim) + 4
	for i, ip := range netplay.LocalIPs() {
		if i > 5 {
			break
		}
		drawText(u.screen, ip, float64(cx), fy, 17, colAccent, 1)
		fy += 24
	}
	by := int(fy) + 22
	back, act := g.menuButtons(cx, by, "Создать")
	if back {
		g.scene = sceneMenu
	}
	if act {
		port, err := strconv.Atoi(strings.TrimSpace(g.portField.Text))
		if err != nil {
			g.menuErr = "Неверный порт"
		} else {
			w := sim.New(g.cat, g.m, false)
			h, err := netplay.NewHost(w, g.menuSide, port, g.dataHash)
			if err != nil {
				g.menuErr = "Не удалось открыть порт: " + err.Error()
			} else {
				g.openLobby(h)
			}
		}
	}
	g.menuError(cx, by+60)
}

// connAttempt — подключение к хосту в фоне: набор номера и рукопожатие длятся до двух десятков секунд,
// и окно всё это время должно отвечать.
type connAttempt struct {
	addr string
	done chan connResult
}

type connResult struct {
	cl  *netplay.Client
	err error
}

func (g *Game) startConnect(addr string) {
	g.menuErr = ""
	a := &connAttempt{addr: addr, done: make(chan connResult, 1)}
	g.conn = a
	hash := g.dataHash
	go func() {
		defer crash.Guard("ui.connect")
		cl, err := netplay.Connect(addr, hash)
		a.done <- connResult{cl, err}
	}()
}

// cancelConnect бросает идущее подключение: если оно всё же удастся, соединение сразу закрывается.
func (g *Game) cancelConnect() {
	a := g.conn
	if a == nil {
		return
	}
	g.conn = nil
	go func() {
		defer crash.Guard("ui.connect.cancel")
		if r := <-a.done; r.err == nil {
			r.cl.Close()
		}
	}()
}

// drawConnecting рисует ожидание подключения и забирает его итог.
func (g *Game) drawConnecting() {
	a := g.conn
	cx, y := g.menuFrame("Подключение к игре")
	ty := g.centerText("Подключаемся к "+a.addr+"…", cx, float64(y), menuW, 14, colText)
	if g.ui.Button(cx-menuW/2+20, int(ty)+20, menuW-40, 36, "Отмена") {
		g.cancelConnect()
		return
	}
	select {
	case r := <-a.done:
		g.conn = nil
		if r.err != nil {
			g.menuErr = "Ошибка: " + r.err.Error()
		} else {
			g.openLobby(r.cl)
		}
	default:
	}
}

func (g *Game) drawConnect() {
	if g.conn != nil {
		g.drawConnecting()
		return
	}
	u := &g.ui
	if g.disc == nil {
		g.disc = netplay.NewDiscovery(g.dataHash)
	}
	cx, y := g.menuFrame("Подключение к игре")
	y0 := g.centerText("Игры в вашей сети и в Radmin VPN находятся сами — выберите лобби.", cx, float64(y), menuW, 14, colDim)
	list := g.disc.List()
	ly := int(y0) + 8
	if len(list) == 0 {
		msg := "Ищем игры… Хост должен создать сетевую игру в той же сети."
		if err := g.disc.Err(); err != nil {
			msg = "Автопоиск недоступен (" + err.Error() + "). Введите IP вручную."
		}
		drawText(u.screen, msg, float64(cx), float64(ly+8), 14, colDim, 1)
		ly += 36
	}
	for i, f := range list {
		if i >= 5 {
			break
		}
		lbl := fmt.Sprintf("%s — %s — игроков: %d/6", f.Name, f.IP, f.Players)
		ok := f.Compatible
		if !ok {
			lbl += " (другая версия или данные)"
		} else if f.Started {
			lbl += " (идёт партия)"
		}
		if u.ButtonState(cx-menuW/2+20, ly, menuW-40, 34, lbl, false, ok) {
			g.startConnect(net.JoinHostPort(f.IP, strconv.Itoa(f.Port)))
		}
		ly += 40
	}
	ly += 6
	drawText(u.screen, "Или введите IP хоста вручную (порт можно указать через двоеточие):", float64(cx), float64(ly), 13, colDim, 1)
	g.ipField.Draw(u, cx-170, ly+22, 340, 38)
	by := ly + 22 + 38 + 26
	back, act := g.menuButtons(cx, by, "Подключиться")
	if back {
		g.scene = sceneMenu
	}
	if act {
		g.startConnect(strings.TrimSpace(g.ipField.Text))
	}
	g.menuError(cx, by+60)
}

func (g *Game) drawSandboxSetup() {
	u := &g.ui
	cx, y := g.menuFrame("Песочница")
	g.sidePicker(cx, y)
	y += 62
	ty := g.centerText("Противник не управляется. Сторону можно переключать во время игры кнопкой в верхней панели.", cx, float64(y), menuW, 14, colDim)
	mark := "[ ]"
	if g.menuCheat {
		mark = "[x]"
	}
	if u.ButtonState(cx-menuW/2+20, int(ty)+10, menuW-40, 36, mark+" Всё открыто: всё изучено, производство и стройка мгновенно и бесплатно", g.menuCheat, true) {
		g.menuCheat = !g.menuCheat
	}
	by := int(ty) + 80
	back, act := g.menuButtons(cx, by, "Начать")
	if back {
		g.scene = sceneMenu
	}
	if act {
		w := sim.New(g.cat, g.m, true)
		if g.menuCheat {
			w.EnableCheat()
		}
		g.startGame(netplay.NewSandbox(w, g.menuSide))
	}
}

func (g *Game) drawSoloSetup() {
	cx, y := g.menuFrame("Одиночная игра")
	g.sidePicker(cx, y)
	ty := float64(y + 66)
	ty = g.centerText("Противоположной стороной управляет компьютер.", cx, ty, menuW, 14, colText)
	ty = g.centerText("ИИ играет по тем же правилам: видит только то, что видит его разведка, и отдаёт те же приказы. Его настройки — файл ai.json в папке data рядом с игрой.", cx, ty+4, menuW, 13, colDim)
	levels := g.cat.AI.Levels
	hint := ""
	if len(levels) > 0 {
		bw := (menuW - 40 - 8*(len(levels)-1)) / len(levels)
		for i, l := range levels {
			on := g.menuLevel == l.ID
			if g.ui.ButtonState(cx-menuW/2+20+i*(bw+8), int(ty)+10, bw, 32, l.Name, on, true) {
				g.menuLevel = l.ID
			}
			if on {
				hint = l.Hint
			}
		}
		ty = g.centerText(hint, cx, ty+52, menuW, 13, colDim)
	}
	by := int(ty) + 24
	back, act := g.menuButtons(cx, by, "Начать")
	if back {
		g.scene = sceneMenu
	}
	if act {
		w := sim.New(g.cat, g.m, true)
		w.AILevel = g.menuLevel
		g.startSolo(w, g.menuSide)
	}
}

// startSolo запускает одиночную игру.
func (g *Game) startSolo(w *sim.World, human int) {
	h := netplay.NewSolo(w, human)
	g.startGame(h)
}

// listSaves — файлы сохранений, новейшие первыми (время файла читается один раз на файл).
func (g *Game) listSaves() []string {
	files, _ := filepath.Glob(filepath.Join(g.saveDir, "*.sav"))
	mod := make(map[string]time.Time, len(files))
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			mod[f] = st.ModTime()
		}
	}
	sort.Slice(files, func(a, b int) bool {
		ma, mb := mod[files[a]], mod[files[b]]
		if !ma.Equal(mb) {
			return ma.After(mb)
		}
		return files[a] > files[b]
	})
	return files
}

func (g *Game) drawLoad() {
	u := &g.ui
	cx, y := g.menuFrame("Загрузка сохранения")
	g.sidePickerLabel(cx, y, "Сторона по сети:")
	y += 52
	drawText(u.screen, "Порт:", float64(cx-menuW/2+20), float64(y+9), 16, colText, 0)
	g.portField.Draw(u, cx-30, y, 130, 36)
	ly := y + 54
	if len(g.saves) == 0 {
		g.centerText("Сохранений нет (папка saves рядом с игрой)", cx, float64(ly), menuW, 14, colDim)
	}
	// Список прокручивается; «Назад» и ошибка всегда внизу панели.
	by := g.frameBottom - 90
	area := image.Rect(cx-menuW/2, ly, cx+menuW/2+12, max(ly+38, by-12))
	sc := int(g.scrollBegin("saves", area, 38))
	old := u.screen
	u.screen = u.sub(area.Min.X, area.Min.Y, area.Dx(), area.Dy())
	u.clip = area
	saves := g.saves // удаление или загрузка заменяют список
	for i, f := range saves {
		ry := ly + i*38 - sc
		if ry+32 < area.Min.Y || ry > area.Max.Y {
			continue
		}
		if u.Button(cx-menuW/2+10, ry, menuW-170, 32, fitText(saveLabel(f), 14, float64(menuW-190))) {
			g.openSave(f)
		}
		u.Tooltip(cx-menuW/2+10, ry, menuW-170, 32, "Открыть в том режиме, в котором партия сохранена.")
		if u.Button(cx+menuW/2-150, ry, 100, 32, "По сети") {
			g.loadSave(f, false)
		}
		u.Tooltip(cx+menuW/2-150, ry, 100, 32, "Открыть как сетевую игру: стороной и портом, выбранными сверху.")
		del := "×"
		if g.delArm == f {
			del = "?"
		}
		if u.ButtonState(cx+menuW/2-44, ry, 34, 32, del, g.delArm == f, true) {
			if g.delArm == f {
				deleteSave(f)
				g.delArm = ""
				g.saves = g.listSaves()
			} else {
				g.delArm = f
			}
		}
		u.Tooltip(cx+menuW/2-44, ry, 34, 32, "Удалить сохранение (нажмите ещё раз, чтобы подтвердить)")
	}
	u.screen = old
	u.clip = image.Rectangle{}
	g.scrollEnd("saves", area, float64(len(g.saves)*38), 0)
	if u.Button(cx-100, by, 200, 42, "Назад") {
		g.scene = sceneMenu
	}
	g.menuError(cx, by+54)
}

func (g *Game) loadSave(path string, sandbox bool) {
	w, err := sim.Load(path, g.cat, g.m)
	if err != nil {
		g.menuErr = "Не удалось загрузить: " + err.Error()
		return
	}
	if sandbox && w.Solo {
		g.startSolo(w, w.Human)
		return
	}
	w.Sandbox, w.Solo = sandbox, false
	if sandbox {
		g.startGame(netplay.NewSandbox(w, g.menuSide))
		return
	}
	port, err := strconv.Atoi(strings.TrimSpace(g.portField.Text))
	if err != nil {
		g.menuErr = "Неверный порт"
		return
	}
	h, err := netplay.NewHost(w, g.menuSide, port, g.dataHash)
	if err != nil {
		g.menuErr = "Не удалось открыть порт: " + err.Error()
		return
	}
	g.openLobby(h)
}

func (g *Game) startGame(s netplay.Session) {
	netplay.WhisperURL = g.set.WhisperURL
	g.sess = s
	g.scene = sceneGame
	g.view = nil
	g.sel = Selection{}
	g.mode = modeNone
	g.evSeen, g.evInit = 0, false
	g.autoNext, g.delArm = 0, ""
	g.helpStart, g.helpPinned, g.helpOpen = time.Now(), false, true
	g.tutInit, g.tutOpen = false, false
	g.mm = miniMap{}
	g.marks = nil
	g.cues = soundCues{}
	g.victoryHidden = false
	g.menuErr = ""
	// Камера на центр карты.
	x, y := g.m.Project(32.5, 48.8)
	g.cam = Camera{CX: x, CY: y, Z: 0.8}
}

// QuickSave — сохранение (только хост).
func (g *Game) quickSave() {
	if g.sess == nil || !g.sess.IsHost() {
		g.toast("Сохранять может только хост")
		return
	}
	os.MkdirAll(g.saveDir, 0o755)
	name := fmt.Sprintf("%s.sav", time.Now().Format("2006-01-02_15-04-05"))
	p := filepath.Join(g.saveDir, name)
	if err := g.sess.Save(p); err != nil {
		g.toast("Ошибка сохранения: " + err.Error())
	} else {
		if v := g.view; v != nil {
			writeMeta(p, saveMeta{Mode: g.modeName(v), Side: v.Side, Time: v.Time, Saved: time.Now().Format("02.01 15:04")})
		}
		g.toast("Сохранено: " + name)
		g.tutNote(tutSave, false)
	}
}
