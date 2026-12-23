package sim

import (
	"fmt"
	"math"
	"strings"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/world"
)

// Command — приказ игрока. Передаётся по сети.
type Command struct {
	Kind  string
	Side  int
	ID    uint32
	Item  string
	Text  string
	Count int
	Int   int
	X, Y  float64
	Pts   []Pt
	Vals  []float64
	Delay float64
	Force bool // подтверждение неполного залпа «Палантира»
	// Player — номер игрока в сетевой игре (0 — хост); заполняет хост, нужен журналу партий.
	Player int
}

// Виды приказов.
const (
	CmdSpeed           = "speed"
	CmdPause           = "pause"
	CmdBuild           = "build"
	CmdRepair          = "repair"
	CmdRepairFirst     = "repair_first"
	CmdAircraft        = "aircraft" // заказать самолёт (Item — id предложения)
	CmdMask            = "mask"
	CmdFort            = "fort"
	CmdFortClear       = "fort_clear"
	CmdOrderAdd        = "order_add"
	CmdOrderDel        = "order_del"
	CmdOrderMove       = "order_move"
	CmdMove            = "move"
	CmdStrike          = "strike"
	CmdResearch        = "research"
	CmdResFund         = "research_fund"
	CmdAgentFund       = "agent_fund"
	CmdImport          = "import"
	CmdAutoImport      = "auto_import"
	CmdKeepStock       = "keep_stock"
	CmdSell            = "sell"
	CmdMobilize        = "mobilize"
	CmdAlloc           = "alloc"
	CmdPosture         = "posture"
	CmdMainEffort      = "main_effort"
	CmdSurrender       = "surrender"
	CmdPropaganda      = "propaganda"
	CmdPlace           = "place"            // Item — тип из резерва, X, Y — точка
	CmdUnplace         = "unplace"          // ID — поставленный объект возвращается в резерв
	CmdPalantir        = "palantir"         // Int 1/0 — подписка
	CmdPalantirPlan    = "palantir_plan"    // Item, Count, X, Y — рассчитать план (показывается на карте)
	CmdPalantirStrike  = "palantir_strike"  // Item, Count, X, Y — залп по плану
	CmdPalantirRepeat  = "palantir_repeat"  // повторить последний залп
	CmdPalantirSuggest = "palantir_suggest" // рассчитать предложения целей, боеприпасов и количества
	CmdFireMode        = "fire_mode"        // ID — комплекс ПВО, Int — режим огня 0–2
	CmdReady           = "ready"            // Int 1/0 — готовность к старту
	CmdMark            = "mark"             // X, Y — метка на карте для союзников
)

// Apply выполняет приказ. Возвращает текст ошибки ("" — успех).
func (w *World) Apply(c Command) string {
	w.sens.valid = false
	e := w.apply(c)
	w.sens.valid = false
	w.recCommand(c, e)
	return e
}

// Пределы размера приказа (приказы приходят по сети от других игроков).
const (
	MaxCmdPts  = 8192 // точек (укрепления — по тайлу, удары — несколько путевых точек)
	MaxCmdVals = 16   // чисел
	MaxCmdText = 128  // длина строк Item и Text
)

// orderIndex — место позиции госзаказа по её номеру (-1 — такой нет).
func (sd *Side) orderIndex(id uint32) int {
	for i := range sd.Orders {
		if sd.Orders[i].ID == id {
			return i
		}
	}
	return -1
}

