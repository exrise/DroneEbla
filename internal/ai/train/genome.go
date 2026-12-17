package train

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"

	"github.com/exrise/droneebla/internal/data"
)

// Геном — это сам data.AISide. Мутируются только числа, веса и порядок приоритетов: набор id исследований, боеприпасов
// и зданий не меняется, поэтому результат всегда валиден для каталога.

type numGene struct {
	name string
	p    *float64
}
type intGene struct {
	name string
	p    *int
}
type mapGene struct {
	name string
	p    *map[string]float64
}
type listGene struct {
	name string
	p    *[]string
}

type genes struct {
	nums  []numGene
	ints  []intGene
	maps  []mapGene
	lists []listGene
	fund  *[]float64
	build *[]data.AIBuild
}

// geneOf перечисляет изменяемые поля настроек (порядок фиксирован, нужен для скрещивания и границ).
func geneOf(c *data.AISide) genes {
	return genes{
		nums: []numGene{
			{"import_reserve", &c.ImportReserve}, {"import_below", &c.ImportBelow}, {"mobilize_below", &c.MobilizeBelow},
			{"propaganda_below", &c.PropagandaBelow}, {"build_every_min", &c.BuildEveryMin},
			{"import_reserve_critical", &c.ImportReserveCritical}, {"rich_money", &c.RichMoney}, {"rich_elec_below", &c.RichElecBelow},
			{"broke_hours", &c.BrokeHours}, {"min_alloc", &c.MinAlloc}, {"heavy_men_frac", &c.HeavyMenFrac},
			{"contract_money", &c.ContractMoney}, {"peak_men_frac", &c.PeakMenFrac},
			{"defense_pressure", &c.DefensePressure}, {"posture_dwell_min", &c.PostureDwellMin},
			{"defense_tile_pressure", &c.DefenseTilePressure}, {"main_every_min", &c.MainEveryMin},
			{"strike_every_min", &c.StrikeEveryMin}, {"salvo_base", &c.SalvoBase}, {"salvo_per_channel", &c.SalvoPerChannel},
			{"min_salvo_frac", &c.MinSalvoFrac}, {"target_cooldown_min", &c.TargetCooldownMin},
			{"recon_every_min", &c.ReconEveryMin}, {"recon_stale_min", &c.ReconStaleMin}, {"unit_fresh_min", &c.UnitFreshMin},
			{"cover_penalty", &c.CoverPenalty}, {"salvo_commit", &c.SalvoCommit}, {"salvo_hold_min", &c.SalvoHoldMin},
			{"hopeless_salvo", &c.HopelessSalvo}, {"reach_floor", &c.ReachFloor}, {"zero_cooldown_mult", &c.ZeroCooldownMult},
			{"decoy_per_channel", &c.DecoyPerChannel}, {"ad_every_min", &c.AdEveryMin},
			{"ad_move_cooldown_min", &c.AdMoveCooldown}, {"ad_move_max_km", &c.AdMoveMaxKm}, {"repair_min_weight", &c.RepairMinWeight},
		},
		ints: []intGene{
			{"build_per_cycle", &c.BuildPerCycle}, {"import_parallel", &c.ImportParallel}, {"fort_tiles", &c.FortTiles},
			{"ad_moves_max", &c.AdMovesMax}, {"fleet_batch", &c.FleetBatch},
			{"prep_posture", &c.PrepPosture}, {"war_posture", &c.WarPosture},
		},
		maps: []mapGene{
			{"strike_weights", &c.StrikeWeights}, {"unit_strike_weights", &c.UnitStrikeWeights}, {"protect", &c.Protect},
			{"stock_cap", &c.StockCap}, {"sell_above", &c.SellAbove},
		},
		lists: []listGene{
			{"research", &c.Research}, {"orders", &c.Orders}, {"strike_munitions", &c.StrikeMunitions},
			{"imports", &c.Imports}, {"fleet", &c.Fleet},
		},
		fund:  &c.FundLevels,
		build: &c.Build,
	}
}

// Clone — глубокая копия настроек.
func Clone(c data.AISide) data.AISide {
	b, _ := json.Marshal(c)
	var out data.AISide
	_ = json.Unmarshal(b, &out)
	return out
}

// fractionFields — поля-доли: не больше 1.
var fractionFields = map[string]bool{
	"min_alloc": true, "heavy_men_frac": true, "peak_men_frac": true, "min_salvo_frac": true,
	"cover_penalty": true, "salvo_commit": true, "reach_floor": true,
}

