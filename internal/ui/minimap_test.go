package ui

import (
	"testing"
	"time"
)

func TestMmSizeFitsAboveInfoCard(t *testing.T) {
	const aspect = 470.0 / 383
	for _, h := range []int{720, 810, 900, 1080, 1440, 2160} {
		w, mh := mmSize(h, aspect)
		if w > infoW-2*mmPad {
			t.Errorf("H=%d: ширина %d шире панели справа", h, w)
		}
		bottom := topH + 6 + mh + 2*mmPad
		if cardTop := h - infoH - 8; bottom > cardTop {
			t.Errorf("H=%d: миникарта заходит на карточку объекта (низ %d, карточка с %d)", h, bottom, cardTop)
		}
		if d := float64(w)/float64(mh) - aspect; d > 0.02 || d < -0.02 {
			t.Errorf("H=%d: пропорции %dx%d", h, w, mh)
		}
	}
	if w, _ := mmSize(720, aspect); w < 240 {
		t.Errorf("на минимальном экране миникарта слишком мала: %d", w)
	}
}

func TestMinimapMarks(t *testing.T) {
	var m miniMap
	now := time.Now()
	for i := 0; i < mmMarkMax+5; i++ {
		m.addMark(float64(i), 0, now)
	}
	if len(m.marks) != mmMarkMax {
		t.Fatalf("отметок %d, нужно не больше %d", len(m.marks), mmMarkMax)
	}
	if m.marks[0].x != 5 {
		t.Errorf("старые отметки должны вытесняться первыми, первая x=%v", m.marks[0].x)
	}
	m.marks[0].at = now.Add(-mmMarkLife - time.Second)
	if got := len(m.liveMarks(now)); got != mmMarkMax-1 {
		t.Errorf("живых отметок %d, ожидалось %d", got, mmMarkMax-1)
	}
	if got := len(m.liveMarks(now.Add(mmMarkLife + time.Second))); got != 0 {
		t.Errorf("через %v отметки должны погаснуть, осталось %d", mmMarkLife, got)
	}
}
