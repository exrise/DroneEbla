package ai

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"math"
	"sort"
	"testing"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
)

// Одинаковое зерно мира и ботов даёт одинаковую партию: порядок обхода не зависит от случайного
// порядка ключей map, поэтому баг из журнала можно воспроизвести, а настройки ботов честно сравнить.
func TestDeterministicReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("долгий прогон партии")
	}
	const hours = 48
	a := replayDigests(t, hours)
	b := replayDigests(t, hours)
	if len(a) != len(b) {
		t.Fatalf("партии разной длины: %d и %d часов", len(a), len(b))
	}
	for h := range a {
		if a[h] != b[h] {
			t.Fatalf("партии разошлись на %d-м игровом часе", h+1)
		}
	}
}

// replayDigests проигрывает партию «ИИ против ИИ» с фиксированным зерном и возвращает отпечатки состояния по часам.
func replayDigests(t *testing.T, hours int) []string {
	t.Helper()
	w := newWorld(t)
	w.Seed = 42
	w.Attach(w.Catalog(), w.Map())
	w.Solo = false
	w.StartPlacement()
	bots := [2]*AI{New(w.Catalog(), data.RU), New(w.Catalog(), data.UA)}
	for s := range bots {
		bots[s].Place(w)
	}
	var out []string
	strikes := false
	for k := 1; k <= hours*60 && w.Winner < 0; k++ {
		w.Step(1)
		for s := range bots {
			bots[s].Tick(w)
		}
		strikes = strikes || len(w.Projs) > 0
		if k%60 == 0 {
			out = append(out, worldDigest(w))
		}
	}
	// Проверка имеет смысл, только если партия дошла до войны: удары, перехваты, фронт.
	if w.Time < w.PrepEnd+12*60 || !strikes {
		t.Fatalf("прогон не дошёл до войны: время %.0f мин, конец подготовки %.0f, удары %v", w.Time, w.PrepEnd, strikes)
	}
	return out
}

// worldDigest — отпечаток существенного состояния мира; карты обходятся по отсортированным ключам.
func worldDigest(w *sim.World) string {
	h := sha256.New()
	f := func(format string, args ...any) { fmt.Fprintf(h, format, args...) }
	f("t=%v win=%d|", w.Time, w.Winner)
	h.Write(w.Owner)
	h.Write(w.Fort)
	writeF32(h, w.Pressure)

	bids := make([]uint32, 0, len(w.Buildings))
	for id := range w.Buildings {
		bids = append(bids, id)
	}
	sort.Slice(bids, func(i, j int) bool { return bids[i] < bids[j] })
	for _, id := range bids {
		b := w.Buildings[id]
		f("b%d %s %d %v %v|", id, b.Type, b.Side, b.HP, b.Built)
	}
	uids := make([]uint32, 0, len(w.Units))
	for id := range w.Units {
		uids = append(uids, id)
	}
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	for _, id := range uids {
		u := w.Units[id]
		f("u%d %s %d %v %v %v %d %v|", id, u.Type, u.Side, u.X, u.Y, u.HP, u.State, u.Ready)
	}
	pids := make([]uint32, 0, len(w.Projs))
	for id := range w.Projs {
		pids = append(pids, id)
	}
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })
	for _, id := range pids {
		p := w.Projs[id]
		f("p%d %s %v %v|", id, p.Munition, p.X, p.Y)
	}
	for s, sd := range w.Sides {
		f("s%d res=%v mor=%v ppl=%v dirs=", s, sd.Res, sd.Morale, sd.People)
		for _, d := range sd.Dirs {
			f("%v/%v/%v/%v;", d.Men, d.Armor, d.Artillery, d.FPVPow)
		}
		keys := make([]string, 0, len(sd.Stocks))
		for k := range sd.Stocks {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			f("%s=%v;", k, sd.Stocks[k])
		}
		kids := make([]uint32, 0, len(sd.Known))
		for id := range sd.Known {
			kids = append(kids, id)
		}
		sort.Slice(kids, func(i, j int) bool { return kids[i] < kids[j] })
		for _, id := range kids {
			c := sd.Known[id]
			f("k%d %v %v %v;", id, c.X, c.Y, c.Seen)
		}
		f("res=%s ev=%d|", sd.Research, len(sd.Events))
		if n := len(sd.Events); n > 0 {
			f("%s|", sd.Events[n-1].Text)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func writeF32(h hash.Hash, v []float32) {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	h.Write(b)
}
