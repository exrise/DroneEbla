package train

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/exrise/droneebla/internal/data"
)

// Agg — накопленные показатели особи за несколько партий.
type Agg struct {
	Games, Wins, Losses    int
	Score, Terr, Ind, Men  float64
	Reached, Sent, Strikes int
	BaseGames              int     // партий против исходной настройки
	BaseScore              float64 // сумма оценок в них
}

func (a *Agg) add(w Weights, r Result, s int, vsBase bool) float64 {
	sc := w.Score(r, s)
	a.Games++
	a.Score += sc
	a.Terr += r.Terr(s)
	a.Ind += r.IndDiff(s)
	a.Men += r.MenDiff(s)
	a.Reached += r.Stats[s].Reached
	a.Sent += r.Stats[s].Sent
	a.Strikes += r.Stats[s].Strikes
	switch r.Winner {
	case s:
		a.Wins++
	case 1 - s:
		a.Losses++
	}
	if vsBase {
		a.BaseGames++
		a.BaseScore += sc
	}
	return sc
}

// Individual — одна настройка бота в популяции.
type Individual struct {
	ID     int
	Born   int // поколение появления
	Origin string
	Cfg    data.AISide
	Fit    float64
	Rated  bool
	Last   Agg // итоги прошлого поколения

	cur Agg
}

// GenRecord — строка истории обучения.
type GenRecord struct {
	Gen        int
	ElapsedMin float64
	GenSec     float64
	Best, Mean [2]float64
	BaseScore  [2]float64 // средняя оценка популяции в партиях против исходной настройки
	Wins       [2]int
	Draws      int
	Games      int
}

// State — всё, что нужно для продолжения обучения.
type State struct {
	Gen     int
	NextID  int
	Pop     [2][]*Individual
	HoF     [2][]*Individual
	History []GenRecord
	Elapsed float64 // секунд обучения до последнего чекпойнта
}

// Config — параметры обучения.
type Config struct {
	Pop, Games, Days, Workers int
	EliteFrac                 float64
	Hours                     float64
	Train                     [2]bool // какие стороны обучать; остальные играют фиксированной исходной настройкой (пусто — обе)
	Seed                      int64
	W                         Weights
	Out                       string
	FinalGames                int
	MinGens                   int // сколько поколений должно влезть в бюджет (иначе партии укорачиваются)
	Resume                    bool
	Logf                      func(format string, args ...any)
}

// Trainer ведёт обучение.
type Trainer struct {
	env  *Env
	cfg  Config
	st   State
	rng  *rand.Rand
	base [2]data.AISide
	sp   [2]*Space

	start    time.Time
	elapsed0 float64 // секунд обучения до этого запуска (при -resume)
	lastGen  time.Duration
	perMatch time.Duration // оценка стоимости партии (с учётом параллельности: время на партию-сутки)
}

// ErrInterrupted — обучение прервано пользователем.
var ErrInterrupted = errors.New("прервано")

// NewTrainer создаёт тренера. Исходные настройки берутся из каталога (ai.json).
func NewTrainer(env *Env, cfg Config) *Trainer {
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	if cfg.Pop < 4 {
		cfg.Pop = 4
	}
	if cfg.Games < 1 {
		cfg.Games = 1
	}
	if cfg.Days < 1 {
		cfg.Days = 1
	}
	if cfg.Workers < 1 {
		cfg.Workers = 1
	}
	if cfg.EliteFrac <= 0 {
		cfg.EliteFrac = 0.25
	}
	if !cfg.Train[0] && !cfg.Train[1] {
		cfg.Train = [2]bool{true, true}
	}
	t := &Trainer{env: env, cfg: cfg, rng: rand.New(rand.NewSource(cfg.Seed + 1))}
	for s := 0; s < 2; s++ {
		t.base[s] = Clone(env.Cat.AI.Sides[data.SideKeys[s]])
		t.sp[s] = NewSpace(t.base[s])
	}
	return t
}

// State возвращает текущее состояние (для тестов и отчётов).
func (t *Trainer) State() *State { return &t.st }

// ---- партии ----

type spec struct {
	cfgs [2]data.AISide
	seed int64
}

