package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/netplay"
	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/world"
)

func testGame(t *testing.T) *Game {
	t.Helper()
	cat, err := data.Load("")
	if err != nil {
		t.Fatal(err)
	}
	m, err := world.Load()
	if err != nil {
		t.Fatal(err)
	}
	return &Game{cat: cat, m: m, saveDir: t.TempDir(), set: DefaultSettings(), scroll: map[string]float64{}}
}

func soloHost(t *testing.T, g *Game) *netplay.Host {
	t.Helper()
	h := netplay.NewSolo(sim.New(g.cat, g.m, true), data.UA)
	t.Cleanup(h.Close)
	g.sess, g.scene, g.view = h, sceneGame, h.View()
	return h
}

func TestListSavesNewestFirst(t *testing.T) {
	g := &Game{saveDir: t.TempDir()}
	now := time.Now()
	for i, name := range []string{"a.sav", "b.sav", "c.sav"} {
		p := filepath.Join(g.saveDir, name)
		os.WriteFile(p, []byte("x"), 0o644)
		ts := now.Add(time.Duration(i-10) * time.Hour)
		os.Chtimes(p, ts, ts)
	}
	os.Chtimes(filepath.Join(g.saveDir, "a.sav"), now, now) // a — самый новый
	os.WriteFile(filepath.Join(g.saveDir, "x.meta.json"), []byte("{}"), 0o644)
	got := g.listSaves()
	if len(got) != 3 || filepath.Base(got[0]) != "a.sav" || filepath.Base(got[2]) != "b.sav" {
		t.Fatalf("порядок сохранений: %v", got)
	}
}

// «Сохранить и выйти» пишет autosave_exit.sav с описанием; у оконченной партии и у клиента не пишет ничего.
func TestSaveOnExit(t *testing.T) {
	g := testGame(t)
	soloHost(t, g)
	if e := g.saveOnExit(); e != "" {
		t.Fatal(e)
	}
	p := filepath.Join(g.saveDir, exitSaveName)
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("файл выхода не создан: %v", err)
	}
	meta, ok := readMeta(p)
	if !ok || !meta.Exit || meta.Mode != modeNameSolo || meta.Version == "" {
		t.Errorf("описание сохранения: %+v ok=%v", meta, ok)
	}
	g.refreshSaves()
	if s := g.saves[0]; s.kind() != "При выходе" || !strings.HasPrefix(saveLabel(p), "День 1") {
		t.Errorf("подпись: %q, %q", s.kind(), saveLabel(p))
	}
	os.Remove(p)
	g.view.Winner = 0 // партия окончена
	if e := g.saveOnExit(); e != "" {
		t.Fatal(e)
	}
	if _, err := os.Stat(p); err == nil {
		t.Error("оконченную партию сохранять не нужно")
	}
}

// «Продолжить» поднимает новейшее сохранение в нужном режиме, а закрытие игры сохраняет партию.
func TestContinueAndQuit(t *testing.T) {
	g := testGame(t)
	soloHost(t, g)
	g.quit()
	if g.sess != nil {
		t.Fatal("при закрытии игры сессия должна быть закрыта")
	}
	p := filepath.Join(g.saveDir, exitSaveName)
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("при закрытии игры партия не сохранена: %v", err)
	}
	// Главное меню находит это сохранение и загружает его в режиме одиночной игры за ту же сторону.
	g.scene, g.view, g.menuSide = sceneMenu, nil, data.RU
	g.refreshContinue()
	if g.contSave != p || g.contLabel == "" {
		t.Fatalf("новейшее сохранение не найдено: %q %q", g.contSave, g.contLabel)
	}
	g.continueGame()
	t.Cleanup(func() {
		if g.sess != nil {
			g.sess.Close()
		}
	})
	if g.sess == nil || g.scene != sceneGame {
		t.Fatalf("партия не загружена: %q", g.menuErr)
	}
	if g.menuSide != data.UA {
		t.Errorf("сторона из описания сохранения не применена: %d", g.menuSide)
	}
	if v := g.sess.View(); v == nil || !v.Solo || v.Side != data.UA {
		t.Errorf("загружена не одиночная партия за Украину: %+v", v)
	}
}

// Ошибка фонового автосохранения доходит до игрока сообщением.
func TestAutosaveErrorToast(t *testing.T) {
	g := &Game{}
	msg := "диск полон"
	g.autoErr.Store(&msg)
	g.autosaveTick()
	if len(g.toasts) != 1 || !strings.Contains(g.toasts[0].text, "диск полон") {
		t.Fatalf("сообщение об ошибке автосохранения: %+v", g.toasts)
	}
	if g.autoErr.Load() != nil {
		t.Error("ошибка должна показываться один раз")
	}
}
