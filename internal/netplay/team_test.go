package netplay

import (
	"sort"
	"strings"
	"testing"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
)

// Два игрока на сторону одновременно правят госзаказ: приказы складываются, в журнале команды видно,
// кто что приказал, метка доходит до союзника, а противник всего этого не видит.
func TestTeamOrdersAndJournal(t *testing.T) {
	PlayerName = "Хозяин"
	defer func() { PlayerName = "" }()
	h, addr := newTestHost(t)
	ally, u1, u2 := connectTest(t, addr), connectTest(t, addr), connectTest(t, addr)
	ally.PickSide(data.RU)
	u1.PickSide(data.UA)
	u2.PickSide(data.UA)
	waitFor(t, "лобби", func() bool {
		l := h.Lobby()
		// Клиент молча не шлёт приказы, пока сам не узнал свою сторону.
		return l.Count(data.RU) == 2 && l.Count(data.UA) == 2 && u1.Side() == data.UA && u2.Side() == data.UA
	})
	h.StartGame()

	var item string
	h.mu.Lock()
	var ids []string
	for id, ok := range h.w.Sides[data.UA].Unlocked {
		if _, _, _, buy := h.w.Catalog().ItemCost(id); ok && buy {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	item = ids[0]
	h.w.Sides[data.UA].Orders = nil
	h.mu.Unlock()

	const n = 25
	for i := 0; i < n; i++ {
		u1.Send(sim.Command{Kind: sim.CmdOrderAdd, Item: item, Count: 1})
		u2.Send(sim.Command{Kind: sim.CmdOrderAdd, Item: item, Count: 1})
	}
	remaining := func() int {
		h.mu.Lock()
		defer h.mu.Unlock()
		total := 0
		for _, o := range h.w.Sides[data.UA].Orders {
			if o.Item == item && o.Remaining > 0 {
				total += o.Remaining
			}
		}
		return total
	}
	// Выпуск не идёт: время стоит до конца расстановки, поэтому заказ не расходуется.
	waitFor(t, "приказы обоих игроков", func() bool { return remaining() == 2*n })

	u1.Send(sim.Command{Kind: sim.CmdMark, X: 500, Y: 500})
	waitFor(t, "метка у союзника", func() bool {
		v := u2.View()
		if v == nil {
			return false
		}
		for _, note := range v.Team {
			if note.Mark && note.X == 500 {
				return true
			}
		}
		return false
	})
	v := u2.View()
	if v.Mates != 2 {
		t.Fatalf("союзников: %d", v.Mates)
	}
	names := map[string]bool{}
	for _, note := range v.Team {
		if strings.HasPrefix(note.Text, "госзаказ") {
			names[note.Name] = true
		}
	}
	if len(names) != 2 {
		t.Fatalf("в журнале должны быть оба игрока: %v", names)
	}
	// Приказ хоста виден его союзнику, но не противнику.
	h.Send(sim.Command{Kind: sim.CmdPosture, Int: 0})
	waitFor(t, "приказ хоста у союзника", func() bool {
		av := ally.View()
		if av == nil {
			return false
		}
		for _, note := range av.Team {
			if note.Name == "Хозяин" {
				return true
			}
		}
		return false
	})
	for _, note := range u2.View().Team {
		if note.Name == "Хозяин" {
			t.Fatal("противник видит чужой журнал команды")
		}
	}
}
