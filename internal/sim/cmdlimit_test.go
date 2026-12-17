package sim

import (
	"strings"
	"testing"

	"github.com/exrise/droneebla/internal/data"
)

// Приказы с чрезмерным числом точек, чисел или длинными строками отклоняются, обычные проходят.
func TestCommandSizeLimits(t *testing.T) {
	w := newTestWorld(t)
	big := make([]Pt, MaxCmdPts+1)
	for _, c := range []Command{
		{Kind: CmdFort, Side: data.RU, Pts: big},
		{Kind: CmdAlloc, Side: data.RU, Vals: make([]float64, MaxCmdVals+1)},
		{Kind: CmdOrderAdd, Side: data.RU, Item: strings.Repeat("x", MaxCmdText+1)},
		{Kind: CmdOrderAdd, Side: data.RU, Text: strings.Repeat("я", MaxCmdText+1)},
	} {
		if e := w.apply(c); e != "слишком большой приказ" {
			t.Errorf("приказ %s: ожидался отказ по размеру, а вышло %q", c.Kind, e)
		}
	}
	// Обычные приказы не задеты: четыре доли и разумное число точек.
	if e := w.apply(Command{Kind: CmdAlloc, Side: data.RU, Vals: []float64{1, 1, 1, 1}}); e != "" {
		t.Errorf("обычное распределение отклонено: %q", e)
	}
	if e := w.apply(Command{Kind: CmdFort, Side: data.RU, Pts: make([]Pt, MaxCmdPts)}); strings.Contains(e, "слишком большой") {
		t.Errorf("приказ на пределе размера отклонён по размеру: %q", e)
	}
}