func (w *World) apply(c Command) string {
	if c.Side < 0 || c.Side > 1 {
		return "неверная сторона"
	}
	if len(c.Pts) > MaxCmdPts || len(c.Vals) > MaxCmdVals || len(c.Item) > MaxCmdText || len(c.Text) > MaxCmdText {
		return "слишком большой приказ"
	}
	if w.Winner >= 0 && c.Kind != CmdSpeed && c.Kind != CmdPause {
		return "Партия окончена"
	}
	if !finite(c.X, c.Y, c.Delay) || !finite(c.Vals...) {
		return "неверные числа в приказе"
	}
	for _, p := range c.Pts {
		if !finite(p.X, p.Y) {
			return "неверные числа в приказе"
		}
	}
	s := c.Side
	sd := w.Sides[s]
	r := w.cat.Rules
	switch c.Kind {
	case CmdSpeed:
		sd.Speed = int(clamp(float64(c.Int), 1, 5))
	case CmdPause:
		sd.Pausing = c.Int != 0
	case CmdBuild:
		return w.build(s, c.Item, c.X, c.Y)
	case CmdPlace:
		return w.place(s, c.Item, c.X, c.Y)
	case CmdUnplace:
		return w.unplace(s, c.ID)
	case CmdReady:
		return w.ready(s, c.Int != 0)
	case CmdMark: // сама метка пишется в журнал команды хостом
		if w.tileOf(c.X, c.Y) < 0 {
			return "Метку ставят на карте"
		}
	case CmdRepair:
		b, ok := w.Buildings[c.ID]
		if !ok || b.Side != s {
			return "Нет такого здания"
		}
		b.Repair = c.Int != 0
	case CmdRepairFirst:
		b, ok := w.Buildings[c.ID]
		if !ok || b.Side != s {
			return "Нет такого здания"
		}
		b.Priority = c.Int != 0
		if b.Priority {
			b.Repair = true
		}
	case CmdMask:
		b, ok := w.Buildings[c.ID]
		if !ok || b.Side != s {
			return "Нет такого здания"
		}
		if b.Masked {
			return "Уже замаскировано"
		}
		cost := data.ToRes(r.MaskCost)
		if !sd.Res.Covers(cost, 1) {
			return "Не хватает ресурсов: " + fmtRes(s, cost)
		}
		sd.Res.Add(cost, -1)
		w.spend(s, SpendOther, cost[data.ResMoney])
		b.Masked = true
	case CmdFort:
		// Тайлы сверх лимита одновременных строек и те, на которые пока нет ресурсов, ждут в очереди.
		queued := map[int]bool{}
		for _, o := range w.FortQueue {
			if o.Side == s {
				queued[o.Tile] = true
			}
		}
		n, alien, busyN := 0, 0, 0
		var added []int
		for _, p := range c.Pts {
			i := w.tileOf(p.X, p.Y)
			if i < 0 || w.OwnerSide(i) != s || w.m.Terrain[i] != world.TerrainLand {
				alien++
				continue
			}
			if _, busy := w.FortJobs[i]; busy || queued[i] || w.Fort[i] >= 3 {
				busyN++
				continue
			}
			queued[i] = true
			added = append(added, i)
			w.FortQueue = append(w.FortQueue, FortOrder{Tile: i, Side: s})
			n++
		}
		w.startForts(s)
		var skip []string
		if alien > 0 {
			skip = append(skip, fmt.Sprintf("%d не своя суша", alien))
		}
		if busyN > 0 {
			skip = append(skip, fmt.Sprintf("%d уже строятся, в очереди или укреплены до максимума", busyN))
		}
		if n == 0 {
			if len(skip) == 0 {
				return "Нельзя укрепить выбранные тайлы (нужна своя суша)"
			}
			return "Ничего не укреплено: " + strings.Join(skip, ", ")
		}
		started := 0
		for _, i := range added {
			if _, ok := w.FortJobs[i]; ok {
				started++
			}
		}
		if len(skip) > 0 || started < n {
			text := fmt.Sprintf("Укрепление: начато %d из %d тайлов", started, len(c.Pts))
			if started < n {
				text += fmt.Sprintf(", в очереди %d", n-started)
			}
			if len(skip) > 0 {
				text += ", пропущены: " + strings.Join(skip, ", ")
			}
			w.Log(s, 0, text)
		}
	case CmdFortClear:
		keep := w.FortQueue[:0]
		for _, o := range w.FortQueue {
			if o.Side != s {
				keep = append(keep, o)
			}
		}
		w.FortQueue = keep
	case CmdOrderAdd:
		if !sd.Unlocked[c.Item] {
			return "Не изучено"
		}
		if _, _, _, ok := w.cat.ItemCost(c.Item); !ok {
			return "Это нельзя производить"
		}
		n := c.Count
		if n == 0 {
			n = -1
		}
		for i := range sd.Orders {
			if sd.Orders[i].Item == c.Item {
				if sd.Orders[i].Remaining < 0 || n < 0 {
					sd.Orders[i].Remaining = -1
				} else {
					sd.Orders[i].Remaining += n
				}
				return ""
			}
		}
		sd.Orders = append(sd.Orders, Order{ID: w.newID(), Item: c.Item, Remaining: n})
	case CmdOrderDel: // ID — позиция госзаказа
		i := sd.orderIndex(c.ID)
		if i < 0 {
			return "Нет такой позиции"
		}
		sd.Orders = append(sd.Orders[:i], sd.Orders[i+1:]...)
	case CmdOrderMove: // ID — позиция, Count — на сколько строк сдвинуть
		i := sd.orderIndex(c.ID)
		j := i + c.Count
		if i < 0 || j < 0 || j >= len(sd.Orders) {
			return ""
		}
		sd.Orders[i], sd.Orders[j] = sd.Orders[j], sd.Orders[i]
	case CmdMove:
		return w.MoveUnit(s, c.ID, Pt{c.X, c.Y})
	case CmdStrike:
		return w.Strike(s, StrikePlan{Source: c.ID, Munition: c.Item, Count: c.Count, Waypoints: c.Pts, Target: Pt{c.X, c.Y}, Delay: c.Delay})
	case CmdResearch:
		if c.Item == "" {
			sd.Research = ""
			return ""
		}
		if !w.TechAvailable(s, c.Item) {
			return "Исследование недоступно"
		}
		sd.Research = c.Item
	case CmdResFund:
		sd.ResFund = int(clamp(float64(c.Int), 0, 3))
	case CmdAgentFund:
		sd.AgentFund = c.Int != 0
	case CmdImport:
		return w.buyImport(s, c.Item, c.Count)
	case CmdKeepStock:
		m := w.cat.MunitionByID[c.Item]
		if m == nil || m.Kind != "interceptor" || data.SideIndex(m.Side) != s {
			return "Это не ваша зенитная ракета"
		}
		if c.Int != 0 && !sd.Unlocked[c.Item] {
			return "Эти ракеты не производятся: запас пополняет только помощь или закупка"
		}
		sd.KeepStock[c.Item] = c.Int != 0
	case CmdSell:
		return w.sell(s, c.Item, c.Count)
	case CmdAutoImport:
		return w.setAutoImport(s, c.Item, c.Int != 0)
	case CmdAircraft:
		return w.orderAircraft(s, c.Item)
	case CmdMobilize:
		return w.mobilize(s, c.Item)
	case CmdAlloc:
		// Count 1–4: изменить долю одного направления на Vals[0] (два игрока за сторону не затирают правки друг
		// друга). Count 0: задать все доли разом (ИИ).
		vals := sd.DirAlloc
		switch {
		case c.Count >= 1 && c.Count <= NumDir && len(c.Vals) == 1:
			vals[c.Count-1] += c.Vals[0]
		case c.Count == 0 && len(c.Vals) == NumDir:
			copy(vals[:], c.Vals)
		default:
			return "нужно четыре значения"
		}
		sum := 0.0
		for d := 0; d < NumDir; d++ {
			sd.DirAlloc[d] = math.Max(0, vals[d])
			sum += sd.DirAlloc[d]
		}
		if sum <= 0 {
			sd.DirAlloc = uniformAlloc()
		} else {
			for d := 0; d < NumDir; d++ {
				sd.DirAlloc[d] /= sum
			}
		}
	case CmdPosture:
		// Count: 0 — все направления, 1–4 — одно направление.
		p := int(clamp(float64(c.Int), 0, 2))
		for d := 0; d < NumDir; d++ {
			if c.Count == 0 || c.Count == d+1 {
				sd.DirPosture[d] = p
			}
		}
	case CmdPalantir, CmdPalantirPlan, CmdPalantirStrike, CmdPalantirRepeat, CmdPalantirSuggest:
		return w.palCommand(s, c)
	case CmdFireMode:
		u, ok := w.Units[c.ID]
		if !ok || u.Side != s || w.cat.UnitByID[u.Type].Kind != "ad" {
			return "Это не ваш комплекс ПВО"
		}
		mode := int(clamp(float64(c.Int), 0, 2))
		if mode == 2 && w.cat.UnitByID[u.Type].PkHigh <= 0 {
			return "Этот комплекс не поражает баллистические ракеты"
		}
		u.Fire = mode
	case CmdMainEffort:
		if c.Int == 0 {
			sd.HasMain = false
		} else {
			if !w.nearFront(s, c.X, c.Y, r.MainEffortKm) {
				return fmt.Sprintf("Главный удар — не дальше %.0f км от линии фронта", r.MainEffortKm)
			}
			sd.HasMain, sd.MainX, sd.MainY = true, c.X, c.Y
		}
	case CmdPropaganda:
		return w.propaganda(s)
	case CmdSurrender:
		if w.Sandbox && !w.Solo { // песочница без противника; одиночная игра против ИИ тоже помечена Sandbox
			return "В песочнице сдаваться некому"
		}
		w.Winner = 1 - s
		w.WinReason = data.SideNames[s] + " капитулировала"
	default:
		return "неизвестный приказ " + c.Kind
	}
	return ""
}

