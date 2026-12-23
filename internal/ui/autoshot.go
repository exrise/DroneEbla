package ui

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/exrise/droneebla/internal/ai"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/netplay"
	"github.com/exrise/droneebla/internal/sim"
)

// Отладка: DRONEEBLA_SHOT=<папка> — игра сама запускает песочницу,
// делает снимки экрана и выходит. Нужна для проверки интерфейса без монитора.

type autoShot struct {
	dir   string
	frame int
	step  int
	mark  int
}

func (g *Game) initAutoShot() {
	if d := os.Getenv("DRONEEBLA_SHOT"); d != "" {
		os.MkdirAll(d, 0o755)
		g.auto = &autoShot{dir: d}
	}
}

func (g *Game) save(screen *ebiten.Image, name string) {
	b := screen.Bounds()
	img := image.NewRGBA(b)
	screen.ReadPixels(img.Pix)
	f, err := os.Create(filepath.Join(g.auto.dir, name+".png"))
	if err != nil {
		return
	}
	png.Encode(f, img)
	f.Close()
}

// autoShotStep вызывается в конце Draw.
func (g *Game) autoShotStep(screen *ebiten.Image) {
	a := g.auto
	a.frame++
	if a.frame < 10 {
		return
	}
	if os.Getenv("DRONEEBLA_SOLO") != "" {
		g.autoSolo(screen)
		return
	}
	if os.Getenv("DRONEEBLA_FX") != "" {
		g.autoFx(screen)
		return
	}
	if os.Getenv("DRONEEBLA_PERF") != "" {
		g.autoPerf()
		return
	}
	if os.Getenv("DRONEEBLA_SETTINGS") != "" {
		g.autoSettings(screen)
		return
	}
	if os.Getenv("DRONEEBLA_MENU") != "" {
		g.autoMenu(screen)
		return
	}
	if os.Getenv("DRONEEBLA_LOBBY") != "" {
		g.autoLobby(screen)
		return
	}
	if os.Getenv("DRONEEBLA_EXIT") != "" {
		g.autoExit(screen)
		return
	}
	if os.Getenv("DRONEEBLA_VICTORY") != "" {
		g.autoVictory(screen)
		return
	}
	if os.Getenv("DRONEEBLA_TUTORIAL") != "" {
		g.autoTutorial(screen)
		return
	}
	switch a.step {
	case 0:
		g.save(screen, "00_menu")
		g.menuSide = 0
		w := sim.New(g.cat, g.m, true)
		g.startGame(netplay.NewSandbox(w, 0))
	case 3:
		g.save(screen, "01_start")
		h := g.sess.(*netplay.Host)
		h.Advance(g.cat.Rules.PrepMinutes+30, func(w *sim.World) {
			w.Apply(sim.Command{Kind: sim.CmdResearch, Side: 0, Item: "ru_geran2"})
			w.Apply(sim.Command{Kind: sim.CmdOrderAdd, Side: 0, Item: "kalibr", Count: 10})
			w.Apply(sim.Command{Kind: sim.CmdOrderAdd, Side: 0, Item: "armor", Count: 0})
		})
		// Удар Калибрами по Киеву.
		h.Advance(1, func(w *sim.World) {
			var src, tgt *sim.Building
			for _, b := range w.Buildings {
				if b.Name == "Севастополь — база ЧФ" {
					src = b
				}
				if b.Name == "Трипольская ТЭС" {
					tgt = b
				}
			}
			mx, my := w.Map().Project(30.0, 47.5)
			e := w.Apply(sim.Command{Kind: sim.CmdStrike, Side: 0, ID: src.ID, Item: "kalibr", Count: 12, Pts: []sim.Pt{{X: mx, Y: my}}, X: tgt.X, Y: tgt.Y})
			if e != "" {
				fmt.Println("strike:", e)
			}
			w.Apply(sim.Command{Kind: sim.CmdPosture, Side: 0, Int: sim.PostureOffense})
			ex, ey := w.Map().Project(37.75, 48.14)
			w.Apply(sim.Command{Kind: sim.CmdMainEffort, Side: 0, Int: 1, X: ex, Y: ey})
		})
		h.Advance(25, nil)
		g.layers["sats"] = true
	case 6:
		g.save(screen, "02_war")
		x, y := g.m.Project(31.5, 48.0)
		g.cam.CX, g.cam.CY, g.cam.Z = x, y, 1.3
	case 9:
		g.save(screen, "03_zoom_strike")
	case 10, 11, 12, 13, 14, 15, 16, 17, 18:
		if a.step > 10 {
			g.save(screen, fmt.Sprintf("1%d_tab", a.step-11))
		}
		g.tab = (a.step - 10) % 9
		if a.step == 17 {
			g.sess.(*netplay.Host).Advance(400, nil) // чтобы ввели первые санкции
		}
	case 19:
		g.save(screen, "18_tab")
		// Выбор ПВО и планирование удара.
		for _, u := range g.view.Units {
			if u.Type == "iskander" {
				g.sel = Selection{Kind: "unit", ID: u.ID}
				g.centerOn(u.X, u.Y)
				break
			}
		}
	case 20:
		g.save(screen, "20_unit")
		g.mode = modeStrike
		g.strike = strikePlan{Source: g.sel.ID, Munition: "iskander_m", Count: 2}
		x, y := g.m.Project(36.25, 49.99)
		g.strike.Pts = []sim.Pt{{X: x, Y: y}}
		g.cam.Z = 1.0
	case 22:
		g.save(screen, "21_strike_plan")
		g.mode = modeNone
		g.sess.SetSide(1)
		g.view = nil
		g.evSeen, g.evInit = 0, false
	case 26:
		g.save(screen, "30_ukraine")
		g.sess.SetSide(0)
		h := g.sess.(*netplay.Host)
		h.Advance(300, nil)
		x, y := g.m.Project(37.6, 48.1)
		g.cam.CX, g.cam.CY, g.cam.Z = x, y, 3.0
		g.tab = 0
	case 29:
		g.save(screen, "40_front")
		for _, u := range g.view.Units {
			if u.Type == "s400" {
				g.sel = Selection{Kind: "unit", ID: u.ID}
				break
			}
		}
	case 31:
		g.save(screen, "41_ad_info")
		g.sel = Selection{}
		g.sess.SetSide(0)
		x, y := g.m.Project(48.5, 55.2)
		g.cam.CX, g.cam.CY, g.cam.Z = x, y, 1.4
	case 34:
		g.save(screen, "50_kazan")
		x, y := g.m.Project(38.5, 55.2)
		g.cam.CX, g.cam.CY, g.cam.Z = x, y, 2.2
	case 36:
		g.save(screen, "51_moscow")
		x, y := g.m.Project(38.0, 52.5)
		g.cam.CX, g.cam.CY, g.cam.Z = x, y, 0.35
	case 38:
		g.save(screen, "52_whole_map")
		x, y := g.m.Project(30.52, 50.45)
		g.cam.CX, g.cam.CY, g.cam.Z = x, y, 12
	case 90:
		g.save(screen, "60_zoom12_kyiv")
		x, y := g.m.Project(36.25, 49.99)
		g.cam.CX, g.cam.CY, g.cam.Z = x, y, 5
	case 140:
		g.save(screen, "61_zoom5_kharkiv")
		x, y := g.m.Project(33.0, 49.0)
		g.cam.CX, g.cam.CY, g.cam.Z = x, y, 0.8
	case 190:
		g.save(screen, "62_zoom08")
		g.sess.SetSide(1)
		g.view = nil
		// Санкт-Петербург и небо Европы: к 40-му часу открыта Польша.
		g.sess.(*netplay.Host).Advance(40*60, nil)
		nx, ny := g.m.Project(29.0, 57.8)
		g.cam.CX, g.cam.CY, g.cam.Z = nx, ny, 0.45
		g.tab = 8
	case 195:
		g.save(screen, "63_north_airspace")
	case 200:
		g.tab = 2
		g.cycleSelect("unit:buk_ua", g.unitsOfType("buk_ua"), true)
	case 215:
		g.save(screen, "70_arsenal_click1")
		g.cycleSelect("unit:buk_ua", g.unitsOfType("buk_ua"), true)
	case 230:
		g.save(screen, "71_arsenal_click2")
		g.sel = Selection{}
		g.tab = 6
	case 240:
		g.save(screen, "72_palantir_tab")
		g.send(sim.Command{Kind: sim.CmdPalantir, Int: 1})
		g.startPalantir(&sim.Pt{X: 1000, Y: 1300})
	case 250:
		g.save(screen, "73_palantir_panel")
		os.Exit(0)
	}
	a.step++
}

