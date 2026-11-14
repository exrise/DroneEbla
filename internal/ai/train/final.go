package train

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/exrise/droneebla/internal/data"
)

// Series — итоги серии партий одной настройки против опорной (исходной) на одних и тех же сидах.
type Series struct {
	Name string
	Agg  Agg
	Days float64
}

func (s Series) mean() float64 {
	if s.Agg.Games == 0 {
		return 0
	}
	return s.Agg.Score / float64(s.Agg.Games)
}

// Final — итоги финальной проверки на свежих сидах.
type Final struct {
	Games   int
	Base    [2]Series   // исходная против исходной, с точки зрения РФ и УА
	Cand    [2][]Series // кандидаты стороны против исходной противоположной
	CandCfg [2][]data.AISide
	Pick    [2]int // индекс выбранного кандидата, -1 — оставлена исходная настройка
	Chosen  [2]data.AISide
	Cross   [2]Series // выбранные против выбранных
}

func aggregate(name string, rs []*Result, s int, w Weights) Series {
	ser := Series{Name: name}
	for _, r := range rs {
		if r == nil {
			continue
		}
		ser.Agg.add(w, *r, s, false)
		ser.Days += r.Days
	}
	return ser
}

// finalCheck сравнивает лучших кандидатов с исходной настройкой на свежих сидах и выбирает победителей.
func (t *Trainer) finalCheck(ctx context.Context) (*Final, error) {
	F := t.cfg.FinalGames
	if F <= 0 {
		return nil, nil
	}
	fin := &Final{Games: F}
	seed := t.cfg.Seed + 10_000_000
	var specs []spec
	type ref struct{ kind, side, cand, from int }
	var refs []ref
	for i := 0; i < F; i++ {
		specs = append(specs, spec{cfgs: [2]data.AISide{t.base[0], t.base[1]}, seed: seed + int64(i)})
		refs = append(refs, ref{kind: 0})
	}
	for s := 0; s < 2; s++ {
		n := min(3, len(t.st.Pop[s]))
		for c := 0; c < n; c++ {
			in := t.st.Pop[s][c]
			fin.CandCfg[s] = append(fin.CandCfg[s], in.Cfg)
			for i := 0; i < F; i++ {
				sp := spec{seed: seed + int64(i)}
				sp.cfgs[s], sp.cfgs[1-s] = in.Cfg, t.base[1-s]
				specs = append(specs, sp)
				refs = append(refs, ref{kind: 1, side: s, cand: c})
			}
		}
	}
	t.cfg.Logf("финальная проверка: %d партий на свежих сидах", len(specs))
	res := t.runMatches(ctx, specs, t.cfg.Days)
	if ctx.Err() != nil {
		return nil, ErrInterrupted
	}
	var baseRes []*Result
	var cand [2][][]*Result
	for s := 0; s < 2; s++ {
		cand[s] = make([][]*Result, len(fin.CandCfg[s]))
	}
	for i, r := range res {
		switch rf := refs[i]; rf.kind {
		case 0:
			baseRes = append(baseRes, r)
		case 1:
			cand[rf.side][rf.cand] = append(cand[rf.side][rf.cand], r)
		}
	}
	for s := 0; s < 2; s++ {
		fin.Base[s] = aggregate("исходная против исходной", baseRes, s, t.cfg.W)
		for c := range fin.CandCfg[s] {
			name := fmt.Sprintf("#%d (%s)", t.st.Pop[s][c].ID, t.st.Pop[s][c].Origin)
			fin.Cand[s] = append(fin.Cand[s], aggregate(name, cand[s][c], s, t.cfg.W))
		}
		fin.Pick[s] = -1
		fin.Chosen[s] = t.base[s]
		best := fin.Base[s].mean()
		for c, ser := range fin.Cand[s] {
			if ser.Agg.Games > 0 && ser.mean() > best {
				best, fin.Pick[s], fin.Chosen[s] = ser.mean(), c, fin.CandCfg[s][c]
			}
		}
	}
	// выбранные друг против друга — на других сидах, чтобы не мерить на тех же, по которым выбирали
	if fin.Pick[0] >= 0 || fin.Pick[1] >= 0 {
		var cs []spec
		n := max(2, F/2)
		for i := 0; i < n; i++ {
			cs = append(cs, spec{cfgs: [2]data.AISide{fin.Chosen[0], fin.Chosen[1]}, seed: seed + 500 + int64(i)})
		}
		cr := t.runMatches(ctx, cs, t.cfg.Days)
		if ctx.Err() == nil {
			for s := 0; s < 2; s++ {
				fin.Cross[s] = aggregate("выбранные друг против друга", cr, s, t.cfg.W)
			}
		}
	}
	return fin, nil
}

