package ui

import (
	"testing"

	"github.com/exrise/droneebla/internal/sim"
)

func TestTutorialSteps(t *testing.T) {
	g := &Game{set: DefaultSettings()}
	// Без сессии пункт «Сохранить» не входит в список (сохранять может только хост).
	if done, total := g.tutProgress(); done != 0 || total != tutCount-1 {
		t.Fatalf("начало: %d/%d", done, total)
	}
	g.tutNoteCmd(sim.Command{Kind: sim.CmdResearch, Item: "x"})
	g.tutNoteCmd(sim.Command{Kind: sim.CmdOrderAdd, Item: "x"})
	g.tutNoteCmd(sim.Command{Kind: sim.CmdMove})
	g.tutNoteCmd(sim.Command{Kind: sim.CmdMainEffort, Int: 0}) // снятие главного удара — не шаг
	if g.set.Tutorial&(1<<tutFront) != 0 {
		t.Fatal("снятие главного удара не должно отмечать «фронт»")
	}
	g.tutNoteCmd(sim.Command{Kind: sim.CmdMainEffort, Int: 1})
	if done, _ := g.tutProgress(); done != 4 {
		t.Fatalf("после четырёх приказов отмечено %d", done)
	}
	g.tutNoteCmd(sim.Command{Kind: sim.CmdResearch}) // повтор не меняет счёт
	if done, _ := g.tutProgress(); done != 4 {
		t.Fatalf("повтор приказа изменил счёт: %d", done)
	}
	// Последний пункт закрывает список и сообщает об этом.
	g.tutNote(tutReady, true)
	g.tutNote(tutLayer, false)
	g.tutNote(tutStrike, false)
	if !g.set.TutorialDone {
		t.Fatal("после последнего пункта список должен закрыться")
	}
}

func TestTutorialSettingsNormalize(t *testing.T) {
	s := DefaultSettings()
	s.Tutorial = -1
	s.normalize()
	if s.Tutorial != 1<<tutCount-1 {
		t.Fatalf("маска не обрезана: %b", s.Tutorial)
	}
}