// autoSolo — сценарий одиночной игры (DRONEEBLA_SOLO=1): меню, начало, 12 игровых часов, журнал.
func (g *Game) autoSolo(screen *ebiten.Image) {
	a := g.auto
	switch a.step {
	case 0:
		g.save(screen, "s0_menu")
		g.openScene(sceneSolo)
	case 2:
		g.save(screen, "s1_setup")
		g.startGame(netplay.NewSolo(sim.New(g.cat, g.m, true), 0))
	case 4:
		g.save(screen, "s1b_placement")
	case 6:
		g.save(screen, "s2_start")
		h := g.sess.(*netplay.Host)
		h.Advance(0, func(w *sim.World) { ai.New(g.cat, 0).Place(w) })
		h.Advance(g.cat.Rules.PrepMinutes+720, func(w *sim.World) {
			w.Apply(sim.Command{Kind: sim.CmdPosture, Side: 0, Int: sim.PostureOffense})
		})
		g.tab = 7
	case 9:
		g.save(screen, "s3_journal")
		g.tab = 8
	case 12:
		g.save(screen, "s4_missions")
		g.sess.SetSide(0)
		g.view = nil
		h := g.sess.(*netplay.Host)
		h.Advance(0, func(w *sim.World) {
			w.Apply(sim.Command{Kind: sim.CmdResFund, Side: 0, Int: 3})
			w.Apply(sim.Command{Kind: sim.CmdResearch, Side: 0, Item: "ru_geran2"})
		})
		h.Advance(1500, nil)
		g.tab, g.techOpen = 4, true
	case 15:
		g.save(screen, "s5_tech")
		g.scroll["tech"] = 520
	case 17:
		g.save(screen, "s6_tech_scroll")
		g.scroll["tech"] = 1500
	case 19:
		g.save(screen, "s7_tech_scroll2")
		g.sess.SetSide(1)
		g.view = nil
	case 21:
		g.save(screen, "s8_tech_ua")
		os.Exit(0)
	}
	a.step++
}