// runMatches проводит партии параллельно. Результат nil — партия не состоялась (прервана или упала).
func (t *Trainer) runMatches(ctx context.Context, specs []spec, days int) []*Result {
	out := make([]*Result, len(specs))
	idx := make(chan int)
	var wg sync.WaitGroup
	stop := func() bool { return ctx.Err() != nil }
	for w := 0; w < t.cfg.Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idx {
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.cfg.Logf("ПАРТИЯ УПАЛА (seed %d): %v", specs[i].seed, r)
						}
					}()
					if r, ok := Play(t.env, specs[i].seed, specs[i].cfgs, days, stop); ok {
						out[i] = &r
					}
				}()
			}
		}()
	}
	for i := range specs {
		if ctx.Err() != nil {
			break
		}
		idx <- i
	}
	close(idx)
	wg.Wait()
	return out
}

func (t *Trainer) newInd(side int, cfg data.AISide, origin string) *Individual {
	t.st.NextID++
	return &Individual{ID: t.st.NextID, Born: t.st.Gen, Origin: origin, Cfg: cfg}
}

func (t *Trainer) both() bool { return t.cfg.Train[0] && t.cfg.Train[1] }

func (t *Trainer) initPop() {
	for s := 0; s < 2; s++ {
		if !t.cfg.Train[s] {
			continue
		}
		t.st.Pop[s] = []*Individual{t.newInd(s, Clone(t.base[s]), "исходная")}
		for len(t.st.Pop[s]) < t.cfg.Pop {
			c := Mutate(t.rng, t.base[s], t.sp[s], 0.2, 0.3)
			t.st.Pop[s] = append(t.st.Pop[s], t.newInd(s, c, "мутация исходной"))
		}
	}
}

// ---- калибровка ----

// Calibrate замеряет стоимость игровых суток при полной параллельной загрузке и при необходимости укорачивает поколение,
// чтобы в бюджет времени влезло не меньше MinGens поколений.
func (t *Trainer) Calibrate(ctx context.Context) {
	specs := make([]spec, t.cfg.Workers)
	for i := range specs {
		specs[i] = spec{cfgs: [2]data.AISide{t.base[0], t.base[1]}, seed: t.cfg.Seed + 900 + int64(i)}
	}
	t0 := time.Now()
	t.runMatches(ctx, specs, 1)
	perDay := time.Since(t0) // каждый поток прошёл одни сутки
	t.perMatch = perDay
	t.cfg.Logf("калибровка: сутки партии при %d потоках — %.1f с", t.cfg.Workers, perDay.Seconds())
	if t.cfg.MinGens <= 0 || t.cfg.Hours <= 0 {
		return
	}
	budget := time.Duration(t.cfg.Hours*float64(time.Hour)) - 5*time.Minute
	for {
		g := t.genEstimate()
		if g <= 0 || budget/g >= time.Duration(t.cfg.MinGens) {
			break
		}
		switch {
		case t.cfg.Games > 2:
			t.cfg.Games--
		case t.cfg.Days > 3:
			t.cfg.Days--
		case t.cfg.Pop > 8:
			t.cfg.Pop -= 2
		default:
			t.cfg.Logf("ВНИМАНИЕ: даже в урезанном виде (поп. %d, партий %d, суток %d) влезет меньше %d поколений", t.cfg.Pop, t.cfg.Games, t.cfg.Days, t.cfg.MinGens)
			return
		}
		t.cfg.Logf("ВНИМАНИЕ: партии медленные, параметры уменьшены: популяция %d, партий на особь %d, суток %d", t.cfg.Pop, t.cfg.Games, t.cfg.Days)
	}
	t.cfg.Logf("прогноз: поколение ≈ %.1f мин, поколений в бюджете ≈ %d", t.genEstimate().Minutes(), int(budget/t.genEstimate()))
}

func (t *Trainer) matchesPerGen() int {
	if !t.both() {
		return t.cfg.Pop * t.cfg.Games
	}
	peer := (t.cfg.Games + 1) / 2
	ref := t.cfg.Games / 2
	return t.cfg.Pop * (peer + 2*ref)
}

func (t *Trainer) genEstimate() time.Duration {
	if t.perMatch <= 0 {
		return 0
	}
	rounds := math.Ceil(float64(t.matchesPerGen()) / float64(t.cfg.Workers))
	return time.Duration(rounds * float64(t.cfg.Days) * float64(t.perMatch))
}