// intRange — границы целых полей.
var intRange = map[string][2]int{
	"prep_posture": {0, 2}, "war_posture": {0, 2}, "fort_tiles": {1, 12}, "ad_moves_max": {1, 6},
	"build_per_cycle": {1, 6}, "import_parallel": {1, 20}, "fleet_batch": {1, 6},
}

// Space — допустимые границы мутаций, вычисляются от исходных (ручных) настроек стороны.
type Space struct {
	lo, hi map[string]float64
}

// NewSpace строит границы: от трети до тройного исходного значения (доли — не больше 1); нулевые поля не меняются.
func NewSpace(base data.AISide) *Space {
	sp := &Space{lo: map[string]float64{}, hi: map[string]float64{}}
	b := Clone(base)
	g := geneOf(&b)
	for _, n := range g.nums {
		v := *n.p
		if v <= 0 {
			continue
		}
		lo, hi := v/3, v*3
		if fractionFields[n.name] {
			hi = math.Min(hi, 1)
			lo = math.Min(lo, hi)
		}
		sp.lo[n.name], sp.hi[n.name] = lo, hi
	}
	for _, n := range g.ints {
		r, ok := intRange[n.name]
		if !ok {
			continue
		}
		sp.lo[n.name], sp.hi[n.name] = float64(r[0]), float64(r[1])
	}
	return sp
}

func (sp *Space) clampNum(name string, v float64) (float64, bool) {
	lo, ok := sp.lo[name]
	if !ok {
		return 0, false
	}
	return math.Max(lo, math.Min(sp.hi[name], v)), true
}

// Mutate возвращает мутанта: каждое поле меняется с вероятностью p, размах sigma (в логарифмической шкале для чисел).
func Mutate(rng *rand.Rand, c data.AISide, sp *Space, p, sigma float64) data.AISide {
	for try := 0; ; try++ {
		out, changed := mutateOnce(rng, c, sp, p, sigma)
		if changed || try >= 5 {
			return out
		}
		p = math.Min(1, p*2+0.05)
	}
}

func mutateOnce(rng *rand.Rand, c data.AISide, sp *Space, p, sigma float64) (data.AISide, bool) {
	out := Clone(c)
	g := geneOf(&out)
	changed := false
	for _, n := range g.nums {
		if _, ok := sp.lo[n.name]; !ok || rng.Float64() > p {
			continue
		}
		if v, ok := sp.clampNum(n.name, *n.p*math.Exp(rng.NormFloat64()*sigma)); ok && v != *n.p {
			*n.p, changed = v, true
		}
	}
	for _, n := range g.ints {
		if _, ok := sp.lo[n.name]; !ok || rng.Float64() > p {
			continue
		}
		step := 1
		if rng.Float64() < 0.5 {
			step = -1
		}
		if v, ok := sp.clampNum(n.name, float64(*n.p+step)); ok && int(v) != *n.p {
			*n.p, changed = int(v), true
		}
	}
	for _, m := range g.maps {
		for _, k := range sortedKeys(*m.p) {
			if rng.Float64() > p {
				continue
			}
			v := (*m.p)[k]
			if v <= 0 { // нулевой вес — осознанное «не бить / не защищать», не трогаем
				continue
			}
			nv := math.Round(v*math.Exp(rng.NormFloat64()*sigma)*100) / 100
			if nv != v && nv > 0 {
				(*m.p)[k], changed = nv, true
			}
		}
	}
	for _, l := range g.lists {
		if len(*l.p) > 1 && rng.Float64() < p {
			moveItem(rng, *l.p)
			changed = true
		}
		if l.name == "fleet" || l.name == "orders" {
			for i, s := range *l.p {
				if rng.Float64() < p/2 {
					if ns, ok := scaleCount(s, math.Exp(rng.NormFloat64()*sigma)); ok {
						(*l.p)[i], changed = ns, true
					}
				}
			}
		}
	}
	for i := range *g.fund {
		if rng.Float64() < p {
			(*g.fund)[i] = math.Round((*g.fund)[i] * math.Exp(rng.NormFloat64()*sigma))
			changed = true
		}
	}
	sort.Float64s(*g.fund)
	for i := range *g.build {
		b := &(*g.build)[i]
		if rng.Float64() < p {
			b.Max = max(1, b.Max+rng.Intn(3)-1)
			changed = true
		}
		if rng.Float64() < p {
			b.MinMoney = math.Round(b.MinMoney * math.Exp(rng.NormFloat64()*sigma))
			changed = true
		}
	}
	return out, changed
}