// CanBuild проверяет возможность строительства.
func (w *World) CanBuild(s int, typ string, x, y float64) string {
	bt := w.cat.BuildingByID[typ]
	if bt == nil {
		return "Неизвестный тип"
	}
	okSide := false
	for _, k := range bt.Buildable {
		if data.SideIndex(k) == s {
			okSide = true
		}
	}
	if !okSide {
		return "Этот объект нельзя построить"
	}
	i := w.tileOf(x, y)
	if i < 0 || w.OwnerSide(i) != s || w.m.Terrain[i] != world.TerrainLand {
		return "Строить можно только на своей суше"
	}
	for _, f := range w.frontT[s] {
		fx, fy := w.m.TileCenter(f%w.m.W, f/w.m.W)
		if dist(fx, fy, x, y) < 15 {
			return "Слишком близко к фронту (менее 15 км)"
		}
	}
	if bt.NeedCityKm > 0 && !w.cityNear(s, x, y, bt.NeedCityKm) {
		return fmt.Sprintf("Заводы строят только возле своих городов (от %d тыс. жителей, не дальше %.0f км)", w.cat.Rules.CityMinPop/1000, bt.NeedCityKm)
	}
	if bt.NeedWaterKm > 0 && !w.waterNear(x, y, bt.NeedWaterKm) {
		return fmt.Sprintf("Нужна вода для охлаждения: река, озеро или море в %.0f км", bt.NeedWaterKm)
	}
	for dep, km := range bt.NeedDeposit {
		kind := depositKind(dep)
		found := false
		for _, t := range w.depots[kind] {
			if w.OwnerSide(t) != s {
				continue
			}
			cx, cy := w.m.TileCenter(t%w.m.W, t/w.m.W)
			if km <= 0 || dist(cx, cy, x, y) <= km {
				found = true
				break
			}
		}
		if !found {
			return "Нет нужного месторождения рядом"
		}
	}
	if bt.NeedNear != "" {
		found := false
		for _, o := range w.buildingsByID() {
			if o.Side == s && o.Type == bt.NeedNear && o.frac() > 0 && dist(o.X, o.Y, x, y) <= bt.NearKm {
				found = true
				break
			}
		}
		if !found {
			return fmt.Sprintf("Нужен свой целый объект «%s» не дальше %.0f км", w.cat.ItemName(bt.NeedNear), bt.NearKm)
		}
	}
	cost := data.ToRes(bt.Cost)
	if !w.Cheat && !w.Sides[s].Res.Covers(cost, 1) {
		return "Не хватает ресурсов: " + fmtRes(s, cost)
	}
	return ""
}

