package sim

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/exrise/droneebla/internal/data"
)

// newWarWorld — мир, где уже идёт война.
func newWarWorld(t *testing.T) *World {
	w := newTestWorld(t)
	w.PrepEnd = w.Time
	return w
}

func firstUnit(w *World, typ string) *Unit {
	for _, u := range w.unitsByID() {
		if u.Type == typ {
			return u
		}
	}
	return nil
}

func targetOf(w *World, side int, typ string) *Building {
	for _, b := range w.buildingsByID() {
		if b.Side == side && b.Type == typ {
			return b
		}
	}
	return nil
}

// Отложенный пуск срывается, если пусковая снялась с места; боеприпасы возвращаются на склад.
func TestDelayedLaunchCanceledWhenLauncherMoves(t *testing.T) {
	w := newWarWorld(t)
	u := firstUnit(w, "smerch_l_ua")
	if u == nil {
		t.Fatal("нет пусковой «Смерч»")
	}
	before := w.Sides[data.UA].Stocks["smerch_ua"]
	plan := StrikePlan{Source: u.ID, Munition: "smerch_ua", Count: 3, Target: Pt{u.X + 20, u.Y}, Delay: 30}
	if e := w.Strike(data.UA, plan); e != "" {
		t.Fatal(e)
	}
	u.State = UnitPacking
	u.Timer = 1000
	run(w, 40)
	if got := w.Sides[data.UA].Stocks["smerch_ua"]; got != before {
		t.Fatalf("на складе %v, ожидалось %v", got, before)
	}
	if len(w.Projs) != 0 || len(w.Groups) != 0 {
		t.Fatalf("остались боеприпасы: %d, группы %d", len(w.Projs), len(w.Groups))
	}
	if u.Reload != 0 {
		t.Fatalf("несостоявшийся залп не должен оставлять перезарядку: %v", u.Reload)
	}
}

// Залп без задержки уходит весь, даже если пусковая сразу начала сворачиваться; уничтоженная пусковая не стреляет.
func TestImmediateSalvoSurvivesMoveNotDeath(t *testing.T) {
	w := newWarWorld(t)
	u := firstUnit(w, "smerch_l_ua")
	sd := w.Sides[data.UA]
	before := sd.Stocks["smerch_ua"]
	plan := StrikePlan{Source: u.ID, Munition: "smerch_ua", Count: 4, Target: Pt{u.X + 20, u.Y}}
	if e := w.Strike(data.UA, plan); e != "" {
		t.Fatal(e)
	}
	u.State = UnitPacking
	u.Timer = 1000
	run(w, 10)
	if got := sd.Stocks["smerch_ua"]; got != before-4 {
		t.Fatalf("залп должен уйти весь: склад %v, было %v", got, before)
	}

	u.State, u.Reload = UnitDeployed, 0
	before = sd.Stocks["smerch_ua"]
	plan.Delay = 20
	if e := w.Strike(data.UA, plan); e != "" {
		t.Fatal(e)
	}
	w.delUnit(u.ID)
	run(w, 30)
	if got := sd.Stocks["smerch_ua"]; got != before {
		t.Fatalf("уничтоженная пусковая выстрелила: склад %v, было %v", got, before)
	}
}

// Захват охраняемого объекта проваливает задание «защитить».
func TestCaptureFailsProtectMission(t *testing.T) {
	w := newTestWorld(t)
	b := targetOf(w, data.UA, "substation")
	if b == nil {
		t.Fatal("нет подстанции")
	}
	w.captureTile(w.tileOf(b.X, b.Y), data.RU)
	if b.Side != data.RU {
		t.Fatal("подстанция не захвачена")
	}
	if !w.Sides[data.UA].MissionFail["mis_protect_substation"] {
		t.Fatal("задание должно быть провалено")
	}
}

