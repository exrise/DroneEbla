package sim

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/exrise/droneebla/internal/data"
)

// Удары по энергетике копят индекс эскалации, ступень вводит пакеты-реакции и ускоряет таймерные санкции.
func TestEscalation(t *testing.T) {
	w := newTestWorld(t)
	run(w, w.PrepEnd+1)
	ru := w.Sides[data.RU]
	if w.EscalationSide() != data.RU {
		t.Fatalf("индекс эскалации должен быть у России, а он у %d", w.EscalationSide())
	}
	if ru.Escalation != 0 || w.escalationLevel(data.RU) != 0 {
		t.Fatal("в начале войны индекс должен быть нулевым")
	}
	// Удар по ТЭС Украины: полное поражение весит 100 × 2 очков.
	hammer := *w.cat.MunitionByID["kalibr"]
	hammer.Accuracy, hammer.Damage, hammer.BlastKm = 1, 100000, 0
	n := 0
	for _, b := range w.Buildings {
		if b.Side == data.UA && b.Type == "tpp" && n < 3 {
			w.impact(&Projectile{Side: data.RU, X: b.X, Y: b.Y}, &hammer)
			n++
		}
	}
	if ru.Escalation < 400 {
		t.Fatalf("после ударов по трём ТЭС индекс %.1f, ожидалось не меньше 400", ru.Escalation)
	}
	w.escalationTick(data.RU, 0)
	if w.escalationLevel(data.RU) < 1 || ru.EscLevel < 1 {
		t.Fatal("ступень не повысилась")
	}
	w.sanctionsTick(data.RU)
	if !ru.SanctionOn["ru_s_assets"] {
		t.Fatal("пакет-реакция первой ступени не введён")
	}
	if ru.SanctionOn["ru_s_banks"] {
		t.Fatal("пакет третьей ступени введён рано")
	}
	if got := w.escalationAccel(data.RU); got <= 0 {
		t.Fatalf("ускорение на ступени 1: %.2f", got)
	}
	// Таймерные пакеты в представлении показывают сокращённый срок.
	v := w.BuildView(data.RU, 0)
	if v.EscSide != data.RU || v.EscLevel < 1 || v.Escalation <= 0 {
		t.Fatalf("эскалация не видна в представлении: %+v", v.EscLevel)
	}
	if uv := w.BuildView(data.UA, 0); uv.EscSide != data.RU || uv.Escalation != v.Escalation {
		t.Fatal("Украина должна видеть эскалацию противника")
	}
	for _, s := range v.Sanctions {
		if s.ID == "ru_s_fleet" {
			if want := 170 * (1 - w.escalationAccel(data.RU)); math.Abs(s.AtHour-want) > 1e-9 {
				t.Fatalf("срок пакета %.1f, ожидалось %.1f", s.AtHour, want)
			}
		}
	}
	// Затухание: за полураспад индекс вдвое меньше.
	ru.Escalation = 1000
	w.escalationTick(data.RU, w.cat.Sides[data.RU].Escalation.HalfLifeH)
	if math.Abs(ru.Escalation-500) > 1 {
		t.Fatalf("после полураспада индекс %.1f, ожидалось 500", ru.Escalation)
	}
	// Тотальная война вводит все пакеты-реакции.
	ru.Escalation = 5000
	w.escalationTick(data.RU, 0)
	w.sanctionsTick(data.RU)
	for _, id := range []string{"ru_s_tankers", "ru_s_products", "ru_s_banks"} {
		if !ru.SanctionOn[id] {
			t.Fatalf("пакет %s не введён на высшей ступени", id)
		}
	}
}

func aidByID(w *World, s int, id string) data.AidPackage {
	for _, a := range w.cat.Sides[s].Aid {
		if a.ID == id {
			return a
		}
	}
	return data.AidPackage{}
}