// autoExit — сценарий выхода (DRONEEBLA_EXIT=1): главное меню с «Продолжить», подтверждение выхода из партии,
// затем закрытие игры тем же путём, что и крестик окна (хост должен оставить autosave_exit.sav).
func (g *Game) autoExit(screen *ebiten.Image) {
	a := g.auto
	switch a.step {
	case 0:
		g.save(screen, "e0_menu")
		g.startGame(netplay.NewSolo(sim.New(g.cat, g.m, true), 0))
	case 6:
		g.menuOpen, g.menuPage = true, 2
	case 9:
		g.save(screen, "e1_exit_confirm")
		g.quitReq = true
	}
	a.step++
}

// autoVictory — сценарий итогов (DRONEEBLA_VICTORY=1): меню с «Сдаться», подтверждение, итоги партии и их скрытие.
func (g *Game) autoVictory(screen *ebiten.Image) {
	a := g.auto
	switch a.step {
	case 0:
		g.startGame(netplay.NewSolo(sim.New(g.cat, g.m, true), 0))
	case 4:
		h := g.sess.(*netplay.Host)
		h.Advance(0, func(w *sim.World) { ai.New(g.cat, 0).Place(w) })
		h.Advance(g.cat.Rules.PrepMinutes+720, func(w *sim.World) {
			w.Apply(sim.Command{Kind: sim.CmdPosture, Side: 0, Int: sim.PostureOffense})
		})
	case 8:
		g.menuOpen, g.menuPage = true, 0
	case 10:
		g.save(screen, "v1_menu_surrender")
		g.menuPage = 3
	case 12:
		g.save(screen, "v2_surrender_confirm")
		g.menuOpen = false
		h := g.sess.(*netplay.Host)
		h.Advance(0, func(w *sim.World) { w.Apply(sim.Command{Kind: sim.CmdSurrender, Side: 1}) })
		g.view = nil
	case 15:
		g.save(screen, "v3_victory")
		g.victoryHidden = true
	case 17:
		g.save(screen, "v4_victory_hidden")
		os.Exit(0)
	}
	a.step++
}

