package sim

import (
	"bytes"
	"sort"

	"github.com/exrise/droneebla/internal/data"
)

// ProjView — видимый летящий объект.
type ProjView struct {
	ID       uint32
	Munition string
	Side     int
	X, Y     float64
	Heading  float64
	Path     []Pt // только для своих
	Engaged  int
}

// ShotView — перехватчик ПВО в полёте для отрисовки на карте.
type ShotView struct {
	ID        uint32
	Kind      uint8
	Side      int8
	FromX     float32
	FromY     float32
	FromKnown bool // пусковая известна стороне; иначе FromX/Y — условная точка недалеко от цели
	Proj      uint32
	LX, LY    float32 // последняя известная позиция цели
	Dur       float32 // игровых минут
	T0        float32 // игровое время пуска, мин
	Done, Hit bool
}

// SatView — спутник на карте.
type SatView struct {
	Name   string
	Side   int
	Sensor string
	Pass   SatPass
}

// View — всё, что видит сторона. Это единственное, что получает клиент.
type View struct {
	Side       int
	Sandbox    bool
	Solo       bool
	TimeLocked bool // игрок не управляет скоростью и паузой (не хост в сетевой игре)
	Time       float64
	PrepEnd    float64
	War        bool
	Speed      int
	MySpeed    int
	EnemySpeed int
	Paused     bool
	Pausing    bool
	PauseLeft  float64
	Winner     int
	WinReason  string
	Stats      Stats       // свои счётчики партии (без того, что известно только разведкой)
	Final      *FinalStats // счётчики обеих сторон: только когда партия окончена

	Res         data.Res
	Rates       data.Res
	Income      float64
	IncomeParts IncomeParts
	StorageCap  map[string]float64
	HiddenCap   map[string]float64 // часть вместимости на скрытых складах (неуничтожима)
	SurplusSold float64            // всего выручено продажей перелива складов
	ArsenalUsed float64
	SpendRate   map[string]float64
	ImportK     float64 // проходимость пунктов въезда импорта 0..1
	Morale      float64
	People      float64
	LaborLoss   float64
	Blackout    float64
	Power       [2]float64
	Stocks      map[string]float64
	Storage     data.FrontPool
	Front       [NumDir]Direction
	EnemyFront  [NumDir]int // число фронтовых тайлов противника (видно по линии)
	Alloc       [NumDir]float64
	Posture     [NumDir]int
	HasMain     bool
	MainX       float64
	MainY       float64
	Orders      []Order
	Capacity    map[string]float64
	Unlocked    map[string]bool
	Researched  map[string]bool
	Research    string
	Progress    map[string]float64
	Bonus       map[string]float64
	ResRate     float64
	ResFund     int
	AgentFund   bool
	Effects     map[string]float64
	Deliveries  []Delivery
	ImportCount map[string]int
	AidDone     map[string]bool
	MobUsed     map[string]int
	MobReady    map[string]float64
	MobCalls    map[string][]float64
	AirUsed     map[string]int
	History     []HistPoint
	EnemyEst    [NumDir]float64 // оценка силы противника по разведке (грубая)
	EnemyEstAt  float64         // когда обновлялась (0 — оценки ещё нет)
	Team        []TeamNote      // приказы команды и метки
	Mates       int             // сколько людей играет за эту сторону (заполняет хост)
	PropReady   float64
	RegionPower map[int]float64
	// Оценка энергии противника по разведданным (только известные объекты).
	EnemyPower         []EnemyRegionPower
	EnemyGen, EnemyUse float64
	Missions           []MissionView
	Palantir           PalantirView       // «ИИ Палантир» (Has — у стороны он есть)
	VictoryCities      []VictoryCityView  // города, которые Россия должна взять для победы
	KeepStock          map[string]bool    // автозаказ ЗУР включён
	LowInterceptor     map[string]float64 // порог «мало ЗУР» по видам ракет, которыми стреляют комплексы стороны
	AutoImport         map[string]bool    // включённые автозакупки
	AirOpen            map[uint8]bool     // страны, небо которых открыто для ударов стороны
	Airspace           []AirspaceView     // пакеты открытия неба стороны
	Sanctions          []SanctionView     // санкции против стороны
	SanctionTotal      map[string]float64 // суммарные штрафы по видам
	EscSide            int                // сторона с индексом эскалации (-1 — ни у кого); уровни — в каталоге
	Escalation         float64            // её индекс
	EscLevel           int                // и ступень
	Placement          bool               // идёт расстановка перед стартом
	Reserve            map[string]int     // что осталось расставить
	Hints              []PlaceHint
	Ready              bool
	EnemyReady         bool

	Buildings []Building
	Units     []Unit
	Contacts  []Contact
	Projs     []ProjView
	Shots     []ShotView
	Sats      []SatView
	Events    []Event

	// SameLayers — сетевая оптимизация: биты 1, 2, 4, 8 — слои Owner, Fog, Fort, Pressure не изменились с прошлого
	// сообщения игроку и не передаются (клиент берёт их из предыдущего представления).
	SameLayers uint8

	Owner    []uint8
	Fog      []uint8 // 2 — видно сейчас, 1 — недавно, 0 — давно/никогда
	Fort     []uint8 // только свои тайлы
	FortJobs []int
	// FortQueue — свои тайлы, ждущие начала укрепления.
	FortQueue []int
	Pressure  []uint8 // давление: на своих тайлах — противника, на чужих — наше, 0..255
	Captures  []Capture
}

