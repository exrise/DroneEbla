package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/exrise/droneebla/internal/fsutil"
	"github.com/exrise/droneebla/internal/netplay"
)

// Settings — настройки экрана; лежат в settings.json рядом с игрой.
type Settings struct {
	WinW         int     `json:"win_w"`
	WinH         int     `json:"win_h"`
	Fullscreen   bool    `json:"fullscreen"`
	Scale        float64 `json:"scale"`         // масштаб интерфейса; 0 — автоматически по размеру окна
	Quality      float64 `json:"quality"`       // качество отрисовки (доля физического разрешения); 0 — авто
	GlassOpacity float64 `json:"glass_opacity"` // прозрачность стекла: 0 — почти прозрачное, 1 — плотное; 0,5 — по умолчанию
	Glass        bool    `json:"glass"`
	// Голосовые дебаг-комментарии (F8): адрес сервера whisper.cpp на машине хоста и предел длины записи, секунд.
	WhisperURL  string `json:"whisper_url"`
	VoiceMaxSec int    `json:"voice_max_sec"`
	// Сколько новейших журналов партий и папок голосовых заметок хранить в logs; 0 — не чистить.
	KeepLogs int `json:"keep_logs"`
	// Имя игрока в сетевой игре (пусто — «Игрок N»).
	PlayerName string `json:"player_name"`
	// Прокрутка карты у края окна: 0 — авто (только в полном экране), 1 — включена, 2 — выключена.
	EdgeScroll int `json:"edge_scroll"`
	// Миникарта свёрнута (по умолчанию показана).
	MinimapOff bool `json:"minimap_off"`
	// Чек-лист «Первые шаги»: маска выполненных пунктов (бит — номер пункта) и «больше не показывать».
	Tutorial     int  `json:"tutorial"`
	TutorialDone bool `json:"tutorial_done"`
}

// Значения Settings.EdgeScroll.
const (
	edgeAuto = iota
	edgeOn
	edgeOff
)

var edgeLabels = [3]string{"Авто", "Включена", "Выключена"}

const (
	minWinW, minWinH = 1280, 720 // меньше окно не делаем
	// Интерфейс рассчитан минимум на такой логический экран (верхней строке нужно 1440 по ширине):
	// при больших масштабах он не помещается.
	minLogicalW, minLogicalH = 1440, 720
)

// scaleSteps — доступные масштабы интерфейса (0 — «Авто»).
var scaleSteps = []float64{0, 0.75, 1, 1.25, 1.5, 1.75, 2}

// qualitySteps — качество отрисовки (0 — «Авто»: внутренний кадр не больше 2560×1440).
var qualitySteps = []float64{0, 1, 0.75, 0.5}

// winPresets — размеры окна на выбор.
var winPresets = [][2]int{{1280, 720}, {1366, 768}, {1600, 900}, {1920, 1080}, {2560, 1440}, {3840, 2160}}

// DefaultSettings — настройки по умолчанию.
func DefaultSettings() Settings {
	return Settings{WinW: 1600, WinH: 900, Scale: 0, Glass: true, GlassOpacity: 0.5,
		WhisperURL: "http://127.0.0.1:8080", VoiceMaxSec: 40, KeepLogs: 30}
}

// LoadSettings читает settings.json; при отсутствии или ошибке возвращает значения по умолчанию.
func LoadSettings(path string) Settings {
	s := DefaultSettings()
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &s) != nil {
			s = DefaultSettings()
		}
	}
	s.normalize()
	return s
}

// normalize отбрасывает недопустимые значения.
func (s *Settings) normalize() {
	d := DefaultSettings()
	if s.WinW < minWinW || s.WinH < minWinH || s.WinW > 7680 || s.WinH > 4320 {
		s.WinW, s.WinH = d.WinW, d.WinH
	}
	ok := false
	for _, v := range scaleSteps {
		if s.Scale == v {
			ok = true
		}
	}
	if !ok {
		s.Scale = 0
	}
	if !(s.GlassOpacity >= 0 && s.GlassOpacity <= 1) { // в том числе NaN
		s.GlassOpacity = d.GlassOpacity
	}
	ok = false
	for _, v := range qualitySteps {
		if s.Quality == v {
			ok = true
		}
	}
	if !ok {
		s.Quality = 0
	}
	if strings.TrimSpace(s.WhisperURL) == "" {
		s.WhisperURL = d.WhisperURL
	}
	if s.VoiceMaxSec <= 0 || s.VoiceMaxSec > 45 {
		s.VoiceMaxSec = d.VoiceMaxSec
	}
	if s.KeepLogs < 0 || s.KeepLogs > 100000 {
		s.KeepLogs = d.KeepLogs
	}
	s.PlayerName = netplay.CleanName(s.PlayerName)
	if s.EdgeScroll < edgeAuto || s.EdgeScroll > edgeOff {
		s.EdgeScroll = edgeAuto
	}
	s.Tutorial &= 1<<tutCount - 1
}

