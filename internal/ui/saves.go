package ui

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/exrise/droneebla/internal/crash"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/fsutil"
	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/version"
)

// Автосохранение хоста и описание сохранений: рядом с каждым .sav лежит .meta.json
// (режим, сторона, игровое время, дата) — по нему список сохранений показывает понятные подписи.

const (
	autosaveSlots    = 3
	autosaveEveryMin = 360.0 // игровых минут между автосохранениями
	exitSaveName     = "autosave_exit.sav"
)

// Названия режимов в описании сохранения.
const (
	modeNameSolo    = "Одиночная"
	modeNameSandbox = "Песочница"
	modeNameNet     = "Сеть"
)

type saveMeta struct {
	Mode    string  `json:"mode"`
	Side    int     `json:"side"`
	Time    float64 `json:"time"`
	Saved   string  `json:"saved"`
	Auto    bool    `json:"auto,omitempty"`
	Exit    bool    `json:"exit,omitempty"`    // сохранено при выходе из партии
	Version string  `json:"version,omitempty"` // версия игры, сделавшей сохранение
}

func metaPath(sav string) string { return strings.TrimSuffix(sav, ".sav") + ".meta.json" }

func (g *Game) modeName(v *sim.View) string {
	switch {
	case v.Solo:
		return modeNameSolo
	case v.Sandbox:
		return modeNameSandbox
	}
	return modeNameNet
}

func writeMeta(sav string, m saveMeta) {
	m.Version = version.Version
	if b, err := json.Marshal(m); err == nil {
		fsutil.WriteFileAtomic(metaPath(sav), b, 0o644)
	}
}

// emergencySave — аварийное сохранение партии хоста перед закрытием игры из-за ошибки.
// Возвращает описание для окна с сообщением (пусто — сохранять нечего или не вышло).
func (g *Game) emergencySave() string {
	if g.sess == nil || !g.sess.IsHost() || g.view == nil {
		return ""
	}
	os.MkdirAll(g.saveDir, 0o755)
	p := filepath.Join(g.saveDir, "crash_"+time.Now().Format("2006-01-02_15-04-05")+".sav")
	if g.sess.Save(p) != nil {
		return ""
	}
	writeMeta(p, saveMeta{Mode: g.modeName(g.view), Side: g.view.Side, Time: g.view.Time, Saved: time.Now().Format("02.01 15:04")})
	return "Партия сохранена: " + p
}

func readMeta(sav string) (saveMeta, bool) {
	var m saveMeta
	b, err := os.ReadFile(metaPath(sav))
	if err != nil || json.Unmarshal(b, &m) != nil {
		return m, false
	}
	return m, true
}

// saveLabel — подпись сохранения на кнопке «Продолжить»: игровое время, сторона и режим.
func saveLabel(sav string) string {
	name := filepath.Base(sav)
	m, ok := readMeta(sav)
	if !ok {
		return name
	}
	side := ""
	if m.Side >= 0 && m.Side < len(data.SideNames) {
		side = data.SideNames[m.Side] + " · "
	}
	return capFirst(sim.FmtTime(m.Time)) + " · " + side + m.Mode
}

// autosaveTick вызывается каждый кадр в игре: хост раз в 6 игровых часов пишет сохранение по кругу в 3 слота.
func (g *Game) autosaveTick() {
	if p := g.autoErr.Swap(nil); p != nil {
		g.toast("Автосохранение не удалось: " + *p)
	}
	v := g.view
	if v == nil || g.sess == nil || !g.sess.IsHost() || v.Placement || v.Winner >= 0 || g.autoBusy.Load() {
		return
	}
	if g.autoNext == 0 || v.Time < g.autoNext-autosaveEveryMin*2 {
		g.autoNext = v.Time + autosaveEveryMin // началась новая партия или загрузка
		return
	}
	if v.Time < g.autoNext {
		return
	}
	g.autoNext = v.Time + autosaveEveryMin
	slot := g.autoN%autosaveSlots + 1
	g.autoN++
	os.MkdirAll(g.saveDir, 0o755)
	path := filepath.Join(g.saveDir, fmt.Sprintf("autosave_%d.sav", slot))
	meta := saveMeta{Mode: g.modeName(v), Side: v.Side, Time: v.Time, Saved: time.Now().Format("02.01 15:04"), Auto: true}
	sess := g.sess
	g.autoBusy.Store(true)
	go func() {
		defer g.autoBusy.Store(false)
		defer crash.Guard("автосохранение", func(r any) {
			msg := fmt.Sprint("внутренняя ошибка: ", r)
			g.autoErr.Store(&msg)
		})
		if err := sess.Save(path); err != nil {
			msg := err.Error()
			g.autoErr.Store(&msg)
			return
		}
		writeMeta(path, meta)
	}()
}