// Самолёты захваченного аэродрома перелетают к своим, часть теряется; захватчику не достаётся ничего.
func TestCapturedAirfieldEvacuates(t *testing.T) {
	w := newTestWorld(t)
	b := targetOf(w, data.UA, "airfield")
	b.Aircraft = map[string]float64{"fighter": 4, "tactical": 8}
	sum := func() (n float64) {
		for _, o := range w.buildingsByID() {
			if o.Side == data.UA && o.ID != b.ID {
				n += o.Aircraft["fighter"] + o.Aircraft["tactical"]
			}
		}
		return
	}
	before := sum()
	w.captureTile(w.tileOf(b.X, b.Y), data.RU)
	if b.Aircraft["fighter"] != 0 || b.Aircraft["tactical"] != 0 {
		t.Fatalf("на захваченном аэродроме остались самолёты: %v", b.Aircraft)
	}
	want := 12 * (1 - w.cat.Rules.CaptureAircraftLoss)
	if got := sum() - before; got < want-0.001 || got > want+0.001 {
		t.Fatalf("долетело %v, ожидалось %v", got, want)
	}
}

// Пусковые «Смерч» можно заказать: у них свой id, отличный от ракеты.
func TestSmerchLauncherIsOrderable(t *testing.T) {
	w := newTestWorld(t)
	if w.cat.ItemName("smerch_l_ua") == w.cat.ItemName("smerch_ua") {
		t.Fatal("пусковая и ракета называются одинаково")
	}
	if e := w.Apply(Command{Side: data.UA, Kind: CmdOrderAdd, Item: "smerch_l_ua", Count: 1}); e != "" {
		t.Fatal(e)
	}
}

// Приказы к госзаказу ссылаются на номер позиции, а не на строку; доли пополнений меняются приращениями.
func TestOrderIDsAndAllocDeltas(t *testing.T) {
	w := newTestWorld(t)
	sd := w.Sides[data.RU]
	sd.Orders = nil
	for _, item := range []string{"geran2", "kalibr", "armor"} {
		sd.Unlocked[item] = true
		if e := w.Apply(Command{Side: data.RU, Kind: CmdOrderAdd, Item: item, Count: 5}); e != "" {
			t.Fatal(e)
		}
	}
	kalibr := sd.Orders[1].ID
	if e := w.Apply(Command{Side: data.RU, Kind: CmdOrderDel, ID: sd.Orders[0].ID}); e != "" {
		t.Fatal(e)
	}
	// Тот же номер после удаления соседней строки указывает на ту же позицию.
	if e := w.Apply(Command{Side: data.RU, Kind: CmdOrderDel, ID: kalibr}); e != "" {
		t.Fatal(e)
	}
	if len(sd.Orders) != 1 || sd.Orders[0].Item != "armor" {
		t.Fatalf("удалено не то: %+v", sd.Orders)
	}

	sd.DirAlloc = [NumDir]float64{0.25, 0.25, 0.25, 0.25}
	w.Apply(Command{Side: data.RU, Kind: CmdAlloc, Count: 1, Vals: []float64{0.25}})
	w.Apply(Command{Side: data.RU, Kind: CmdAlloc, Count: 2, Vals: []float64{-1}})
	if sd.DirAlloc[1] != 0 || sd.DirAlloc[0] <= sd.DirAlloc[2] {
		t.Fatalf("доли: %v", sd.DirAlloc)
	}
}

// Сохранение прошлой версии: пусковые «Смерч» получают новый id, позиции госзаказа — номера.
func TestLoadRenamesSmerchAndNumbersOrders(t *testing.T) {
	w := newTestWorld(t)
	for _, u := range w.Units {
		if u.Type == "smerch_l_ua" {
			u.Type = "smerch_ua"
		}
	}
	w.Sides[data.RU].Orders = []Order{{Item: "geran2", Remaining: -1}}
	p := filepath.Join(t.TempDir(), "old.sav")
	if err := w.Save(p); err != nil {
		t.Fatal(err)
	}
	w2, err := Load(p, w.cat, w.m)
	if err != nil {
		t.Fatal(err)
	}
	if firstUnit(w2, "smerch_l_ua") == nil {
		t.Fatal("пусковые «Смерч» потерялись при загрузке")
	}
	if w2.Sides[data.RU].Orders[0].ID == 0 {
		t.Fatal("позиция без номера")
	}
}

