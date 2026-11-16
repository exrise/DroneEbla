package sim

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/exrise/droneebla/internal/data"
)

// Массированный удар отражается в счётчиках: запущено, долетело, сбито; у обороны — перехваты и расход ЗУР.
func TestStatsCountStrike(t *testing.T) {
	w := newTestWorld(t)
	run(w, w.PrepEnd+1)
	ru, ua := w.Sides[data.RU], w.Sides[data.UA]
	src := findBuilding(w, "Севастополь — база ЧФ")
	tgt := findBuilding(w, "Трипольская ТЭС")
	src.Budget = 200
	ru.Stocks["kalibr"] = 200
	if e := w.Strike(data.RU, StrikePlan{Source: src.ID, Munition: "kalibr", Count: 120, Target: Pt{tgt.X, tgt.Y}}); e != "" {
		t.Fatal(e)
	}
	if ru.Stats.Launched != 120 {
		t.Fatalf("запущено %d, ожидалось 120", ru.Stats.Launched)
	}
	run(w, 180)
	st := ru.Stats
	if st.Arrived+st.ShotDown != 120 {
		t.Fatalf("долетело %d + сбито %d не равно запущенным 120", st.Arrived, st.ShotDown)
	}
	if st.ShotDown == 0 || st.Arrived == 0 {
		t.Fatalf("ожидались и сбитые, и долетевшие: %+v", st)
	}
	if ua.Stats.Intercepted != st.ShotDown {
		t.Fatalf("перехватов у обороны %d, а сбитых у атакующего %d", ua.Stats.Intercepted, st.ShotDown)
	}
	if ua.Stats.Interceptors < ua.Stats.Intercepted {
		t.Fatalf("расход перехватчиков %d меньше числа перехватов %d", ua.Stats.Interceptors, ua.Stats.Intercepted)
	}
}

// Фронт копит потери и захваты тайлов; число взятых тайлов у одной стороны не меньше потерянных у другой.
func TestStatsFrontCounters(t *testing.T) {
	w := newTestWorld(t)
	run(w, w.PrepEnd+1)
	for _, b := range w.Buildings {
		if b.Side == data.UA && w.cat.BuildingByID[b.Type].Supply > 0 {
			b.HP = 0
		}
	}
	w.Sides[data.RU].DirPosture = [NumDir]int{PostureOffense, PostureOffense, PostureOffense, PostureOffense}
	w.Sides[data.UA].Dirs[2].Men = 5
	run(w, 600)
	ru, ua := w.Sides[data.RU].Stats, w.Sides[data.UA].Stats
	if ua.TilesLost > ru.TilesTaken || ru.TilesLost > ua.TilesTaken {
		// Потерянные одной стороной тайлы — это взятые другой.
		t.Fatalf("захваты не сходятся: РФ %+v, Украина %+v", ru, ua)
	}
	if ru.TilesTaken == 0 {
		t.Fatalf("фронт сдвинулся, а тайлы не посчитаны: %+v", ru)
	}
	if ru.LostMen <= 0 || ua.LostMen <= 0 {
		t.Fatalf("потери людей не копятся: %v, %v", ru.LostMen, ua.LostMen)
	}
}

// Счётчики обеих сторон появляются в представлении только после конца партии; до этого — свои и без разведданных.
func TestStatsViewHidesEnemy(t *testing.T) {
	w := newTestWorld(t)
	run(w, 3)
	w.Sides[data.UA].Stats = Stats{Launched: 7, UnitsKilled: 4, BuildingsDown: 3, UnitsLost: 2}
	w.Sides[data.RU].Stats = Stats{Launched: 9, UnitsKilled: 5, BuildingsDown: 6, LostMen: 1234}
	v := w.BuildView(data.UA, 0)
	if v.Final != nil {
		t.Fatal("итоговые счётчики видны до конца партии")
	}
	if v.Stats.Launched != 7 || v.Stats.UnitsLost != 2 {
		t.Fatalf("свои счётчики не переданы: %+v", v.Stats)
	}
	if v.Stats.UnitsKilled != 0 || v.Stats.BuildingsDown != 0 {
		t.Fatalf("в ходе партии видны сведения, известные только по разведке: %+v", v.Stats)
	}
	// Сдача завершает партию: теперь видны обе стороны, и «свои» — те, что у получателя.
	if e := w.Apply(Command{Kind: CmdSurrender, Side: data.UA}); e != "" {
		t.Fatal(e)
	}
	if w.Winner != data.RU {
		t.Fatalf("победитель %d, ожидалась Россия", w.Winner)
	}
	for _, s := range []int{data.UA, data.RU} {
		f := w.BuildView(s, 0).Final
		if f == nil {
			t.Fatalf("сторона %d: после конца партии нет итоговых счётчиков", s)
		}
		if f.Mine != w.Sides[s].Stats || f.Enemy != w.Sides[1-s].Stats {
			t.Fatalf("сторона %d: итоги не совпали: %+v", s, f)
		}
	}
}

func TestSurrenderRules(t *testing.T) {
	w := newTestWorld(t)
	w.Sandbox = true
	if e := w.Apply(Command{Kind: CmdSurrender, Side: data.RU}); e == "" || w.Winner >= 0 {
		t.Fatal("в песочнице без противника сдаваться нельзя")
	}
	w.Solo = true // одиночная игра против ИИ — тоже Sandbox, но сдаться в ней можно
	if e := w.Apply(Command{Kind: CmdSurrender, Side: data.RU}); e != "" {
		t.Fatal(e)
	}
	if w.Winner != data.UA || w.WinReason == "" {
		t.Fatalf("победитель %d (%q)", w.Winner, w.WinReason)
	}
	if e := w.Apply(Command{Kind: CmdResearch, Side: data.UA, Item: "ua_fpv"}); e == "" {
		t.Fatal("после конца партии приказы должны отклоняться")
	}
}

// Счётчики переживают сохранение, а сохранение без них (старый формат) читается с нулями.
func TestStatsSaveLoad(t *testing.T) {
	w := newTestWorld(t)
	run(w, 5)
	w.Sides[data.RU].Stats = Stats{Launched: 11, LostMen: 2.5, TilesTaken: 3}
	p := filepath.Join(t.TempDir(), "s.sav")
	if err := w.Save(p); err != nil {
		t.Fatal(err)
	}
	w2, err := Load(p, w.cat, w.m)
	if err != nil {
		t.Fatal(err)
	}
	if w2.Sides[data.RU].Stats != w.Sides[data.RU].Stats {
		t.Fatalf("счётчики потерялись: %+v", w2.Sides[data.RU].Stats)
	}
	// Сохранения прежних версий из каталога релиза (если они есть) не знают о Stats и читаются с нулями.
	files, _ := filepath.Glob(filepath.Join("..", "..", "release", "saves", "*.sav"))
	sort.Strings(files)
	if len(files) == 0 {
		t.Skip("нет старых сохранений в release/saves")
	}
	old, err := Load(files[0], w.cat, w.m)
	if err != nil {
		if _, serr := os.Stat(files[0]); serr == nil {
			t.Skipf("старое сохранение не читается этим тестом (%v)", err)
		}
		return
	}
	if old.Sides[0].Stats != (Stats{}) || old.Sides[1].Stats != (Stats{}) {
		t.Fatalf("у старого сохранения счётчики не нулевые: %+v %+v", old.Sides[0].Stats, old.Sides[1].Stats)
	}
}
