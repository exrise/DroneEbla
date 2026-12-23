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