func (w *World) build(s int, typ string, x, y float64) string {
	if e := w.CanBuild(s, typ, x, y); e != "" {
		return e
	}
	bt := w.cat.BuildingByID[typ]
	built := 0.0
	if w.Cheat {
		built = 1
	} else {
		w.Sides[s].Res.Add(data.ToRes(bt.Cost), -1)
		w.spend(s, SpendBuild, bt.Cost["money"])
	}
	b := w.addBuilding(typ, s, x, y, built)
	if bt.Supply > 0 {
		b.Dir = w.PointDir(x, y)
	}
	w.LogAt(s, 0, "Начато строительство: "+b.Name, x, y)
	return ""
}

// ImportAvailable — доступна ли закупка.
func (w *World) ImportAvailable(s int, im data.ImportOffer) bool {
	sd := w.Sides[s]
	if im.Requires != "" && !sd.Researched[im.Requires] {
		return false
	}
	if im.Removes != "" && sd.Researched[im.Removes] {
		return false
	}
	if im.Limit > 0 && sd.ImportCount[im.ID] >= im.Limit {
		return false
	}
	return true
}

// ImportPrice — цена с учётом скидки.
func (w *World) ImportPrice(s int, im data.ImportOffer) float64 {
	return im.Money * (1 - w.Sides[s].eff("import_discount")) * (1 + w.Sanction(s, "import_cost"))
}