// ---- поколение ----

func (t *Trainer) refCfg(o int) data.AISide {
	h := t.st.HoF[o]
	if len(h) == 0 || t.rng.Float64() < 0.4 {
		return t.base[o]
	}
	return h[t.rng.Intn(len(h))].Cfg
}

type slot struct {
	who    [2]*Individual
	vsBase [2]bool
}

func (t *Trainer) generation(ctx context.Context) error {
	t0 := time.Now()
	pop := t.st.Pop
	for s := 0; s < 2; s++ {
		for _, in := range pop[s] {
			in.cur = Agg{}
		}
	}
	var specs []spec
	var slots []slot
	for r := 0; r < t.cfg.Games; r++ {
		seed := t.cfg.Seed + int64(t.st.Gen)*1000 + int64(r)
		if !t.both() { // обучается одна сторона: противник — фиксированная исходная настройка другой
			for s := 0; s < 2; s++ {
				for _, in := range pop[s] {
					var sp spec
					sp.seed = seed
					sp.cfgs[s], sp.cfgs[1-s] = in.Cfg, t.base[1-s]
					sl := slot{}
					sl.who[s], sl.vsBase[s] = in, true
					specs = append(specs, sp)
					slots = append(slots, sl)
				}
			}
			continue
		}
		if r%2 == 0 { // равные: РФ против УА в случайной расстановке
			perm := t.rng.Perm(len(pop[1]))
			for i, in := range pop[0] {
				ua := pop[1][perm[i]]
				specs = append(specs, spec{cfgs: [2]data.AISide{in.Cfg, ua.Cfg}, seed: seed})
				slots = append(slots, slot{who: [2]*Individual{in, ua}})
			}
			continue
		}
		for s := 0; s < 2; s++ { // против опорных: зал славы и исходная настройка
			for _, in := range pop[s] {
				var sp spec
				sp.seed = seed
				sl := slot{}
				opp := t.refCfg(1 - s)
				sp.cfgs[s], sp.cfgs[1-s] = in.Cfg, opp
				sl.who[s] = in
				sl.vsBase[s] = true
				specs = append(specs, sp)
				slots = append(slots, sl)
			}
		}
	}
	res := t.runMatches(ctx, specs, t.cfg.Days)
	if ctx.Err() != nil {
		return ErrInterrupted
	}
	rec := GenRecord{Gen: t.st.Gen}
	var baseN [2]int
	for i, r := range res {
		if r == nil {
			continue
		}
		rec.Games++
		for s := 0; s < 2; s++ {
			if in := slots[i].who[s]; in != nil {
				sc := in.cur.add(t.cfg.W, *r, s, slots[i].vsBase[s])
				if slots[i].vsBase[s] {
					rec.BaseScore[s] += sc
					baseN[s]++
				}
			}
		}
		if !t.both() || slots[i].who[0] != nil && slots[i].who[1] != nil { // победы считаем по равным партиям (при одной стороне — по всем)
			switch r.Winner {
			case 0, 1:
				rec.Wins[r.Winner]++
			default:
				rec.Draws++
			}
		}
	}
	for s := 0; s < 2; s++ {
		if !t.cfg.Train[s] {
			continue
		}
		if baseN[s] > 0 {
			rec.BaseScore[s] /= float64(baseN[s])
		}
		var sum float64
		for _, in := range pop[s] {
			if in.cur.Games == 0 {
				continue
			}
			nf := in.cur.Score / float64(in.cur.Games)
			if in.Rated {
				in.Fit = 0.5*in.Fit + 0.5*nf
			} else {
				in.Fit, in.Rated = nf, true
			}
			in.Last = in.cur
			sum += in.Fit
		}
		sort.SliceStable(pop[s], func(i, j int) bool { return pop[s][i].Fit > pop[s][j].Fit })
		rec.Best[s], rec.Mean[s] = pop[s][0].Fit, sum/float64(len(pop[s]))
		t.updateHoF(s)
	}
	rec.GenSec = time.Since(t0).Seconds()
	rec.ElapsedMin = (t.elapsed0 + time.Since(t.start).Seconds()) / 60
	t.st.History = append(t.st.History, rec)
	t.lastGen = time.Since(t0)
	if t.both() {
		t.cfg.Logf("поколение %d: %.1f мин, партий %d | РФ лучший %.1f средний %.1f (против исходной %.1f) | УА лучший %.1f средний %.1f (против исходной %.1f) | равные: РФ %d, УА %d, ничьих %d",
			rec.Gen, t.lastGen.Minutes(), rec.Games, rec.Best[0], rec.Mean[0], rec.BaseScore[0], rec.Best[1], rec.Mean[1], rec.BaseScore[1], rec.Wins[0], rec.Wins[1], rec.Draws)
	} else {
		s := 0
		if t.cfg.Train[1] {
			s = 1
		}
		t.cfg.Logf("поколение %d: %.1f мин, партий %d | %s лучший %.1f средний %.1f | побед РФ %d, УА %d, ничьих %d",
			rec.Gen, t.lastGen.Minutes(), rec.Games, map[int]string{0: "РФ", 1: "УА"}[s], rec.Best[s], rec.Mean[s], rec.Wins[0], rec.Wins[1], rec.Draws)
	}
	t.st.Gen++
	t.breed()
	return nil
}