// BuildView собирает представление для стороны s.
func (w *World) BuildView(s int, eventsSince uint64) *View {
	sd := w.Sides[s]
	v := &View{
		Side: s, Sandbox: w.Sandbox, Solo: w.Solo, Time: w.Time, PrepEnd: w.PrepEnd, War: w.War(),
		Speed: w.EffectiveSpeed(), MySpeed: sd.Speed, EnemySpeed: w.Sides[1-s].Speed,
		Paused: w.Paused(), Pausing: sd.Pausing, PauseLeft: sd.PauseLeft,
		Winner: w.Winner, WinReason: w.WinReason,
		Res: sd.Res, Rates: sd.Rates, Income: sd.Income, IncomeParts: sd.IncomeParts, StorageCap: copyMap(sd.StorageCap), HiddenCap: w.hiddenCaps(s), SurplusSold: sd.SurplusSold, ArsenalUsed: w.ArsenalUsed(s), ImportK: w.importLogistics(s), SpendRate: copyMap(sd.SpendRate), Morale: sd.Morale, People: sd.People,
		LaborLoss: sd.LaborLoss, Blackout: sd.Blackout, Power: sd.Power,
		Stocks: copyMap(sd.Stocks), Storage: sd.Storage, Front: sd.Dirs, Alloc: sd.DirAlloc,
		Posture: sd.DirPosture, HasMain: sd.HasMain, MainX: sd.MainX, MainY: sd.MainY,
		Orders: append([]Order{}, sd.Orders...), Capacity: copyMap(sd.Capacity),
		Unlocked: copyBool(sd.Unlocked), Researched: copyBool(sd.Researched),
		Research: sd.Research, Progress: copyMap(sd.Progress), Bonus: copyMap(sd.Bonus),
		ResRate: sd.ResRate, ResFund: sd.ResFund, AgentFund: sd.AgentFund,
		Effects: copyMap(sd.Effects), Deliveries: append([]Delivery{}, sd.Deliveries...),
		ImportCount: copyInt(sd.ImportCount), AidDone: copyBool(sd.AidDone), AutoImport: copyBool(sd.AutoImport), KeepStock: copyBool(sd.KeepStock), LowInterceptor: w.lowThresholds(s),
		MobUsed: copyInt(sd.MobUsed), MobReady: copyMap(sd.MobReady), MobCalls: copyCalls(sd.MobCalls), AirUsed: copyInt(sd.AirUsed), History: append([]HistPoint(nil), sd.History...), EnemyEst: sd.EnemyEst, EnemyEstAt: sd.EnemyEstAt, Team: append([]TeamNote(nil), sd.Team...), PropReady: sd.PropReady,
		RegionPower: map[int]float64{},
	}
	for k, x := range sd.RegionPower {
		v.RegionPower[k] = x
	}
	v.Stats = sd.Stats.Public()
	if w.Winner >= 0 {
		v.Final = &FinalStats{Mine: sd.Stats, Enemy: w.Sides[1-s].Stats}
	}
	v.EnemyPower, v.EnemyGen, v.EnemyUse = w.estimateEnemyPower(s)
	v.Missions = w.missionViews(s)
	v.Palantir = w.palantirView(s)
	for _, vc := range w.victoryCities() {
		v.VictoryCities = append(v.VictoryCities, VictoryCityView{vc.name, w.OwnerSide(vc.tile)})
	}
	v.Sanctions, v.SanctionTotal = w.sanctionViews(s)
	if v.EscSide = w.EscalationSide(); v.EscSide >= 0 {
		v.Escalation, v.EscLevel = w.Sides[v.EscSide].Escalation, w.escalationLevel(v.EscSide)
	}
	v.AirOpen, v.Airspace = w.airspaceViews(s)
	v.Placement, v.Ready, v.EnemyReady = w.Placement, sd.Ready, w.Sides[1-s].Ready
	v.Reserve = map[string]int{}
	for k, n := range sd.Reserve {
		if n > 0 {
			v.Reserve[k] = n
		}
	}
	v.Hints = append([]PlaceHint{}, sd.Hints...)
	for d := 0; d < NumDir; d++ {
		v.EnemyFront[d] = w.Sides[1-s].Dirs[d].Tiles
	}
	for _, b := range w.Buildings {
		if b.Side == s {
			cp := *b
			if b.Aircraft != nil {
				cp.Aircraft = copyMap(b.Aircraft)
			}
			v.Buildings = append(v.Buildings, cp)
		}
	}
	sort.Slice(v.Buildings, func(a, b int) bool { return v.Buildings[a].ID < v.Buildings[b].ID })
	for _, u := range w.Units {
		if u.Side == s {
			cp := *u
			cp.Path = append([]Pt{}, u.Path...)
			cp.PathRail = append([]bool{}, u.PathRail...)
			cp.PathWait = append([]float64{}, u.PathWait...)
			v.Units = append(v.Units, cp)
		}
	}
	sort.Slice(v.Units, func(a, b int) bool { return v.Units[a].ID < v.Units[b].ID })
	for _, c := range sd.Known {
		v.Contacts = append(v.Contacts, *c)
	}
	sort.Slice(v.Contacts, func(a, b int) bool { return v.Contacts[a].ID < v.Contacts[b].ID })
	for _, p := range w.projsByID() {
		if p.Delay > 0 && p.Side != s {
			continue
		}
		if p.Side == s || w.tracked(s, p) {
			pv := ProjView{ID: p.ID, Munition: p.Munition, Side: p.Side, X: p.X, Y: p.Y, Heading: p.Heading, Engaged: p.Engaged}
			if p.Side == s {
				pv.Path = append([]Pt{}, p.Path...)
				if p.Delay > 0 {
					pv.Engaged = -1
				}
			}
			v.Projs = append(v.Projs, pv)
		}
	}
	w.viewShots(s, v)
	for side := 0; side < 2; side++ {
		for _, sat := range w.cat.Sides[side].Satellites {
			if !w.satOn(side, sat) {
				continue
			}
			v.Sats = append(v.Sats, SatView{Name: sat.Name, Side: side, Sensor: sat.Sensor, Pass: w.SatAt(sat, w.Time)})
		}
	}
	for _, e := range sd.Events {
		if e.ID > eventsSince {
			v.Events = append(v.Events, e)
		}
	}
	v.Owner, v.Fog, v.Fort, v.Pressure = w.viewLayers(s)
	v.Captures = append([]Capture{}, w.Captures...)
	for _, i := range sortedKeys(w.FortJobs) {
		if w.OwnerSide(i) == s {
			v.FortJobs = append(v.FortJobs, i)
		}
	}
	for _, o := range w.FortQueue {
		if o.Side == s && w.OwnerSide(o.Tile) == s {
			v.FortQueue = append(v.FortQueue, o.Tile)
		}
	}
	return v
}