// buyImport заказывает закупку n раз (n < 1 — один раз); берёт столько, на сколько хватает денег и лимита.
func (w *World) buyImport(s int, id string, n int) string {
	sd := w.Sides[s]
	if n < 1 {
		n = 1
	}
	n = min(n, 50)
	for _, im := range w.cat.Sides[s].Imports {
		if im.ID != id {
			continue
		}
		if !w.ImportAvailable(s, im) {
			return "Закупка недоступна"
		}
		if w.Cheat {
			w.deliver(s, im.Item, im.Amount*float64(n), "")
			return ""
		}
		price := w.ImportPrice(s, im)
		bought := 0
		if ok, why := w.importFits(s, im); !ok {
			// Партия целиком не помещается: берём, сколько влезет (если места хватает хотя бы на десятую часть партии).
			room := w.importRoom(s, im)
			if room < ImportPartMin(im) {
				return why
			}
			part := math.Floor(room)
			pp := price * part / im.Amount
			if sd.Res[data.ResMoney] < pp {
				return "Нужно " + data.MoneyText(s, pp)
			}
			sd.Res[data.ResMoney] -= pp
			w.spend(s, SpendImport, pp)
			sd.ImportCount[im.ID]++
			sd.Deliveries = append(sd.Deliveries, Delivery{Name: im.Name, Item: im.Item, Amount: part, At: w.Time + im.DelayH*60*importDelayK(w.importLogistics(s))})
			w.Log(s, 0, fmt.Sprintf("Заказано: %s, влезло %.0f из %.0f (склады почти полны), прибудет через %s", im.Name, part, im.Amount, fmtHours(im.DelayH)))
			return ""
		}
		for bought < n && w.ImportAvailable(s, im) && sd.Res[data.ResMoney] >= price {
			if ok, _ := w.importFits(s, im); !ok {
				break
			}
			sd.Res[data.ResMoney] -= price
			w.spend(s, SpendImport, price)
			sd.ImportCount[im.ID]++
			sd.Deliveries = append(sd.Deliveries, Delivery{Name: im.Name, Item: im.Item, Amount: im.Amount, At: w.Time + im.DelayH*60*importDelayK(w.importLogistics(s))})
			bought++
		}
		if bought == 0 {
			return "Нужно " + data.MoneyText(s, price)
		}
		if bought == 1 {
			w.Log(s, 0, fmt.Sprintf("Заказано: %s, прибудет через %s", im.Name, fmtHours(im.DelayH)))
		} else {
			w.Log(s, 0, fmt.Sprintf("Заказано %d×: %s, прибудет через %s", bought, im.Name, fmtHours(im.DelayH)))
		}
		return ""
	}
	return "Нет такой закупки"
}

// setAutoImport включает или выключает автозакупку предложения id (только ресурсы с порогом auto_below).
func (w *World) setAutoImport(s int, id string, on bool) string {
	for _, im := range w.cat.Sides[s].Imports {
		if im.ID != id {
			continue
		}
		if im.AutoBelow <= 0 || !strings.HasPrefix(im.Item, "res:") { // autoImportTick работает только с ресурсами
			return "Для этой закупки автозакупка недоступна"
		}
		w.Sides[s].AutoImport[id] = on
		return ""
	}
	return "Нет такой закупки"
}

