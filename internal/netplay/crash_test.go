package netplay

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exrise/droneebla/internal/crash"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/world"
)

// Паника в шаге симуляции не роняет игру: партия останавливается, пишется отчёт и аварийное сохранение,
// интерфейс получает понятное состояние, а приказы и запрос представления после сбоя не падают.
func TestSimPanicStopsGame(t *testing.T) {
	crash.NoDialog = true
	reports := t.TempDir()
	crash.SetDir(reports)
	oldDir := EmergencyDir
	EmergencyDir = t.TempDir()
	defer func() { EmergencyDir = oldDir; crash.SetDir("") }()

	cat, err := data.Load("")
	if err != nil {
		t.Fatal(err)
	}
	m, err := world.Load()
	if err != nil {
		t.Fatal(err)
	}
	h := NewSolo(sim.New(cat, m, true), data.RU)
	defer h.Close()
	if v := h.View(); v == nil {
		t.Fatal("до сбоя представление должно быть")
	}
	h.mu.Lock()
	h.tickHook = func() { panic("тестовый сбой") }
	h.mu.Unlock()
	waitFor(t, "остановка симуляции", func() bool { return strings.Contains(h.Status(), "остановлена") })

	if got, _ := filepath.Glob(filepath.Join(reports, "crash_*.txt")); len(got) != 1 {
		t.Errorf("ожидался один отчёт, а их %d", len(got))
	}
	sav, _ := filepath.Glob(filepath.Join(EmergencyDir, "crash_*.sav"))
	if len(sav) != 1 {
		t.Fatalf("ожидалось одно аварийное сохранение, а их %d", len(sav))
	}
	// Аварийное сохранение читается обратно.
	if _, err := sim.Load(sav[0], cat, m); err != nil {
		t.Errorf("аварийное сохранение не загружается: %v", err)
	}
	if !strings.Contains(h.Status(), filepath.Base(sav[0])) {
		t.Errorf("в статусе нет пути к сохранению: %q", h.Status())
	}
	// После сбоя интерфейс не падает.
	h.Send(sim.Command{Kind: sim.CmdPause, Int: 1})
	_ = h.View()
	if _, err := os.Stat(sav[0]); err != nil {
		t.Error(err)
	}
}