// viewLayers — слои карты для представления стороны s: владение, туман, укрепления, давление фронта.
// Слои собираются в рабочий буфер стороны; если слой не изменился с прошлого раза, в представление идёт
// прежний срез. Опубликованные срезы никто не меняет (интерфейс и сеть только читают), поэтому их можно
// делить между представлениями: так не выделяется ~4 слоя размером с карту на каждое представление, а сеть
// по совпадению указателей сразу видит, что слой не изменился.
func (w *World) viewLayers(s int) (owner, fog, fort, pressure []uint8) {
	n := len(w.Owner)
	buf := &w.layerBuf[s]
	for k := range buf {
		if len(buf[k]) != n {
			buf[k] = make([]uint8, n)
		}
	}
	copy(buf[0], w.Owner)
	sd := w.Sides[s]
	vis := w.visible[s]
	fogB, fortB, presB := buf[1], buf[2], buf[3]
	for i := 0; i < n; i++ {
		age := w.Time - float64(sd.SeenAt[i])
		switch {
		case vis[i] || age < 3:
			fogB[i] = 2
		case age < 360:
			fogB[i] = 1
		default:
			fogB[i] = 0
		}
		fortB[i] = 0
		if w.OwnerSide(i) == s {
			fortB[i] = w.Fort[i]
		}
		presB[i] = 0
		if p := w.Pressure[i]; p > 0 {
			presB[i] = uint8(clamp(float64(p)*255, 0, 255))
		}
	}
	pub := &w.layerPub[s]
	for k := range pub {
		if !bytes.Equal(pub[k], buf[k]) {
			pub[k] = bytes.Clone(buf[k])
		}
	}
	return pub[0], pub[1], pub[2], pub[3]
}