// saveOnExit сохраняет партию хоста в autosave_exit.sav при выходе из партии или закрытии окна.
// Пустая строка — успех или сохранять нечего (не хост, партия не началась или окончена); иначе текст ошибки.
func (g *Game) saveOnExit() string {
	v := g.view
	if g.sess == nil || !g.sess.IsHost() || v == nil || v.Winner >= 0 {
		return ""
	}
	if err := os.MkdirAll(g.saveDir, 0o755); err != nil {
		return err.Error()
	}
	p := filepath.Join(g.saveDir, exitSaveName)
	if err := g.sess.Save(p); err != nil {
		return err.Error()
	}
	writeMeta(p, saveMeta{Mode: g.modeName(v), Side: v.Side, Time: v.Time, Saved: time.Now().Format("02.01 15:04"), Auto: true, Exit: true})
	return ""
}

// quit завершает игру: хост в партии сохраняется, сеть закрывается, настройки дописываются на диск.
func (g *Game) quit() {
	if g.sess != nil {
		if g.scene == sceneGame {
			if e := g.saveOnExit(); e != "" {
				log.Printf("Не удалось сохранить партию при выходе: %s", e)
			}
		}
		g.sess.Close()
		g.sess = nil
	}
	g.Shutdown()
}

// refreshContinue раз в секунду проверяет папку сохранений: новейшее нужно кнопке «Продолжить».
func (g *Game) refreshContinue() {
	if g.contInit && g.ui.in.tick-g.contTick < 60 {
		return
	}
	g.contInit, g.contTick = true, g.ui.in.tick
	g.contSave, g.contLabel = "", ""
	if files := g.listSaves(); len(files) > 0 {
		g.contSave, g.contLabel = files[0], saveLabel(files[0])
	}
}

// continueGame загружает новейшее сохранение в том режиме, в котором оно сделано.
func (g *Game) continueGame() {
	path := g.contSave
	g.menuErr = ""
	meta, ok := readMeta(path)
	if ok && meta.Side >= 0 && meta.Side < 2 {
		g.menuSide = meta.Side
	}
	if ok && meta.Mode == modeNameNet {
		g.loadSave(path, false)
		return
	}
	// Одиночная игра и песочница: режим берётся из самой партии; без описания сохранения — так же.
	g.loadSave(path, true)
}

// deleteSave удаляет сохранение и его описание.
func deleteSave(sav string) {
	os.Remove(sav)
	os.Remove(metaPath(sav))
}

// saveInfo — строка списка сохранений: описание читается с диска один раз, когда открывают экран загрузки.
type saveInfo struct {
	path string
	meta saveMeta
	ok   bool // описание есть
}

// title — чем это сохранение отличается от соседних: игровое время (без описания — имя файла).
func (s *saveInfo) title() string {
	if !s.ok {
		return strings.TrimSuffix(filepath.Base(s.path), ".sav")
	}
	return capFirst(sim.FmtTime(s.meta.Time))
}

// kind — как сделано сохранение.
func (s *saveInfo) kind() string {
	switch {
	case !s.ok:
		return "Без описания"
	case s.meta.Exit:
		return "При выходе"
	case s.meta.Auto:
		return "Автосохранение"
	case strings.HasPrefix(filepath.Base(s.path), "crash_"):
		return "Аварийное"
	}
	return "Вручную"
}

// refreshSaves перечитывает список и сохраняет выбор, если выбранный файл на месте.
func (g *Game) refreshSaves() {
	g.saves = g.saves[:0]
	keep := false
	for _, f := range g.listSaves() {
		m, ok := readMeta(f)
		g.saves = append(g.saves, saveInfo{f, m, ok})
		keep = keep || f == g.saveSel
	}
	if !keep {
		g.saveSel = ""
		if len(g.saves) > 0 {
			g.selectSave(&g.saves[0])
		}
	}
}

// selectSave выбирает сохранение; сторона подставляется та, за которую играли.
func (g *Game) selectSave(s *saveInfo) {
	g.saveSel, g.delArm, g.menuErr = s.path, "", ""
	if s.ok && s.meta.Side >= 0 && s.meta.Side < 2 {
		g.menuSide = s.meta.Side
	}
}