func (t *Trainer) updateHoF(s int) {
	best := t.st.Pop[s][0]
	h := t.st.HoF[s]
	if len(h) > 0 && h[len(h)-1].ID == best.ID {
		return
	}
	h = append(h, best)
	if len(h) > 6 {
		h = h[len(h)-6:]
	}
	t.st.HoF[s] = h
}

func (t *Trainer) tournament(el []*Individual) *Individual {
	a, b := el[t.rng.Intn(len(el))], el[t.rng.Intn(len(el))]
	if a.Fit >= b.Fit {
		return a
	}
	return b
}

func (t *Trainer) progress() float64 {
	if t.cfg.Hours <= 0 {
		return 0
	}
	return math.Min(1, time.Since(t.start).Hours()/t.cfg.Hours)
}

func (t *Trainer) breed() {
	for s := 0; s < 2; s++ {
		if !t.cfg.Train[s] {
			continue
		}
		pop := t.st.Pop[s]
		n := max(2, int(math.Ceil(float64(t.cfg.Pop)*t.cfg.EliteFrac)))
		if n > len(pop) {
			n = len(pop)
		}
		elite := pop[:n]
		next := append([]*Individual(nil), elite...)
		sigma := 0.3 * (1 - 0.6*t.progress())
		for len(next) < t.cfg.Pop {
			p1 := t.tournament(elite)
			cfg, origin := p1.Cfg, fmt.Sprintf("мутация #%d", p1.ID)
			if t.rng.Float64() < 0.4 {
				p2 := t.tournament(elite)
				cfg, origin = Crossover(t.rng, p1.Cfg, p2.Cfg), fmt.Sprintf("скрещивание #%d×#%d", p1.ID, p2.ID)
			}
			p, sg := 0.12, sigma
			if t.rng.Float64() < 0.15 {
				p, sg = 0.3, sigma*1.7
			}
			next = append(next, t.newInd(s, Mutate(t.rng, cfg, t.sp[s], p, sg), origin))
		}
		t.st.Pop[s] = next
	}
}

// ---- цикл обучения ----

// Run обучает до исчерпания бюджета времени или отмены ctx; в конце проверяет лучших свежими партиями.
func (t *Trainer) Run(ctx context.Context) error {
	if err := os.MkdirAll(t.cfg.Out, 0o755); err != nil {
		return err
	}
	t.start = time.Now()
	if t.cfg.Resume {
		if err := t.load(); err != nil {
			return err
		}
		t.elapsed0 = t.st.Elapsed
		t.cfg.Logf("продолжаю с поколения %d (обучалось %.1f ч)", t.st.Gen, t.st.Elapsed/3600)
	} else {
		t.initPop()
	}
	t.Calibrate(ctx)
	deadline := t.start.Add(time.Duration(t.cfg.Hours * float64(time.Hour)))
	reserve := t.finalEstimate()
	t.cfg.Logf("обучение: %.1f ч, финальная проверка зарезервирована ≈ %.0f мин", t.cfg.Hours, reserve.Minutes())
	interrupted := false
	for ctx.Err() == nil {
		est := t.lastGen
		if est == 0 {
			est = t.genEstimate()
		}
		if time.Now().Add(est + reserve).After(deadline) {
			t.cfg.Logf("бюджет времени исчерпан, поколений проведено: %d", t.st.Gen)
			break
		}
		if err := t.generation(ctx); err != nil {
			interrupted = true
			break
		}
		t.saveAll()
	}
	if ctx.Err() != nil {
		interrupted = true
	}
	t.saveAll()
	var fin *Final
	if interrupted {
		t.cfg.Logf("обучение прервано, финальная проверка пропущена; best_ai.json собран по оценкам обучения")
	} else {
		var err error
		fin, err = t.finalCheck(ctx)
		if err != nil {
			t.cfg.Logf("финальная проверка: %v", err)
		}
	}
	return t.writeReport(fin, interrupted)
}