// Новые виды заданий Украины: сбитые цели, отбитый налёт, возвращённый город, защита объектов.
func TestNewMissions(t *testing.T) {
	w := newTestWorld(t)
	run(w, w.PrepEnd+1)
	ua := w.Sides[data.UA]

	// Сбить 30 дронов: ложные цели и разведчики не засчитываются.
	geran, decoy := w.cat.MunitionByID["geran2"], w.cat.MunitionByID["gerbera"]
	for i := 0; i < 50; i++ {
		w.missionDowned(data.UA, decoy)
	}
	for i := 0; i < 29; i++ {
		w.missionDowned(data.UA, geran)
	}
	if ua.AidDone["mis_ad_drones"] || ua.MissionCount["mis_ad_drones"] != 29 {
		t.Fatalf("29 дронов: выполнено=%v, счётчик=%d", ua.AidDone["mis_ad_drones"], ua.MissionCount["mis_ad_drones"])
	}
	w.missionDowned(data.UA, geran)
	if !ua.AidDone["mis_ad_drones"] {
		t.Fatal("30 дронов не засчитали задание")
	}
	if mv := w.missionViews(data.UA); len(mv) < 20 {
		t.Fatalf("в представлении всего %d заданий", len(mv))
	}

	// Отбить налёт: волна считается законченной через паузу; долетевшая цель срывает задание.
	for i := 0; i < 20; i++ {
		w.waveEvent(data.UA, true)
	}
	w.Time += 5
	w.waveTick(data.UA)
	if ua.AidDone["mis_ad_repel"] {
		t.Fatal("налёт ещё идёт, задание рано засчитано")
	}
	w.Time += raidQuietMin
	w.waveTick(data.UA)
	if !ua.AidDone["mis_ad_repel"] {
		t.Fatal("налёт отбит полностью, а задание не выполнено")
	}
	ua.AidDone["mis_ad_repel"] = false
	for i := 0; i < 25; i++ {
		w.waveEvent(data.UA, true)
	}
	w.waveEvent(data.UA, false)
	w.Time += raidQuietMin + 1
	w.waveTick(data.UA)
	if ua.AidDone["mis_ad_repel"] {
		t.Fatal("одна цель долетела, налёт не отбит")
	}

	// Вернуть город: засчитываются только города, бывшие у России на начало войны.
	city := func(name string) int {
		for i, c := range w.m.Cities {
			if c.Name == name {
				return i
			}
		}
		t.Fatal("нет города", name)
		return -1
	}
	w.missionCityTaken(data.UA, city("Харьков"))
	if ua.AidDone["mis_recapture_any"] {
		t.Fatal("отбитый Харьков не был российским на старте, а задание выполнено")
	}
	w.missionCityTaken(data.UA, city("Донецк"))
	if !ua.AidDone["mis_recapture_donetsk"] || !ua.AidDone["mis_recapture_any"] {
		t.Fatal("взятие Донецка не засчитано")
	}
	if ua.AidDone["mis_recapture_luhansk"] {
		t.Fatal("Луганск не брали, а задание выполнено")
	}

	// Защита: тяжёлый урон по подстанции проваливает задание, по таймеру без потерь — выполняет.
	var sub *Building
	for _, b := range w.Buildings {
		if b.Side == data.UA && b.Type == "substation" {
			sub = b
			break
		}
	}
	a := aidByID(w, data.UA, "mis_protect_substation")
	w.Time = w.PrepEnd + a.Mission.Hours*60 + 1
	w.missionTick(data.UA, a)
	if !ua.AidDone[a.ID] {
		t.Fatal("подстанции целы весь срок, а задание не выполнено")
	}
	ua.AidDone[a.ID] = false
	before := sub.HP
	sub.HP = sub.MaxHP * 0.1
	w.missionLost(sub, before)
	if !ua.MissionFail[a.ID] {
		t.Fatal("потеря подстанции не провалила задание")
	}
	w.missionTick(data.UA, a)
	if ua.AidDone[a.ID] {
		t.Fatal("проваленное задание нельзя выполнить")
	}
}

// Сохранение и загрузка не теряют индекс эскалации и счётчики заданий.
func TestEscalationSave(t *testing.T) {
	w := newTestWorld(t)
	w.Sides[data.RU].Escalation = 321
	w.Sides[data.UA].MissionCount["mis_ad_100"] = 7
	w.Sides[data.UA].Wave = Wave{Downed: 3, Last: 9}
	path := filepath.Join(t.TempDir(), "esc.sav")
	if err := w.Save(path); err != nil {
		t.Fatal(err)
	}
	w2, err := Load(path, w.cat, w.m)
	if err != nil {
		t.Fatal(err)
	}
	if w2.Sides[0].Escalation != 321 || w2.Sides[1].MissionCount["mis_ad_100"] != 7 || w2.Sides[1].Wave.Downed != 3 {
		t.Fatal("поля эскалации и заданий не пережили сохранение")
	}
}