// Итог удара и потеря разведчика приходят с машинными полями: ИИ не разбирает текст.
func TestStrikeResultEventFields(t *testing.T) {
	w := newWarWorld(t)
	u := firstUnit(w, "smerch_l_ua")
	if e := w.Strike(data.UA, StrikePlan{Source: u.ID, Munition: "smerch_ua", Count: 2, Target: Pt{u.X + 15, u.Y}}); e != "" {
		t.Fatal(e)
	}
	run(w, 60)
	for _, e := range w.Sides[data.UA].Events {
		if e.Kind == EventStrikeResult {
			if e.Munition != "smerch_ua" || e.Sent != 2 || !strings.HasPrefix(e.Text, "Итог удара") {
				t.Fatalf("поля итога: %+v", e)
			}
			return
		}
	}
	t.Fatal("нет события с итогом удара")
}

// Взятие Донецка и Луганска проходит настоящий захват тайла: города есть на карте и заметны правилам.
func TestRecaptureByCapture(t *testing.T) {
	w := newWarWorld(t)
	for _, c := range w.m.Cities {
		if c.Name == "Луганск" {
			w.captureTile(w.tileOf(c.X, c.Y), data.UA)
		}
	}
	if !w.Sides[data.UA].AidDone["mis_recapture_luhansk"] {
		t.Fatal("задание не выполнено")
	}
}

// Продажа вручную не трогает долю вместимости склада.
func TestSellKeepsShareOfStorage(t *testing.T) {
	w := newTestWorld(t)
	sd := w.Sides[data.RU]
	keep := w.cat.Rules.SellKeepFrac * w.storageCaps(data.RU)["steel"]
	sd.Res[data.ResSteel] = keep + 500
	if e := w.Apply(Command{Side: data.RU, Kind: CmdSell, Item: "res:steel"}); e != "" {
		t.Fatal(e)
	}
	if got := sd.Res[data.ResSteel]; got < keep || got > keep+1 {
		t.Fatalf("осталось %v, неприкосновенный остаток %v", got, keep)
	}
}

// Каждый набор контрактников дорожает, и надбавка сходит на нет; потерянная рабочая сила возвращается.
func TestRecruitPriceAndLaborRecover(t *testing.T) {
	w := newTestWorld(t)
	sd := w.Sides[data.RU]
	var mb data.Mobilization
	for _, m := range w.cat.Sides[data.RU].Mobilization {
		if m.ID == "ru_contract" {
			mb = m
		}
	}
	sd.Res[data.ResMoney] = 10000
	if e := w.Apply(Command{Side: data.RU, Kind: CmdMobilize, Item: mb.ID}); e != "" {
		t.Fatal(e)
	}
	price := func() float64 { return MobPrice(mb, sd.MobCalls[mb.ID], w.Time) }
	if got := price(); got != mb.Money*(1+mb.PriceStep) {
		t.Fatalf("цена после набора %v", got)
	}
	w.Time += mb.PriceCoolDays * 24 * 60
	if got := price(); got != mb.Money {
		t.Fatalf("надбавка не остыла: %v", got)
	}

	sd.LaborLoss = 0.1
	for h := 0.0; h < 24*w.cat.Rules.LaborRecoveryDays; h++ {
		w.economy(1)
	}
	if sd.LaborLoss < 0.03 || sd.LaborLoss > 0.04 {
		t.Fatalf("за срок восстановления должно остаться около трети: %v", sd.LaborLoss)
	}
}

// Одновременно строится не больше лимита укреплений, остальные ждут и оплачиваются при начале.
func TestFortQueue(t *testing.T) {
	w := newTestWorld(t)
	sd := w.Sides[data.UA]
	var pts []Pt
	for i := range w.Owner {
		if w.OwnerSide(i) == data.UA && w.m.Terrain[i] == 1 {
			x, y := w.m.TileCenter(i%w.m.W, i/w.m.W)
			pts = append(pts, Pt{x, y})
			if len(pts) == w.cat.Rules.FortParallel+5 {
				break
			}
		}
	}
	sd.Res[data.ResMoney], sd.Res[data.ResSteel] = 10000, 10000
	money := sd.Res[data.ResMoney]
	if e := w.Apply(Command{Side: data.UA, Kind: CmdFort, Pts: pts}); e != "" {
		t.Fatal(e)
	}
	n := w.cat.Rules.FortParallel
	if len(w.FortJobs) != n || len(w.FortQueue) != 5 {
		t.Fatalf("строится %d, в очереди %d", len(w.FortJobs), len(w.FortQueue))
	}
	cost := data.ToRes(w.cat.Rules.FortCost)[data.ResMoney]
	if got := money - sd.Res[data.ResMoney]; got != cost*float64(n) {
		t.Fatalf("списано %v за %d строек", got, n)
	}
	w.forts(w.cat.Rules.FortHours)
	if len(w.FortJobs) != 5 || len(w.FortQueue) != 0 {
		t.Fatalf("очередь не пошла в работу: строится %d, в очереди %d", len(w.FortJobs), len(w.FortQueue))
	}
}