// autoImportTick — автозакупка: ресурс ниже порога, партии этого вида в пути нет, деньги выше резерва.
func (w *World) autoImportTick(s int) {
	sd := w.Sides[s]
	r := w.cat.Rules
	for _, im := range w.cat.Sides[s].Imports {
		if !sd.AutoImport[im.ID] || im.AutoBelow <= 0 || !strings.HasPrefix(im.Item, "res:") {
			continue
		}
		if w.Time-sd.AutoImportAt[im.ID] < r.AutoImportEveryMin || !w.ImportAvailable(s, im) {
			continue
		}
		have := 0.0
		for i, k := range data.ResKeys {
			if im.Item == "res:"+k {
				have = sd.Res[i]
			}
		}
		pending := false
		for _, d := range sd.Deliveries {
			if d.Item == im.Item {
				pending = true
			}
		}
		price := w.ImportPrice(s, im)
		if pending || have >= im.AutoBelow || sd.Res[data.ResMoney] < price+AutoImportReserve(r, sd.Income) {
			continue
		}
		if ok, _ := w.importFits(s, im); !ok {
			continue
		}
		sd.AutoImportAt[im.ID] = w.Time
		w.buyImport(s, im.ID, 1)
	}
}

// MobPrice — цена набора с надбавкой: каждый недавний набор (calls — их время в игровых минутах) добавляет
// price_step к цене, и эта надбавка равномерно сходит на нет за price_cool_days суток.
func MobPrice(mb data.Mobilization, calls []float64, now float64) float64 {
	k := 1.0
	if life := mb.PriceCoolDays * 24 * 60; mb.PriceStep > 0 && life > 0 {
		for _, t := range calls {
			k += mb.PriceStep * clamp(1-(now-t)/life, 0, 1)
		}
	}
	return math.Round(mb.Money * k)
}

// MobilizationReady — можно ли объявить.
func (w *World) MobilizationReady(s int, mb data.Mobilization) string {
	sd := w.Sides[s]
	if mb.Limit > 0 && sd.MobUsed[mb.ID] >= mb.Limit {
		return "Уже использовано"
	}
	if t := sd.MobReady[mb.ID]; t > w.Time {
		return "Будет доступно через " + fmtHours((t-w.Time)/60)
	}
	if !mb.Foreign && sd.People < mb.Men {
		return "Исчерпан мобилизационный резерв"
	}
	if price := MobPrice(mb, sd.MobCalls[mb.ID], w.Time); sd.Res[data.ResMoney] < price {
		return "Нужно " + data.MoneyText(s, price)
	}
	return ""
}

func (w *World) mobilize(s int, id string) string {
	sd := w.Sides[s]
	for _, mb := range w.cat.Sides[s].Mobilization {
		if mb.ID != id {
			continue
		}
		if e := w.MobilizationReady(s, mb); e != "" {
			return e
		}
		price := MobPrice(mb, sd.MobCalls[mb.ID], w.Time)
		sd.Res[data.ResMoney] -= price
		w.spend(s, SpendOther, price)
		if mb.PriceStep > 0 {
			// Остывшие наборы на цену уже не влияют.
			calls := []float64{w.Time}
			for _, t := range sd.MobCalls[mb.ID] {
				if w.Time-t < mb.PriceCoolDays*24*60 {
					calls = append(calls, t)
				}
			}
			if sd.MobCalls == nil {
				sd.MobCalls = map[string][]float64{}
			}
			sd.MobCalls[mb.ID] = calls
		}
		if !mb.Foreign {
			sd.People -= mb.Men
		}
		sd.MobUsed[mb.ID]++
		sd.MobReady[mb.ID] = w.Time + mb.CooldownH*60
		r := w.cat.Rules
		// Чем ниже мораль, тем сильнее удар по ней и больше уклонистов.
		pen := mb.Morale
		if pen < 0 {
			pen *= lerp(r.MoraleMobPenalty, 1, sd.Morale/100)
		}
		men := mb.Men
		if !mb.Foreign {
			men *= MoraleLevy(r, sd.Morale)
		}
		sd.Morale = clamp(sd.Morale+pen, 0, 100)
		if !mb.Foreign {
			sd.LaborLoss = math.Min(0.5, sd.LaborLoss+mb.Labor)
		}
		w.distributeFront(s, "men", men)
		if mb.Foreign {
			w.Log(s, 1, fmt.Sprintf("%s: +%.0f тыс. бойцов на фронт", mb.Name, mb.Men))
		} else {
			w.Log(s, 1, fmt.Sprintf("%s: +%.0f тыс. человек на фронт (призвано %.0f тыс.)", mb.Name, men, mb.Men))
		}
		return ""
	}
	return "Нет такого варианта"
}