// Задания Украины выполнимы: цели есть у противника и в пределах дальности ударных средств, а сбить нужные цели
// можно стартовой ПВО (награда не должна быть единственным способом выполнить задание).
func TestMissionsFeasible(t *testing.T) {
	w := newTestWorld(t)
	maxRange := 0.0
	for _, m := range w.cat.Munitions {
		if m.Side == "ua" && (m.Kind == "cruise" || m.Kind == "drone" || m.Kind == "ballistic") && m.RangeKm > maxRange {
			maxRange = m.RangeKm
		}
	}
	var ownX, ownY []float64
	for _, b := range w.Buildings {
		if b.Side == data.UA {
			ownX, ownY = append(ownX, b.X), append(ownY, b.Y)
		}
	}
	near := func(x, y float64) float64 {
		best := math.MaxFloat64
		for i := range ownX {
			best = math.Min(best, dist(ownX[i], ownY[i], x, y))
		}
		return best
	}
	// Что могут сбить стартовые комплексы Украины.
	canHigh, canLow := false, false
	for _, u := range w.Units {
		if u.Side != data.UA {
			continue
		}
		if ut := w.cat.UnitByID[u.Type]; ut.Kind == "ad" {
			canHigh = canHigh || ut.PkHigh > 0
			canLow = canLow || ut.PkLow > 0
		}
	}
	for _, a := range w.cat.Sides[data.UA].Aid {
		m := a.Mission
		if m == nil {
			continue
		}
		switch m.Kind {
		case "disable_building":
			var b *Building
			for _, x := range w.Buildings {
				if x.Name == m.Target {
					b = x
				}
			}
			if b == nil || b.Side != data.RU {
				t.Errorf("%s: цель «%s» не найдена или не у противника", a.ID, m.Target)
			} else if d := near(b.X, b.Y); d > maxRange {
				t.Errorf("%s: цель в %.0f км, дальность ударных средств %.0f км", a.ID, d, maxRange)
			}
		case "disable_type":
			n := 0
			for _, x := range w.Buildings {
				if x.Side == data.RU && x.Type == m.Target {
					n++
				}
			}
			if n < missionCount(m) {
				t.Errorf("%s: у противника %d зданий «%s», нужно %d", a.ID, n, m.Target, missionCount(m))
			}
		case "hit_region":
			n := 0
			for _, x := range w.Buildings {
				if x.Side == data.RU && (m.Target == "" || x.Type == m.Target) && w.missionMatches(m, x) {
					n++
				}
			}
			if n < missionCount(m) {
				t.Errorf("%s: в области %d целей, нужно %d", a.ID, n, missionCount(m))
			}
		case "hold":
			if m.Target != "" && w.cityOwner(m.Target) != data.UA {
				t.Errorf("%s: город «%s» не у Украины на старте", a.ID, m.Target)
			}
		case "recapture":
			if m.Target != "" && w.cityOwner(m.Target) != data.RU {
				t.Errorf("%s: город «%s» не у России на старте", a.ID, m.Target)
			}
		case "shoot_down":
			found := false
			for _, mu := range w.cat.Munitions {
				if mu.Side != "ru" || mu.Kind == "interceptor" || mu.Kind == "decoy" || mu.Kind == "recon" {
					continue
				}
				if m.Target == "" || m.Target == "any" || mu.Kind == m.Target || mu.ID == m.Target {
					found = true
					if mu.Class == "high" && !canHigh || mu.Class != "high" && !canLow {
						t.Errorf("%s: стартовая ПВО Украины не может сбить %s", a.ID, mu.ID)
					}
				}
			}
			if !found {
				t.Errorf("%s: у России нет целей «%s»", a.ID, m.Target)
			}
		case "protect":
			n := 0
			for _, x := range w.Buildings {
				if x.Side == data.UA && x.Type == m.Target {
					n++
				}
			}
			if n == 0 {
				t.Errorf("%s: у Украины нет зданий «%s»", a.ID, m.Target)
			}
		}
	}
}