func (t *Trainer) finalEstimate() time.Duration {
	n := t.cfg.FinalGames * 7
	if !t.both() {
		n = t.cfg.FinalGames * 4
	}
	rounds := math.Ceil(float64(n) / float64(t.cfg.Workers))
	return time.Duration(rounds * float64(t.cfg.Days) * float64(t.perMatch) * 1.2)
}

// ---- сохранение ----

type fileState struct {
	State
	Version int
}

func (t *Trainer) saveAll() {
	t.st.Elapsed = t.elapsed0 + time.Since(t.start).Seconds()
	if err := t.save(); err != nil {
		t.cfg.Logf("чекпойнт: %v", err)
	}
	t.writeHistory()
	_ = t.writeBest(t.currentBest())
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (t *Trainer) save() error {
	b, err := json.Marshal(fileState{State: t.st, Version: 1})
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(t.cfg.Out, "checkpoint.json"), b)
}

func (t *Trainer) load() error {
	b, err := os.ReadFile(filepath.Join(t.cfg.Out, "checkpoint.json"))
	if err != nil {
		return fmt.Errorf("нет чекпойнта для -resume: %w", err)
	}
	var fs fileState
	if err := json.Unmarshal(b, &fs); err != nil {
		return err
	}
	t.st = fs.State
	for s := 0; s < 2; s++ {
		if t.cfg.Train[s] && len(t.st.Pop[s]) == 0 {
			return fmt.Errorf("в чекпойнте пустая популяция стороны %s", data.SideKeys[s])
		}
		if t.cfg.Train[s] {
			t.cfg.Pop = len(t.st.Pop[s])
		}
	}
	return nil
}

func (t *Trainer) writeHistory() {
	var b strings.Builder
	b.WriteString("gen,elapsed_min,gen_sec,games,best_ru,mean_ru,vs_base_ru,best_ua,mean_ua,vs_base_ua,wins_ru,wins_ua,draws\n")
	for _, r := range t.st.History {
		fmt.Fprintf(&b, "%d,%.1f,%.0f,%d,%.2f,%.2f,%.2f,%.2f,%.2f,%.2f,%d,%d,%d\n", r.Gen, r.ElapsedMin, r.GenSec, r.Games,
			r.Best[0], r.Mean[0], r.BaseScore[0], r.Best[1], r.Mean[1], r.BaseScore[1], r.Wins[0], r.Wins[1], r.Draws)
	}
	_ = writeAtomic(filepath.Join(t.cfg.Out, "history.csv"), []byte(b.String()))
}

func (t *Trainer) currentBest() [2]data.AISide {
	var out [2]data.AISide
	for s := 0; s < 2; s++ {
		if t.cfg.Train[s] && len(t.st.Pop[s]) > 0 {
			out[s] = t.st.Pop[s][0].Cfg
		} else {
			out[s] = t.base[s]
		}
	}
	return out
}

// BestFile собирает ai.json из двух настроек.
func (t *Trainer) BestFile(c [2]data.AISide) ([]byte, error) {
	f := data.AIConfig{ThinkMin: t.env.Cat.AI.ThinkMin, Sides: map[string]data.AISide{"ru": c[0], "ua": c[1]}}
	return json.MarshalIndent(f, "", "  ")
}

func (t *Trainer) writeBest(c [2]data.AISide) error {
	b, err := t.BestFile(c)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(t.cfg.Out, "best_ai.json"), b)
}