// autoTutorial — сценарий чек-листа (DRONEEBLA_TUTORIAL=1): список открыт, часть пунктов отмечена,
// пульсирующая точка у вкладки, свёрнутый вид и подсказка по клавишам с кнопкой списка.
func (g *Game) autoTutorial(screen *ebiten.Image) {
	a := g.auto
	switch a.step {
	case 0:
		g.set.Tutorial, g.set.TutorialDone = 0, false
		g.startGame(netplay.NewSolo(sim.New(g.cat, g.m, true), 0))
	case 4:
		h := g.sess.(*netplay.Host)
		h.Advance(0, func(w *sim.World) { ai.New(g.cat, 0).Place(w) })
		h.Advance(g.cat.Rules.PrepMinutes+60, func(w *sim.World) {})
	case 10:
		g.save(screen, "t1_open")
		g.tutNote(tutResearch, false)
		g.tutNote(tutOrder, false)
		g.tutPulseTab, g.tutPulseUntil = 1, time.Now().Add(time.Minute)
		g.tab = 1
	case 14:
		g.save(screen, "t2_progress")
		g.tutOpen = false
	case 17:
		g.save(screen, "t3_collapsed")
		g.helpOpen = true
	case 20:
		g.save(screen, "t4_keys")
		os.Exit(0)
	}
	a.step++
}

// autoMenu — экраны меню (DRONEEBLA_MENU=1): партия сохраняется несколько раз, затем снимается каждый экран
// с «Продолжить», списком сохранений, подтверждением удаления, ошибкой и всеми разделами настроек.
func (g *Game) autoMenu(screen *ebiten.Image) {
	a := g.auto
	shots := []struct {
		name string
		set  func()
	}{
		{"m0_menu", func() {}},
		{"m1_menu_keys", func() { g.navStep(1); g.navStep(1) }},
		{"m2_connect", func() { g.nav.keys = false; g.openScene(sceneConnect) }},
		{"m3_connect_error", func() {
			g.menuErr = "Не удалось подключиться: dial tcp 26.0.0.1:27960: connection refused"
		}},
		{"m4_host", func() { g.openScene(sceneHostSetup) }},
		{"m5_sandbox", func() { g.openScene(sceneSandbox) }},
		{"m6_load", func() { g.openScene(sceneLoad) }},
		{"m7_load_delete", func() { g.delArm = g.saveSel }},
		{"m8_set_ui", func() { g.openScene(sceneSettings); g.setPage = setPageUI }},
		{"m9_set_keys", func() { g.setPage = setPageKeys }},
		{"m10_set_net", func() { g.setPage = setPageNet }},
		{"m11_notice", func() {
			g.openScene(sceneMenu)
			g.Notice("Файлы data обновлены до версии игры. Прежние лежат рядом, в папке data_backup.")
		}},
	}
	switch {
	case a.step == 0:
		h := netplay.NewSolo(sim.New(g.cat, g.m, true), 0)
		g.startGame(h)
	case a.step == 4:
		for i := 0; i < 9; i++ {
			g.sess.(*netplay.Host).Advance(200, nil)
			g.quickSave()
			g.autoNext = 0
		}
		g.saveOnExit()
		g.leaveGame()
		g.toasts = nil
		g.contInit = false
	case a.step >= 6 && (a.step-6)%4 == 0:
		if i := (a.step - 6) / 4; i < len(shots) {
			shots[i].set()
		} else {
			os.Exit(0)
		}
	case a.step >= 6 && (a.step-6)%4 == 3:
		g.save(screen, shots[(a.step-6)/4].name)
	}
	a.step++
}