// ---- отчёт ----

func (s Series) row() string {
	a := s.Agg
	if a.Games == 0 {
		return "| " + s.Name + " | — | | | | | | |"
	}
	g := float64(a.Games)
	return fmt.Sprintf("| %s | %d | %.1f | %d / %d / %d | %+.2f | %+.2f | %+.2f | %.0f%% |",
		s.Name, a.Games, a.Score/g, a.Wins, a.Games-a.Wins-a.Losses, a.Losses, a.Terr/g, a.Ind/g, a.Men/g, pctOf(a.Reached, a.Sent))
}

const tableHead = "| Настройка | Партий | Оценка | Побед / ничьих / поражений | Сдвиг тайлов, п.п. | Здания (разн.) | Люди (разн.) | Долетело |\n|---|---|---|---|---|---|---|---|\n"

func (t *Trainer) writeReport(fin *Final, interrupted bool) error {
	chosen := t.currentBest()
	if fin != nil {
		chosen = fin.Chosen
	}
	if err := t.writeBest(chosen); err != nil {
		return err
	}
	var b strings.Builder
	h := t.st.History
	fmt.Fprintf(&b, "# Отчёт об обучении ботов\n\nДата: %s. Обучалось %.1f ч, поколений: %d. Популяция %d на сторону, партий на особь %d, суток в партии %d, потоков %d.\n\n",
		time.Now().Format("2006-01-02 15:04"), t.st.Elapsed/3600, t.st.Gen, t.cfg.Pop, t.cfg.Games, t.cfg.Days, t.cfg.Workers)
	if interrupted {
		b.WriteString("**Обучение было прервано, финальная проверка не проводилась.** Файл `best_ai.json` собран по оценкам обучения (шумным), перед использованием проверьте его сами.\n\n")
	}
	if len(h) > 0 {
		first, last := h[0], h[len(h)-1]
		fmt.Fprintf(&b, "## Ход обучения\n\nСредняя оценка популяции против **исходной** настройки: РФ %.1f → %.1f, УА %.1f → %.1f (поколения 0 → %d). Подробности в `history.csv`.\n\n",
			first.BaseScore[0], last.BaseScore[0], first.BaseScore[1], last.BaseScore[1], last.Gen)
	}
	if fin != nil {
		fmt.Fprintf(&b, "## Финальная проверка (%d партий на сторону, свежие сиды)\n\nОценка: победа ±%.0f, сдвиг доли тайлов, сохранность зданий, люди на фронте, мораль. Кандидаты играют против **исходной** настройки противника.\n\n", fin.Games, t.cfg.W.Win)
		for s := 0; s < 2; s++ {
			fmt.Fprintf(&b, "### %s\n\n%s%s\n", map[int]string{0: "Россия", 1: "Украина"}[s], tableHead, fin.Base[s].row())
			for _, c := range fin.Cand[s] {
				b.WriteString(c.row() + "\n")
			}
			if fin.Pick[s] >= 0 {
				fmt.Fprintf(&b, "\nВыбрана настройка %s: оценка %.1f против %.1f у исходной.\n\n", fin.Cand[s][fin.Pick[s]].Name, fin.Cand[s][fin.Pick[s]].mean(), fin.Base[s].mean())
			} else {
				b.WriteString("\nНи один кандидат не превзошёл исходную настройку — оставлена исходная.\n\n")
			}
		}
		if fin.Cross[0].Agg.Games > 0 {
			fmt.Fprintf(&b, "### Выбранные против выбранных\n\n%s%s\n%s\n\n", tableHead, fin.Cross[0].row(), fin.Cross[1].row())
		}
		b.WriteString("Замечание: выбор победителя и таблица сделаны по одним сидам, поэтому оценка выбранной настройки слегка завышена; независимая проверка — «выбранные против выбранных».\n\n")
	}
	b.WriteString("## Что изменилось по сравнению с исходной настройкой\n\n")
	for s := 0; s < 2; s++ {
		fmt.Fprintf(&b, "### %s\n\n", map[int]string{0: "Россия", 1: "Украина"}[s])
		d := Diff(t.base[s], chosen[s])
		if len(d) == 0 {
			b.WriteString("Без изменений.\n\n")
			continue
		}
		for _, l := range d {
			b.WriteString("- " + l + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("## Как использовать\n\nФайл `best_ai.json` имеет тот же формат, что `data/ai.json` рядом с игрой. Скопируйте его вместо `ai.json` (старый сохраните) — играть можно без Ollama.\n")
	return os.WriteFile(filepath.Join(t.cfg.Out, "report.md"), []byte(b.String()), 0o644)
}

// Diff перечисляет отличия настроек b от a.
func Diff(a, b data.AISide) []string {
	a, b = Clone(a), Clone(b)
	ga, gb := geneOf(&a), geneOf(&b)
	var out []string
	for i := range ga.nums {
		if *ga.nums[i].p != *gb.nums[i].p {
			out = append(out, fmt.Sprintf("`%s`: %.4g → %.4g", ga.nums[i].name, *ga.nums[i].p, *gb.nums[i].p))
		}
	}
	for i := range ga.ints {
		if *ga.ints[i].p != *gb.ints[i].p {
			out = append(out, fmt.Sprintf("`%s`: %d → %d", ga.ints[i].name, *ga.ints[i].p, *gb.ints[i].p))
		}
	}
	for i := range ga.maps {
		keys := map[string]bool{}
		for k := range *ga.maps[i].p {
			keys[k] = true
		}
		for k := range *gb.maps[i].p {
			keys[k] = true
		}
		var ks []string
		for k := range keys {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			x, y := (*ga.maps[i].p)[k], (*gb.maps[i].p)[k]
			if x != y {
				out = append(out, fmt.Sprintf("`%s[%s]`: %.4g → %.4g", ga.maps[i].name, k, x, y))
			}
		}
	}
	for i := range ga.lists {
		x, y := *ga.lists[i].p, *gb.lists[i].p
		if strings.Join(x, ",") != strings.Join(y, ",") {
			out = append(out, fmt.Sprintf("`%s`: порядок/числа изменены, начало теперь: %s", ga.lists[i].name, strings.Join(y[:min(6, len(y))], ", ")))
		}
	}
	if fmt.Sprint(*ga.fund) != fmt.Sprint(*gb.fund) {
		out = append(out, fmt.Sprintf("`fund_levels`: %v → %v", *ga.fund, *gb.fund))
	}
	for i := range *ga.build {
		if i >= len(*gb.build) {
			break
		}
		x, y := (*ga.build)[i], (*gb.build)[i]
		if x.Max != y.Max || x.MinMoney != y.MinMoney {
			out = append(out, fmt.Sprintf("`build[%s]`: max %d → %d, min_money %.0f → %.0f", x.Type, x.Max, y.Max, x.MinMoney, y.MinMoney))
		}
	}
	return out
}
