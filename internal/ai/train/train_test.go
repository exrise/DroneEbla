package train

import (
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/exrise/droneebla/internal/data"
)

func sortedCopy(l []string) []string {
	c := append([]string(nil), l...)
	sort.Strings(c)
	return c
}

// listIDs — состав списка без чисел после двоеточия (мутации могут менять количество, но не состав).
func listIDs(l []string) []string {
	var out []string
	for _, s := range l {
		if i := strings.LastIndexByte(s, ':'); i >= 0 {
			s = s[:i]
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// Мутации не выходят за границы и не меняют состав списков.
func TestMutateKeepsBounds(t *testing.T) {
	env := loadEnv(t)
	rng := rand.New(rand.NewSource(1))
	for s := 0; s < 2; s++ {
		base := env.Cat.AI.Sides[data.SideKeys[s]]
		sp := NewSpace(base)
		c := base
		for i := 0; i < 300; i++ {
			c = Mutate(rng, c, sp, 0.3, 0.6)
			if i%7 == 0 {
				c = Crossover(rng, c, Mutate(rng, base, sp, 0.3, 0.6))
			}
			g := geneOf(&c)
			for _, n := range g.nums {
				if lo, ok := sp.lo[n.name]; ok && (*n.p < lo-1e-9 || *n.p > sp.hi[n.name]+1e-9) {
					t.Fatalf("%s=%v вне [%v, %v]", n.name, *n.p, lo, sp.hi[n.name])
				}
			}
			for _, n := range g.ints {
				if lo, ok := sp.lo[n.name]; ok && (float64(*n.p) < lo || float64(*n.p) > sp.hi[n.name]) {
					t.Fatalf("%s=%v вне границ", n.name, *n.p)
				}
			}
		}
		gb, gc := geneOf(&base), geneOf(&c)
		for i := range gb.lists {
			a, b := listIDs(*gb.lists[i].p), listIDs(*gc.lists[i].p)
			if strings.Join(a, ",") != strings.Join(b, ",") {
				t.Fatalf("состав списка %s изменился", gb.lists[i].name)
			}
		}
		for i := range gb.maps {
			if len(*gb.maps[i].p) != len(*gc.maps[i].p) {
				t.Fatalf("набор ключей %s изменился", gb.maps[i].name)
			}
			for k, v := range *gb.maps[i].p {
				if (v == 0) != ((*gc.maps[i].p)[k] == 0) {
					t.Fatalf("%s[%s]: ноль стал ненулём или наоборот", gb.maps[i].name, k)
				}
			}
		}
		if !sort.Float64sAreSorted(*gc.fund) {
			t.Fatal("fund_levels не по возрастанию")
		}
		if len(Diff(base, c)) == 0 {
			t.Fatal("мутант не отличается от исходной настройки")
		}
	}
}

// Исходная настройка не меняется при мутации (Clone глубокий).
func TestMutateDoesNotTouchParent(t *testing.T) {
	env := loadEnv(t)
	base := env.Cat.AI.Sides["ru"]
	before := Clone(base)
	rng := rand.New(rand.NewSource(2))
	for i := 0; i < 50; i++ {
		Mutate(rng, base, NewSpace(base), 0.5, 0.5)
	}
	if d := Diff(before, base); len(d) != 0 {
		t.Fatalf("родитель изменился: %v", d)
	}
}

// Мусорные правки от модели отбрасываются, нормальные — применяются с обрезкой по границам.
func TestApplyChanges(t *testing.T) {
	env := loadEnv(t)
	base := env.Cat.AI.Sides["ua"]
	sp := NewSpace(base)
	out, n := ApplyChanges(base, sp, []Change{
		{Field: "нет_такого", Value: 5},
		{Field: "strike_weights", Key: "нет_такого", Value: 5},
		{Field: "orders", Key: "нет_такого", Value: 0},
		{Field: "salvo_base", Value: 1e9},      // обрежется по верхней границе
		{Field: "war_posture", Value: 7},       // обрежется до 2
		{Field: "strike_every_min", Value: -3}, // обрежется до нижней границы
		{Field: "min_salvo_frac", Value: 0.2},
		{Field: "research", Key: "ua_leleka", Value: 0}, // в начало списка
	})
	if n != 5 {
		t.Fatalf("применено %d правок, ожидалось 5", n)
	}
	g := geneOf(&out)
	for _, f := range g.nums {
		if f.name == "salvo_base" && *f.p != sp.hi["salvo_base"] {
			t.Fatalf("salvo_base=%v, ожидалась верхняя граница %v", *f.p, sp.hi["salvo_base"])
		}
		if f.name == "strike_every_min" && *f.p != sp.lo["strike_every_min"] {
			t.Fatalf("strike_every_min=%v", *f.p)
		}
	}
	if out.WarPosture != 2 {
		t.Fatalf("war_posture=%d", out.WarPosture)
	}
	if out.Research[0] != "ua_leleka" || strings.Join(sortedCopy(out.Research), ",") != strings.Join(sortedCopy(base.Research), ",") {
		t.Fatalf("исследования: %v", out.Research)
	}
}

// Файл best_ai.json читается обычным загрузчиком каталога и проходит проверку.
func TestBestFileLoads(t *testing.T) {
	env := loadEnv(t)
	tr := NewTrainer(env, Config{Pop: 4, Games: 1, Days: 1, Workers: 1, Seed: 1})
	rng := rand.New(rand.NewSource(3))
	var c [2]data.AISide
	for s := range c {
		c[s] = Mutate(rng, tr.base[s], tr.sp[s], 0.3, 0.4)
	}
	b, err := tr.BestFile(c)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ai.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for s := 0; s < 2; s++ {
		if d := Diff(c[s], cat.AI.Sides[data.SideKeys[s]]); len(d) != 0 {
			t.Fatalf("после загрузки отличия: %v", d)
		}
	}
	// Остальные поля (коридоры и т. п.) не потерялись.
	if len(cat.AI.Sides["ua"].Corridors) != len(env.Cat.AI.Sides["ua"].Corridors) {
		t.Fatal("потеряны коридоры")
	}
}

// Небольшое обучение целиком: поколения, чекпойнт, продолжение, финальная проверка, отчёт, пригодный ai.json.
func TestTrainEndToEnd(t *testing.T) {
	if os.Getenv("TRAIN_E2E") == "" {
		t.Skip("долго (≈5 мин): включается переменной TRAIN_E2E=1")
	}
	env := loadEnv(t)
	dir := t.TempDir()
	cfg := Config{Pop: 4, Games: 2, Days: 1, Workers: 4, Hours: 0.05, Seed: 5, W: DefaultWeights(), Out: dir,
		FinalGames: 2, Logf: t.Logf}
	tr := NewTrainer(env, cfg)
	if err := tr.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tr.State().Gen < 1 {
		t.Fatalf("не прошло ни одного поколения")
	}
	for _, f := range []string{"best_ai.json", "checkpoint.json", "history.csv", "report.md"} {
		if st, err := os.Stat(filepath.Join(dir, f)); err != nil || st.Size() == 0 {
			t.Fatalf("нет файла %s: %v", f, err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "best_ai.json"))
	d2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(d2, "ai.json"), b, 0o644)
	if _, err := data.Load(d2); err != nil {
		t.Fatal(err)
	}
	gens := tr.State().Gen
	// продолжение
	cfg.Resume = true
	cfg.Hours = 0.03
	tr2 := NewTrainer(env, cfg)
	if err := tr2.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tr2.State().Gen <= gens {
		t.Logf("после продолжения поколений не прибавилось (%d → %d): бюджет мог не позволить", gens, tr2.State().Gen)
	}
}

// Обучение одной стороны: вторая остаётся исходной, в best_ai.json она не меняется.
func TestTrainOneSide(t *testing.T) {
	if os.Getenv("TRAIN_E2E") == "" {
		t.Skip("долго: включается переменной TRAIN_E2E=1")
	}
	env := loadEnv(t)
	dir := t.TempDir()
	cfg := Config{Pop: 4, Games: 2, Days: 1, Workers: 2, Hours: 0.04, Seed: 9, W: DefaultWeights(), Out: dir,
		FinalGames: 2, Train: [2]bool{false, true}, Logf: t.Logf}
	tr := NewTrainer(env, cfg)
	if err := tr.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tr.State().Gen < 1 || len(tr.State().Pop[0]) != 0 {
		t.Fatalf("gen=%d, популяция РФ=%d", tr.State().Gen, len(tr.State().Pop[0]))
	}
	b, _ := os.ReadFile(filepath.Join(dir, "best_ai.json"))
	d2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(d2, "ai.json"), b, 0o644)
	cat, err := data.Load(d2)
	if err != nil {
		t.Fatal(err)
	}
	if d := Diff(env.Cat.AI.Sides["ru"], cat.AI.Sides["ru"]); len(d) != 0 {
		t.Fatalf("РФ не должна меняться: %v", d)
	}
}