// autoLobby — сценарий лобби (DRONEEBLA_LOBBY=1): хост и несколько клиентов.
func (g *Game) autoLobby(screen *ebiten.Image) {
	a := g.auto
	switch a.step {
	case 0:
		w := sim.New(g.cat, g.m, false)
		h, err := netplay.NewHost(w, data.RU, 27990, g.dataHash)
		if err != nil {
			os.Exit(1)
		}
		g.openLobby(h)
		h.ToggleBot(data.RU)
		for i, side := range []int{data.UA, data.UA} {
			cl, err := netplay.Connect("127.0.0.1:27990", g.dataHash)
			if err != nil {
				os.Exit(1)
			}
			cl.PickSide(side)
			_ = i
		}
	case 6:
		g.save(screen, "l0_lobby")
		os.Exit(0)
	}
	a.step++
}

// autoSettings — снимки экрана настроек и меню в партии при разных масштабах.
func (g *Game) autoSettings(screen *ebiten.Image) {
	a := g.auto
	switch a.step {
	case 0:
		g.save(screen, "c0_menu")
		g.openScene(sceneSettings)
	case 3:
		g.save(screen, "c1_settings")
		g.setScale(0.75)
	case 6:
		g.save(screen, "c2_settings_75")
		g.setScale(2)
	case 9:
		g.save(screen, "c3_settings_200")
		g.setScale(1)
		g.startGame(netplay.NewSandbox(sim.New(g.cat, g.m, true), 0))
	case 14:
		g.save(screen, "c4_game_100")
		g.setGameMenu(true)
	case 17:
		g.save(screen, "c5_gamemenu")
		g.menuPage = 1
	case 20:
		g.save(screen, "c6_gamemenu_settings")
		g.setGameMenu(false)
		g.setScale(0.75)
	case 24:
		g.save(screen, "c7_game_75")
		g.setScale(1.5)
	case 28:
		g.save(screen, "c8_game_150")
		os.Exit(0)
	}
	a.step++
}

// autoPerf — замер: меню, затем партия; в конце каждого этапа печатает расход памяти и время кадра.
func (g *Game) autoPerf() {
	a := g.auto
	report := func(name string) {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		var di ebiten.DebugInfo
		ebiten.ReadDebugInfo(&di)
		fmt.Printf("  примитивы за кадр: прямоуг. %d+%d, линий %d, колец %d, кругов %d, треуг. %d, строк текста %d (%d симв.)\n", callStats.rect, callStats.stroke, callStats.line, callStats.circle, callStats.disc, callStats.tri, callStats.text, callStats.glyphs)
		fmt.Printf("%s: кадр %.1f мс, update %.1f мс | куча %d МБ, ОС %d МБ, сборок %d, шрифтов %d+%d, плиток %d, видеопамять %d МБ | rs %.2f\n",
			name, g.perf.drawMs, g.perf.updMs, ms.HeapAlloc>>20, ms.Sys>>20, ms.NumGC, len(faces), len(boldFaces), g.rend.tiles.count(), di.TotalGPUImageMemoryUsageInBytes>>20, rs)
	}
	switch a.step {
	case 0:
		a.mark = a.frame
		a.step = 1
	case 1:
		if a.frame-a.mark == 60 {
			report("меню, 60 кадров")
		}
		if a.frame-a.mark == 100 {
			report("меню, 100 кадров")
			g.startGame(netplay.NewSandbox(sim.New(g.cat, g.m, true), 0))
			a.mark = a.frame
			a.step = 2
		}
	case 2:
		if n := a.frame - a.mark; n < 12 {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			fmt.Printf("  кадр партии %d: draw %.0f мс | прямоуг. %d+%d, линий %d, колец %d, кругов %d, треуг. %d, текст %d (%d симв.) | куча %d МБ\n",
				n, g.perf.drawMs, callStats.rect, callStats.stroke, callStats.line, callStats.circle, callStats.disc, callStats.tri, callStats.text, callStats.glyphs, ms.HeapAlloc>>20)
		}
		if a.frame-a.mark == 20 {
			report("партия, 20 кадров")
			if h, err := os.Create(filepath.Join(a.dir, "heap_game20.pprof")); err == nil {
				pprof.Lookup("allocs").WriteTo(h, 0)
				h.Close()
			}
		}
		if a.frame-a.mark == 120 {
			report("партия, 120 кадров")
			if h, err := os.Create(filepath.Join(a.dir, "heap_game.pprof")); err == nil {
				runtime.GC()
				pprof.WriteHeapProfile(h)
				h.Close()
			}
			x, y := g.m.Project(31.5, 48.0)
			g.cam.CX, g.cam.CY, g.cam.Z = x, y, 3
		}
		if a.frame-a.mark == 240 {
			report("партия, приближение, 240 кадров")
		}
		if a.frame-a.mark == 400 {
			report("партия, 400 кадров")
			// Нагрузка: одиночная игра с ИИ во время войны на скорости ×8 — кадр не должен ждать симуляцию.
			g.sess.Close()
			h := netplay.NewSolo(sim.New(g.cat, g.m, true), 0)
			g.startGame(h)
			h.Advance(0, func(w *sim.World) { ai.New(g.cat, 0).Place(w) })
			h.Advance(g.cat.Rules.PrepMinutes+600, nil)
			h.Send(sim.Command{Kind: sim.CmdSpeed, Int: 5})
			g.perf.record, g.perf.waits = true, nil
			a.mark, a.step = a.frame, 3
		}
	case 3:
		if a.frame-a.mark == 600 {
			p50, p99, mx := g.perf.waitSummary()
			fmt.Printf("нагрузка (одиночная, война, ×8), 600 кадров: ожидание симуляции p50 %.2f мс, p99 %.2f мс, макс %.2f мс; кадр %.1f мс, update %.1f мс\n",
				p50, p99, mx, g.perf.drawMs, g.perf.updMs)
			os.Exit(0)
		}
	}
}