func copyMap(m map[string]float64) map[string]float64 {
	o := make(map[string]float64, len(m))
	for k, v := range m {
		o[k] = v
	}
	return o
}

func copyCalls(m map[string][]float64) map[string][]float64 {
	o := make(map[string][]float64, len(m))
	for k, v := range m {
		o[k] = append([]float64(nil), v...)
	}
	return o
}

func copyBool(m map[string]bool) map[string]bool {
	o := make(map[string]bool, len(m))
	for k, v := range m {
		o[k] = v
	}
	return o
}

func copyInt(m map[string]int) map[string]int {
	o := make(map[string]int, len(m))
	for k, v := range m {
		o[k] = v
	}
	return o
}

// obscureKm — на каком расстоянии от цели рисуется чужой перехватчик, если его пусковая стороне неизвестна.
const obscureKm = 15

// viewShots добавляет в представление выстрелы ПВО: свои всегда, чужие (по нашим снарядам) — с настоящей пусковой,
// только если она известна, иначе только последний отрезок у цели, чтобы не выдавать позицию ПВО.
func (w *World) viewShots(s int, v *View) {
	for _, sh := range w.Shots {
		sv := ShotView{ID: sh.ID, Kind: sh.Kind, Side: int8(sh.Side), Proj: sh.Proj, LX: float32(sh.LX), LY: float32(sh.LY),
			Dur: float32(sh.Dur), T0: float32(sh.T0), Done: sh.Done, Hit: sh.Hit, FromX: float32(sh.FromX), FromY: float32(sh.FromY), FromKnown: true}
		if sh.Side != s {
			kind := 0
			if sh.LauncherUnit {
				kind = 1
			}
			c := w.Sides[s].Known[sh.LauncherID]
			if (c == nil || c.Kind != kind) && !w.inOwnCoverage(s, sh.LX, sh.LY) {
				continue // чужой перехват вне зоны наших РЛС и ПВО не виден
			}
			if c == nil || c.Kind != kind {
				d := dist(sh.FromX, sh.FromY, sh.LX, sh.LY)
				if d > obscureKm {
					k := obscureKm / d
					sv.FromX = float32(sh.LX + (sh.FromX-sh.LX)*k)
					sv.FromY = float32(sh.LY + (sh.FromY-sh.LY)*k)
				}
				sv.FromKnown = false
			}
		}
		v.Shots = append(v.Shots, sv)
	}
}

// inOwnCoverage — точка в зоне обзора РЛС или поражения развёрнутой ПВО стороны s.
func (w *World) inOwnCoverage(s int, x, y float64) bool {
	for _, r := range w.sensors().radars[s] {
		if dist(r.x, r.y, x, y) <= r.km {
			return true
		}
	}
	for _, u := range w.Units {
		if u.Side != s || u.State != UnitDeployed {
			continue
		}
		if ut := w.cat.UnitByID[u.Type]; ut.Kind == "ad" && dist(u.X, u.Y, x, y) <= ut.RangeKm {
			return true
		}
	}
	return false
}
