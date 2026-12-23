package ui

import (
	"fmt"
	"image"
	"math"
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
	level int // важность: 0 — обычное, 1 — внимание, 2 — тревога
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
	glass          bool // полупрозрачные панели
	fxFailed       bool
	menuCheat      bool // галочка «всё открыто» в настройке песочницы
	set            Settings
	setPath        string
	nameField      TextField // поле «Имя игрока» в настройках
	setDirty       bool      // настройки изменены и ещё не записаны на диск
	setWrote       time.Time // когда settings.json писался в последний раз
	winSeen        [2]int    // последний замеченный размер окна и тик, когда он появился
	winSeenAt      int
	effScale       float64 // масштаб интерфейса, который действует сейчас (1 = 100%)
	capped         bool    // выбранный масштаб урезан: интерфейс не помещается
	dsf            float64 // масштаб системы (DPI)
	layoutN        int
	renderScale    float64 // физических пикселей на логическую единицу интерфейса
	perf           perfStats
	menuOpen       bool               // окно меню в партии
	menuPaused     bool               // меню поставило игру на паузу (снять при закрытии)
	leftLayer      *ebiten.Image      // прозрачный слой содержимого левой панели (затухание у кромок)
	menuPage       int                // 0 — меню, 1 — настройки, 2 — подтверждение выхода, 3 — подтверждение капитуляции
	victoryHidden  bool               // окно итогов скрыто («Смотреть карту»)
	techOpen       bool               // открыто окно исследований
	techAt         map[string]float64 // где в окне исследований начинается каждая группа (прокрутка)
	scroll         map[string]float64 // цель прокрутки панелей (пикселей)
	scrollV        map[string]float64 // показанное смещение: плавно догоняет цель
	sbGrab         float64            // за какую точку ползунка прокрутки взялись
	mm             miniMap            // миникарта
	rightTop       int                // верхний край панелей справа снизу в прошлом кадре
	rightTopCur    int                // то же в текущем кадре (набирается при рисовании панелей)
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
	helpOpen       bool      // открыта таблица клавиш (F1)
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
	portField    TextField
	ipField      TextField
	disc         *netplay.Discovery // поиск лобби на экране «Подключиться»
	menuErr      string
	saves        []saveInfo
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
	frameW       int                    // размер кадра в пикселях
	frameH       int
	contLabel    string   // его подпись
	bg           menuBG   // фон меню
	nav          menuNav  // список пунктов главного меню
	ips          []string // адреса этого компьютера для лобби
	ipsTick      int
	saveSel      string // выбранное сохранение на экране загрузки
	setPage      int    // раздел настроек
	panelOff     bool   // левая панель свёрнута до полосы вкладок
	contTick     int    // тик последней проверки папки сохранений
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
		glass: !flat,
		set:   DefaultSettings(),
		dsf:   1,
		cat:   cat, m: m, dataDir: dataDir, saveDir: saveDir,
		dataHash: netplay.DataHash(dataDir),
		rend:     newMapRenderer(m),
		scroll:   map[string]float64{},
		layers:   map[string]bool{"fog": true, "ad": true, "sats": false, "logistics": false, "energy": false, "deposits": false},
	}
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
	} else {
		g.menuKeys()
	}
	return nil
}

func (g *Game) resetInput() {
	in := &g.ui.in
	in.click, in.rclick, in.dblclick, in.consumed, in.overUI = false, false, false, false, false
	in.wheel = 0
	in.enter = false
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
	g.frameW, g.frameH = screen.Bounds().Dx(), screen.Bounds().Dy()
	g.ui.W, g.ui.H = int(float64(screen.Bounds().Dx())/rs), int(float64(screen.Bounds().Dy())/rs)
	g.ui.glassK = glassTintK(g.set.GlassOpacity)
	g.ui.tipInstant = g.auto != nil
	g.fxInit()
	screen.Fill(colPanel2)
	if g.scene != sceneGame {
		g.frameDT = g.camDT(t0)
		g.drawBackdrop(screen)
		g.glassPrep(screen)
	}
	if g.scene != sceneConnect && g.disc != nil {
		g.disc.Close()
		g.disc = nil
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
		g.menuErr = "Неверный порт: нужно число от 1 до 65535"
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
	g.helpOpen = false
	g.tutInit, g.tutOpen = false, false
	g.mm = miniMap{}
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
