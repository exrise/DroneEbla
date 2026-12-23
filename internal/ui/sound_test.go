package ui

import (
	"slices"
	"testing"

	"github.com/exrise/droneebla/internal/sim"
)

func TestSoundCues(t *testing.T) {
	var c soundCues
	v := &sim.View{Time: 10, Projs: []sim.ProjView{{ID: 1, Side: 1}}, Events: []sim.Event{{ID: 5, Level: 2}}}
	if got := c.update(v); got != nil {
		t.Fatalf("при входе в партию тишина, а не %v", got)
	}
	if got := c.update(v); got != nil {
		t.Fatalf("без новостей тишина, а не %v", got)
	}
	v = &sim.View{Time: 11,
		Projs:  []sim.ProjView{{ID: 1, Side: 1}, {ID: 2, Side: 0}, {ID: 3, Side: 1}},
		Events: []sim.Event{{ID: 5, Level: 2}, {ID: 6, Level: 1}, {ID: 7, Kind: sim.EventHit}}}
	want := []soundKind{sndMessage, sndAlarm, sndLaunch, sndBoom}
	if got := c.update(v); !slices.Equal(got, want) {
		t.Fatalf("сигналы %v, ждали %v", got, want)
	}
	// Смена стороны и загрузка более раннего сохранения не озвучиваются.
	v = &sim.View{Time: 11, Side: 1, Events: []sim.Event{{ID: 9, Level: 2}}}
	if got := c.update(v); got != nil {
		t.Fatalf("после смены стороны тишина, а не %v", got)
	}
	v = &sim.View{Time: 3, Side: 1, Events: []sim.Event{{ID: 2, Level: 2}}}
	if got := c.update(v); got != nil {
		t.Fatalf("после загрузки тишина, а не %v", got)
	}
	v.Events = append(v.Events, sim.Event{ID: 3, Level: 1})
	if got := c.update(v); !slices.Equal(got, []soundKind{sndMessage}) {
		t.Fatalf("после загрузки новое событие слышно: %v", got)
	}
}

func TestSynthSounds(t *testing.T) {
	for k := soundKind(0); k < sndCount; k++ {
		s := synth(k)
		peak := 0.0
		for _, x := range s {
			peak = max(peak, x, -x)
		}
		if len(s) == 0 || peak < 0.05 || peak > 1 {
			t.Errorf("звук %d: длина %d, пик %.2f", k, len(s), peak)
		}
	}
}