// autoFx — сценарий DRONEEBLA_FX=1: налёт на Киев, снимки перехватчиков ПВО (силуэт и след) и вкладок санкций и заданий.
func (g *Game) autoFx(screen *ebiten.Image) {
	a := g.auto
	a.step++
	h, _ := g.sess.(*netplay.Host)
	switch {
	case a.step == 1:
		g.menuSide = 0
		g.startGame(netplay.NewSandbox(sim.New(g.cat, g.m, true), 0))
	case a.step == 5:
		h = g.sess.(*netplay.Host)
		h.Advance(g.cat.Rules.PrepMinutes+30, nil)
		h.Advance(1, func(w *sim.World) {
			var src, tgt *sim.Building
			for _, b := range w.Buildings {
				if b.Name == "Севастополь — база ЧФ" {
					src = b
				}
				if b.Name == "Трипольская ТЭС" {
					tgt = b
				}
			}
			mx, my := w.Map().Project(30.0, 47.5)
			if e := w.Apply(sim.Command{Kind: sim.CmdStrike, Side: 0, ID: src.ID, Item: "kalibr", Count: 20, Pts: []sim.Pt{{X: mx, Y: my}}, X: tgt.X, Y: tgt.Y}); e != "" {
				fmt.Println("strike:", e)
			}
			w.Sides[0].Escalation = 1500
		})
		g.sess.SetSide(1)
		g.view = nil
	case a.step > 8 && a.mark < 3 && g.view != nil:
		if len(g.view.Shots) == 0 {
			h.Advance(1, nil)
			if a.step > 600 {
				os.Exit(2)
			}
			return
		}
		a.mark, a.step = 3, 2000
	case a.step > 2000 && a.step < 2100:
		if len(g.view.Shots) > 0 {
			sh := g.view.Shots[0]
			g.cam.CX, g.cam.CY, g.cam.Z = float64(sh.LX), float64(sh.LY), 6
		}
		if a.step == 2025 || a.step == 2040 || a.step == 2055 {
			g.save(screen, fmt.Sprintf("fx_shot_%d", a.step))
		}
		if a.step == 2056 {
			a.step = 1000
		}
	case a.step == 1001:
		g.cam.Z = 1.2
		g.tab = 8
	case a.step == 1002:
		g.save(screen, "fx_tab_ua_missions")
	case a.step == 1003:
		g.sess.SetSide(0)
		g.view = nil
	case a.step == 1006:
		g.tab = 8
	case a.step == 1007:
		g.save(screen, "fx_tab_ru_sanctions")
	case a.step == 1009:
		os.Exit(0)
	}
}