// Crossover берёт каждое поле у одного из родителей.
func Crossover(rng *rand.Rand, a, b data.AISide) data.AISide {
	out := Clone(a)
	bb := Clone(b)
	go1, go2 := geneOf(&out), geneOf(&bb)
	for i := range go1.nums {
		if rng.Intn(2) == 0 {
			*go1.nums[i].p = *go2.nums[i].p
		}
	}
	for i := range go1.ints {
		if rng.Intn(2) == 0 {
			*go1.ints[i].p = *go2.ints[i].p
		}
	}
	for i := range go1.maps {
		if rng.Intn(2) == 0 {
			*go1.maps[i].p = *go2.maps[i].p
		}
	}
	for i := range go1.lists {
		if rng.Intn(2) == 0 {
			*go1.lists[i].p = *go2.lists[i].p
		}
	}
	if rng.Intn(2) == 0 {
		*go1.fund = *go2.fund
	}
	if rng.Intn(2) == 0 {
		*go1.build = *go2.build
	}
	return out
}

func sortedKeys(m map[string]float64) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// moveItem переносит случайный элемент на другую позицию (чаще небольшой сдвиг, реже — далеко).
func moveItem(rng *rand.Rand, l []string) {
	i := rng.Intn(len(l))
	d := 1 + int(math.Abs(rng.NormFloat64())*2)
	if rng.Intn(2) == 0 {
		d = -d
	}
	moveTo(l, i, i+d)
}

func moveTo(l []string, i, j int) {
	if j < 0 {
		j = 0
	}
	if j >= len(l) {
		j = len(l) - 1
	}
	it := l[i]
	if i < j {
		copy(l[i:j], l[i+1:j+1])
	} else if j < i {
		copy(l[j+1:i+1], l[j:i])
	}
	l[j] = it
}

// scaleCount меняет число после последнего двоеточия ("a|b:12" → "a|b:15"); записи без числа не меняются.
func scaleCount(s string, k float64) (string, bool) {
	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return s, false
	}
	n, err := strconv.Atoi(s[i+1:])
	if err != nil || n <= 0 {
		return s, false
	}
	m := int(math.Round(float64(n) * k))
	if m < 1 {
		m = 1
	}
	if m > n*4 {
		m = n * 4
	}
	if m == n {
		return s, false
	}
	return fmt.Sprintf("%s:%d", s[:i], m), true
}

// Change — одно изменение от языковой модели: field — имя поля (как в ai.json); для словарей key — ключ, для списков
// key — запись (или её часть), а value — новая позиция (с 0); для остальных полей value — новое значение.
type Change struct {
	Field string  `json:"field"`
	Key   string  `json:"key"`
	Value float64 `json:"value"`
}

// ApplyChanges применяет изменения к копии настроек; неизвестные поля и ключи игнорируются, значения обрезаются по
// границам. Возвращает результат и число реально применённых изменений.
func ApplyChanges(c data.AISide, sp *Space, ch []Change) (data.AISide, int) {
	out := Clone(c)
	g := geneOf(&out)
	n := 0
	for _, x := range ch {
		if math.IsNaN(x.Value) || math.IsInf(x.Value, 0) {
			continue
		}
		done := false
		for _, f := range g.nums {
			if f.name == x.Field {
				if v, ok := sp.clampNum(f.name, x.Value); ok {
					*f.p, done = v, true
				}
			}
		}
		for _, f := range g.ints {
			if f.name == x.Field {
				if v, ok := sp.clampNum(f.name, math.Round(x.Value)); ok {
					*f.p, done = int(v), true
				}
			}
		}
		for _, f := range g.maps {
			if f.name == x.Field {
				if old, ok := (*f.p)[x.Key]; ok && old > 0 && x.Value >= 0 {
					(*f.p)[x.Key] = math.Max(old/4, math.Min(old*4, x.Value))
					done = true
				}
			}
		}
		for _, f := range g.lists {
			if f.name != x.Field || len(*f.p) < 2 || x.Key == "" {
				continue
			}
			for i, s := range *f.p {
				if s == x.Key || strings.Contains(s, x.Key) {
					moveTo(*f.p, i, int(math.Round(x.Value)))
					done = true
					break
				}
			}
		}
		if done {
			n++
		}
	}
	return out, n
}

// Describe — компактное описание настроек для запроса языковой модели.
func Describe(c data.AISide) map[string]any {
	cc := Clone(c)
	g := geneOf(&cc)
	m := map[string]any{}
	for _, f := range g.nums {
		if *f.p != 0 {
			m[f.name] = *f.p
		}
	}
	for _, f := range g.ints {
		m[f.name] = *f.p
	}
	for _, f := range g.maps {
		if len(*f.p) > 0 {
			m[f.name] = *f.p
		}
	}
	for _, f := range g.lists {
		if len(*f.p) > 0 {
			m[f.name] = *f.p
		}
	}
	m["fund_levels"] = *g.fund
	return m
}