// propaganda — информационная кампания: деньги в обмен на мораль.
func (w *World) propaganda(s int) string {
	sd := w.Sides[s]
	r := w.cat.Rules
	if sd.PropReady > w.Time {
		return "Кампания будет доступна через " + fmtHours((sd.PropReady-w.Time)/60)
	}
	cost := PropagandaCost(r, sd.Morale)
	if sd.Res[data.ResMoney] < cost {
		return "Нужно " + data.MoneyText(s, cost)
	}
	gain := PropagandaGain(r, sd.Morale)
	sd.Res[data.ResMoney] -= cost
	w.spend(s, SpendOther, cost)
	sd.Morale = clamp(sd.Morale+gain, 0, 100)
	sd.PropReady = w.Time + r.PropagandaCooldownH*60
	w.Log(s, 0, fmt.Sprintf("Информационная кампания: мораль +%.1f", gain))
	return ""
}

// finite — все числа конечны (приказы приходят по сети: NaN и Inf ломают расчёты).
func finite(v ...float64) bool {
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	return true
}

// uniformAlloc — поровну между направлениями.
func uniformAlloc() [NumDir]float64 {
	var a [NumDir]float64
	for d := range a {
		a[d] = 1.0 / NumDir
	}
	return a
}

// waterNear — есть ли в радиусе km река, озеро или море.
func (w *World) waterNear(x, y, km float64) bool {
	tx, ty := w.m.TileAt(x, y)
	r := int(math.Ceil(km/w.m.TileKm)) + 1
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if !w.m.In(tx+dx, ty+dy) {
				continue
			}
			j := w.m.Idx(tx+dx, ty+dy)
			cx, cy := w.m.TileCenter(tx+dx, ty+dy)
			if dist(cx, cy, x, y) > km {
				continue
			}
			if w.m.Terrain[j] != world.TerrainLand || w.m.Flags[j]&world.FlagRiver != 0 {
				return true
			}
		}
	}
	return false
}

// cityNear — есть ли в радиусе km свой город с населением не меньше city_min_pop.
func (w *World) cityNear(s int, x, y, km float64) bool {
	for _, i := range w.cityTiles {
		ci := w.cityAt[i]
		c := w.m.Cities[ci]
		if c.Pop >= w.cat.Rules.CityMinPop && w.OwnerSide(i) == s && dist(c.X, c.Y, x, y) <= km {
			return true
		}
	}
	return false
}

// CityNear — то же для интерфейса и ИИ по карте и владельцам тайлов (owner — слой Owner представления).
func CityNear(m *world.MapData, owner []uint8, side int, minPop int, x, y, km float64) bool {
	for _, c := range m.Cities {
		if c.Pop < minPop || dist(c.X, c.Y, x, y) > km {
			continue
		}
		if tx, ty := m.TileAt(c.X, c.Y); m.In(tx, ty) && int(owner[m.Idx(tx, ty)])-1 == side {
			return true
		}
	}
	return false
}

// AutoImportReserve — запас денег, ниже которого автозакупка не срабатывает, при доходе income в час.
func AutoImportReserve(r data.Rules, income float64) float64 {
	if r.AutoImportReserveH > 0 && income > 0 {
		return r.AutoImportReserveH * income
	}
	return r.AutoImportReserve
}