// Техника чинится в тылу и на марше, но не развёрнутая у фронта; здание с пометкой чинится первым.
func TestUnitRepairAndPriority(t *testing.T) {
	w := newTestWorld(t)
	u := firstUnit(w, "buk_ua")
	ut := w.cat.UnitByID[u.Type]
	f := w.FrontTiles(data.UA)[0]
	u.X, u.Y = w.m.TileCenter(f%w.m.W, f/w.m.W)
	u.HP = ut.HP / 2
	w.unitRepairs(data.UA, 24)
	if u.HP != ut.HP/2 || u.Repairing {
		t.Fatalf("развёрнутый у фронта не должен чиниться: %v", u.HP)
	}
	u.State = UnitMoving
	w.unitRepairs(data.UA, 24)
	want := ut.HP * (0.5 + w.cat.Rules.UnitRepairPerDay)
	if u.HP < want-0.01 || u.HP > want+0.01 {
		t.Fatalf("прочность за сутки %v, ожидалось %v", u.HP, want)
	}

	var subs []*Building
	for _, b := range w.buildingsByID() {
		if b.Side == data.UA && b.Type == "substation" {
			subs = append(subs, b)
		}
	}
	w.cat.Rules.RepairCrewsSimple = 1
	subs[0].HP, subs[1].HP = subs[0].MaxHP*0.9, subs[1].MaxHP*0.3
	if e := w.Apply(Command{Side: data.UA, Kind: CmdRepairFirst, ID: subs[1].ID, Int: 1}); e != "" {
		t.Fatal(e)
	}
	w.repairs(data.UA, 1)
	if !subs[1].Repairing || subs[0].Repairing {
		t.Fatal("помеченный объект должен чиниться первым")
	}
}

// Агентура не повторяет известное: неизменные объекты не донесения, стройка и урон — донесения.
func TestAgentsReportOnlyNews(t *testing.T) {
	w := newWarWorld(t)
	b := targetOf(w, data.RU, "substation")
	c := w.Sides[data.UA].Known[b.ID]
	if w.agentNews(c, b) {
		t.Fatal("целый известный объект — не новость")
	}
	b.HP = b.MaxHP / 2
	if !w.agentNews(c, b) {
		t.Fatal("урон — новость")
	}
	w.observe(data.UA, b.ID, "agent", "агентура")
	if w.agentNews(w.Sides[data.UA].Known[b.ID], b) {
		t.Fatal("о том же уроне второй раз не докладывают")
	}
	if !w.agentNews(nil, b) {
		t.Fatal("неизвестный объект — новость")
	}
}

// Замаскированный объект поражается реже.
func TestMaskedHitLessOften(t *testing.T) {
	w := newWarWorld(t)
	b := targetOf(w, data.RU, "substation")
	m := w.cat.MunitionByID["atacms"]
	hits := func() (n int) {
		for k := 0; k < 400; k++ {
			b.HP = b.MaxHP
			w.impact(&Projectile{Side: data.UA, Munition: m.ID, X: b.X, Y: b.Y}, m)
			if b.HP < b.MaxHP {
				n++
			}
		}
		return
	}
	open := hits()
	b.Masked = true
	masked := hits()
	if r := float64(masked) / float64(open); r < 0.55 || r > 0.85 {
		t.Fatalf("попаданий %d против %d", masked, open)
	}
}

func planes(w *World, side int, kind string) (n float64) {
	for _, b := range w.buildingsByID() {
		if b.Side == side {
			n += b.Aircraft[kind]
		}
	}
	return
}