// renderQuality — доля физического разрешения, в которой рисуется кадр.
func renderQuality(pw, ph, setting float64) float64 {
	if setting > 0 {
		return setting
	}
	return math.Min(1, math.Min(autoMaxW/pw, autoMaxH/ph))
}

// «Авто»: на экранах больше 2560×1440 кадр рисуется не крупнее этого и растягивается.
const autoMaxW, autoMaxH = 2560, 1440

// FitToMonitor уменьшает размер окна, если он не помещается на монитор (размеры в независимых от DPI пикселях).
func (s *Settings) FitToMonitor(mw, mh int) {
	if mw <= 0 || mh <= 0 {
		return
	}
	if s.WinW > mw {
		s.WinW = mw
	}
	if s.WinH > mh {
		s.WinH = mh
	}
	if s.WinW < minWinW || s.WinH < minWinH {
		s.WinW, s.WinH = minWinW, minWinH
	}
}

// windowChoices — размеры окна, которые помещаются на монитор вместе с рамкой и панелью задач.
func windowChoices(mw, mh int) [][2]int {
	var out [][2]int
	for _, p := range winPresets {
		if mw <= 0 || (p[0] <= mw && p[1] <= mh-70) {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		out = append(out, winPresets[0])
	}
	return out
}

// layoutScale — во сколько раз растягивается логический экран на физические пиксели.
// ow, oh — размер окна в независимых пикселях, dsf — масштаб системы (DPI), manual — выбор игрока (0 — авто).
func layoutScale(ow, oh, dsf, manual float64) float64 {
	if dsf < 1 {
		dsf = 1
	}
	pw, ph := ow*dsf, oh*dsf
	if manual <= 0 {
		return uiScale(int(pw), int(ph))
	}
	s := manual * dsf
	// Интерфейс обязан помещаться: больше, чем нужно для минимального логического экрана, не берём.
	if limit := math.Min(pw/minLogicalW, ph/minLogicalH); s > limit {
		s = math.Max(0.5, math.Floor(limit*20+1e-9)/20)
	}
	return s
}

// stepScale — следующий ручной масштаб вверх или вниз от текущего (в долях единицы).
func stepScale(cur float64, up bool) float64 {
	manual := scaleSteps[1:]
	if up {
		for _, s := range manual {
			if s > cur+0.001 {
				return s
			}
		}
		return manual[len(manual)-1]
	}
	for i := len(manual) - 1; i >= 0; i-- {
		if manual[i] < cur-0.001 {
			return manual[i]
		}
	}
	return manual[0]
}

// SetSettings передаёт игре загруженные настройки; окно к этому моменту уже создано с нужным размером.
func (g *Game) SetSettings(s Settings, path string) {
	g.set, g.setPath = s, path
	g.nameField = TextField{Text: s.PlayerName, Max: netplay.MaxNameRunes,
		Allowed: func(r rune) bool { return r >= 32 && r != 127 }}
	netplay.PlayerName = s.PlayerName
	if os.Getenv("DRONEEBLA_FLAT") == "" {
		g.glass = s.Glass
	}
	g.winSeen = [2]int{s.WinW, s.WinH}
}

// settingsWriteEvery — как часто самое большее пишется settings.json (ползунок меняет значение каждый кадр).
const settingsWriteEvery = 500 * time.Millisecond

// saveSettings помечает настройки изменёнными; на диск они уходят из flushSettings.
func (g *Game) saveSettings() { g.setDirty = true }

// flushSettings пишет settings.json, если были изменения: не чаще settingsWriteEvery, а при force — сразу
// (выход из игры). Запись атомарная: сбой посреди записи не портит прежний файл.
func (g *Game) flushSettings(force bool) {
	if !g.setDirty || g.setPath == "" {
		return
	}
	if !force && time.Since(g.setWrote) < settingsWriteEvery {
		return
	}
	g.setWrote = time.Now()
	b, err := json.MarshalIndent(g.set, "", "  ")
	if err != nil {
		return
	}
	if fsutil.WriteFileAtomic(g.setPath, b, 0o644) == nil {
		g.setDirty = false
	}
}

// Shutdown вызывается при выходе из игры: дописывает на диск всё, что ещё не записано.
func (g *Game) Shutdown() { g.flushSettings(true) }

func (g *Game) setFullscreen(on bool) {
	g.set.Fullscreen = on
	ebiten.SetFullscreen(on)
	if !on {
		ebiten.SetWindowSize(g.set.WinW, g.set.WinH)
		g.resetWinWatch()
	}
	g.saveSettings()
}

func (g *Game) setWindowSize(w, h int) {
	g.set.WinW, g.set.WinH = w, h
	if g.set.Fullscreen {
		g.set.Fullscreen = false
		ebiten.SetFullscreen(false)
	}
	ebiten.SetWindowSize(w, h)
	g.resetWinWatch()
	g.saveSettings()
}

func (g *Game) setQuality(q float64) {
	g.set.Quality = q
	g.saveSettings()
}

func (g *Game) setGlassOpacity(v float64) {
	g.set.GlassOpacity = math.Round(math.Max(0, math.Min(1, v))*100) / 100
	g.saveSettings()
}

// glassTintK — множитель плотности подложки стеклянных панелей по ползунку (0,5 → 1, как раньше).
func glassTintK(opacity float64) float32 {
	return float32(0.25 + 1.5*math.Max(0, math.Min(1, opacity)))
}

func (g *Game) setScale(s float64) {
	g.set.Scale = s
	g.saveSettings()
}

func (g *Game) setGlass(on bool) {
	g.glass, g.set.Glass = on, on
	g.saveSettings()
}

func (g *Game) resetWinWatch() {
	g.winSeen = [2]int{-1, -1}
	g.winSeenAt = g.ui.in.tick
}

// settingsKeys — F11 / Alt+Enter, Ctrl+«+» / Ctrl+«−» / Ctrl+0.
func (g *Game) settingsKeys() {
	if inpututil.IsKeyJustPressed(ebiten.KeyF11) ||
		(inpututil.IsKeyJustPressed(ebiten.KeyEnter) && ebiten.IsKeyPressed(ebiten.KeyAlt)) {
		g.setFullscreen(!ebiten.IsFullscreen())
	}
	if !ctrlHeld() {
		return
	}
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyEqual) || inpututil.IsKeyJustPressed(ebiten.KeyKPAdd):
		g.setScale(stepScale(g.effScale, true))
	case inpututil.IsKeyJustPressed(ebiten.KeyMinus) || inpututil.IsKeyJustPressed(ebiten.KeyKPSubtract):
		g.setScale(stepScale(g.effScale, false))
	case inpututil.IsKeyJustPressed(ebiten.Key0) || inpututil.IsKeyJustPressed(ebiten.KeyKP0):
		g.setScale(0)
	default:
		return
	}
	if g.set.Scale == 0 {
		g.toast("Масштаб интерфейса: авто")
	} else {
		g.toast(fmt.Sprintf("Масштаб интерфейса: %.0f%%", g.set.Scale*100))
	}
}

func ctrlHeld() bool {
	return ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
}

// watchWindow запоминает размер окна после того, как игрок перестал тянуть его мышью.
func (g *Game) watchWindow() {
	if ebiten.IsFullscreen() || ebiten.IsWindowMaximized() || ebiten.IsWindowMinimized() {
		return
	}
	w, h := ebiten.WindowSize()
	if w < 1000 || h < 560 {
		return
	}
	cur := [2]int{w, h}
	if cur != g.winSeen {
		g.winSeen, g.winSeenAt = cur, g.ui.in.tick
		return
	}
	if (w != g.set.WinW || h != g.set.WinH) && g.ui.in.tick-g.winSeenAt > 45 {
		g.set.WinW, g.set.WinH = w, h
		g.saveSettings()
	}
}

// monitorDIP — размер монитора в независимых пикселях (0, 0, если неизвестен).
func monitorDIP() (int, int) {
	if m := ebiten.Monitor(); m != nil {
		return m.Size()
	}
	return 0, 0
}