// Заказанный самолёт оплачивается сразу и прилетает через свой срок; ремонт дальней авиации ограничен.
func TestAircraftOrders(t *testing.T) {
	w := newWarWorld(t)
	sd := w.Sides[data.RU]
	sd.Res[data.ResMoney], sd.Res[data.ResSteel], sd.Res[data.ResElectronics] = 1000, 500, 500
	before := planes(w, data.RU, "tactical")
	if e := w.Apply(Command{Side: data.RU, Kind: CmdAircraft, Item: "ru_su34"}); e != "" {
		t.Fatal(e)
	}
	if sd.Res[data.ResMoney] != 960 || sd.Res[data.ResSteel] != 480 || sd.Res[data.ResElectronics] != 480 {
		t.Fatalf("списано не то: %v", sd.Res)
	}
	w.deliveries(data.RU)
	if planes(w, data.RU, "tactical") != before {
		t.Fatal("самолёт прилетел раньше срока")
	}
	w.Time += 5 * 24 * 60
	w.deliveries(data.RU)
	if got := planes(w, data.RU, "tactical"); got != before+1 {
		t.Fatalf("самолётов %v, ожидалось %v", got, before+1)
	}

	for i := 0; i < 5; i++ {
		if e := w.Apply(Command{Side: data.RU, Kind: CmdAircraft, Item: "ru_strat_repair"}); e != "" {
			t.Fatal(e)
		}
	}
	if e := w.Apply(Command{Side: data.RU, Kind: CmdAircraft, Item: "ru_strat_repair"}); e == "" {
		t.Fatal("шестой ремонт дальней авиации не должен проходить")
	}
}

// Без свободного места на своих аэродромах самолёт не заказать, а пришедшая помощь ждёт.
func TestAircraftNeedRoom(t *testing.T) {
	w := newWarWorld(t)
	for _, b := range w.buildingsByID() {
		if b.Side == data.UA && b.Aircraft != nil {
			b.Aircraft["fighter"] = w.aircraftMax(b, "fighter")
		}
	}
	sd := w.Sides[data.UA]
	sd.Res[data.ResMoney], sd.Res[data.ResSteel], sd.Res[data.ResElectronics] = 1000, 500, 500
	if e := w.Apply(Command{Side: data.UA, Kind: CmdAircraft, Item: "ua_mig29"}); e == "" {
		t.Fatal("заказ без места на аэродроме прошёл")
	}
	before := planes(w, data.UA, "fighter")
	w.deliver(data.UA, "ac:fighter", 6, "entry")
	if planes(w, data.UA, "fighter") != before || len(sd.Deliveries) != 1 {
		t.Fatalf("самолёты должны ждать места: %+v", sd.Deliveries)
	}
	for _, b := range w.buildingsByID() {
		if b.Side == data.UA && b.Type == "airfield" {
			before -= b.Aircraft["fighter"]
			b.Aircraft["fighter"] = 0
			break
		}
	}
	w.Time += 60
	w.deliveries(data.UA)
	if got := planes(w, data.UA, "fighter"); got != before+6 || len(sd.Deliveries) != 0 {
		t.Fatalf("самолёты не сели: %v, в пути %+v", got, sd.Deliveries)
	}
}

// Графики пополняются раз в три часа, а оценка силы противника приходит с ошибкой не больше 20% (плюс округление).
func TestHistoryAndEnemyEstimate(t *testing.T) {
	w := newWarWorld(t)
	for i := 0; i < 13; i++ {
		w.Step(60)
	}
	v := w.BuildView(0, 0)
	if len(v.History) < 4 || v.History[0].Tiles == 0 || v.History[0].Income <= 0 {
		t.Fatalf("history: %+v", v.History)
	}
	if v.EnemyEstAt == 0 {
		t.Fatal("no enemy estimate")
	}
	seen := 0
	for d := 0; d < NumDir; d++ {
		w.estimateEnemy(0)
		real, est := w.Sides[1].Dirs[d].Power, w.Sides[0].EnemyEst[d]
		if w.Sides[1].Dirs[d].Tiles == 0 {
			continue
		}
		seen++
		if est < real*0.74 || est > real*1.26 {
			t.Errorf("direction %d: estimate %.0f, real %.1f", d, est, real)
		}
	}
	if seen == 0 {
		t.Fatal("no front directions checked")
	}
}

func TestHistoryIsBounded(t *testing.T) {
	w := newWarWorld(t)
	for i := 0; i < histMax*3; i++ {
		w.Time += histEveryMin
		w.history()
	}
	h := w.Sides[0].History
	if len(h) > histMax || len(h) < histMax/2 {
		t.Fatalf("history length %d", len(h))
	}
}
