package sim

import (
	"strings"
	"testing"

	"github.com/exrise/droneebla/internal/data"
)

// Силы направления без фронта уходят к соседям, а пополнения идут только на направления с фронтом.
func TestIdleFlowAndFedDirs(t *testing.T) {
	w := newTestWorld(t)
	sd := w.Sides[data.RU]
	for d := range sd.Dirs {
		sd.Dirs[d] = Direction{}
	}
	sd.Dirs[1].Men, sd.Dirs[1].Armor = 100, 1000
	cnt := [NumDir]int{10, 0, 5, 0}
	sd.DirAlloc = [NumDir]float64{0.25, 0.25, 0.25, 0.25}
	before := 100.0 + 1000.0
	w.flowIdle(data.RU, cnt, 60)
	if sd.Dirs[1].Men >= 100 || sd.Dirs[0].Men <= 0 || sd.Dirs[2].Men <= 0 {
		t.Fatalf("силы не перетекли: %+v", sd.Dirs)
	}
	if sd.Dirs[3].Men != 0 {
		t.Fatalf("Крым без фронта не должен получать силы: %v", sd.Dirs[3].Men)
	}
	total := 0.0
	for _, f := range sd.Dirs {
		total += f.Men + f.Armor
	}
	if total < before-1e-6 || total > before+1e-6 {
		t.Fatalf("силы потеряны при перетекании: %v из %v", total, before)
	}
	// Пополнения: Tiles > 0 только у Киева и Донбасса.
	for d := range sd.Dirs {
		sd.Dirs[d].Tiles = cnt[d]
		sd.Dirs[d].Men = 0
	}
	w.distributeFront(data.RU, "men", 30)
	if sd.Dirs[1].Men != 0 || sd.Dirs[3].Men != 0 || sd.Dirs[0].Men < 14.9 || sd.Dirs[2].Men < 14.9 {
		t.Fatalf("пополнения: %v %v %v %v", sd.Dirs[0].Men, sd.Dirs[1].Men, sd.Dirs[2].Men, sd.Dirs[3].Men)
	}
	// Доли выставлены только на пустые направления — делим поровну между теми, где есть фронт.
	sd.DirAlloc = [NumDir]float64{0, 1, 0, 0}
	for d := range sd.Dirs {
		sd.Dirs[d].Men = 0
	}
	w.distributeFront(data.RU, "men", 30)
	if sd.Dirs[0].Men < 14.9 || sd.Dirs[2].Men < 14.9 {
		t.Fatalf("запасной делёж: %v %v", sd.Dirs[0].Men, sd.Dirs[2].Men)
	}
}

// Мораль падает из-за «долга» только при неплатеже, а не просто при пустой казне.
func TestDebtOnlyOnShortfall(t *testing.T) {
	w := newTestWorld(t)
	w.Time = w.PrepEnd + 600
	sd := w.Sides[data.RU]
	sd.Morale = 70
	sd.Res[data.ResMoney] = 0
	sd.Blackout = 0
	w.morale(data.RU, 1)
	if sd.Morale < 70 {
		t.Fatalf("пустая казна без неплатежей снизила мораль: %v", sd.Morale)
	}
	sd.MoneyShort = true
	w.morale(data.RU, 1)
	if sd.Morale >= 70 {
		t.Fatalf("неплатёж не снизил мораль: %v", sd.Morale)
	}
	if sd.MoneyShort {
		t.Fatal("флаг неплатежа должен сбрасываться после шага морали")
	}
}

// Закупка ресурса, не помещающаяся на склады целиком, берётся частично.
func TestImportFitsPartially(t *testing.T) {
	w := newTestWorld(t)
	s := data.UA
	sd := w.Sides[s]
	var im data.ImportOffer
	key := ""
	for _, o := range w.cat.Sides[s].Imports {
		if strings.HasPrefix(o.Item, "res:") && o.Item != "res:money" && o.Requires == "" && o.Limit == 0 {
			im, key = o, strings.TrimPrefix(o.Item, "res:")
			break
		}
	}
	if key == "" {
		t.Skip("нет подходящей закупки ресурса")
	}
	idx := -1
	for i, k := range data.ResKeys {
		if k == key {
			idx = i
		}
	}
	room := im.Amount / 2
	sd.Deliveries = nil
	sd.Res[idx] = 0
	if sd.StorageCap == nil {
		sd.StorageCap = map[string]float64{}
	}
	sd.StorageCap[key] = room
	sd.Res[data.ResMoney] = 1e6
	if err := w.buyImport(s, im.ID, 1); err != "" {
		t.Fatalf("частичная закупка отклонена: %s", err)
	}
	if len(sd.Deliveries) != 1 || sd.Deliveries[0].Amount > room || sd.Deliveries[0].Amount < room-1 {
		t.Fatalf("поставки: %+v (место %v)", sd.Deliveries, room)
	}
	// Места нет совсем — отказ.
	if err := w.buyImport(s, im.ID, 1); err == "" {
		t.Fatal("при полных складах закупка должна быть отклонена")
	}
}

// Направление с очень коротким фронтом (Крым с 2 тайлами) копит излишки в резерве, держа в бою свою долю плотности.
func TestShortFrontFlow(t *testing.T) {
	w := newTestWorld(t)
	sd := w.Sides[data.RU]
	for d := range sd.Dirs {
		sd.Dirs[d] = Direction{}
	}
	sd.Dirs[0].Men, sd.Dirs[2].Men = 20, 60 // 80 тыс. на 100 тайлов = 0,8 на тайл
	sd.Dirs[3].Men = 45
	cnt := [NumDir]int{40, 0, 60, 2}
	total := 125.0
	for i := 0; i < 200; i++ {
		w.flowIdle(data.RU, cnt, 60)
	}
	// Пул узкого фронта держится на плотности остальных × 2 тайла × 2, излишек лежит в резерве, соседям не уходит.
	keep := 0.8 * 2 * shortFrontDensity
	if sd.Dirs[3].Men < keep-1e-6 || sd.Dirs[3].Men > keep+0.5 {
		t.Fatalf("в Крыму осталось %v, ожидалось около %v", sd.Dirs[3].Men, keep)
	}
	if sd.Dirs[0].Men != 20 || sd.Dirs[2].Men != 60 {
		t.Fatalf("соседи не должны получать излишек: %v и %v", sd.Dirs[0].Men, sd.Dirs[2].Men)
	}
	if got := sd.Dirs[0].Men + sd.Dirs[2].Men + sd.Dirs[3].Men + sd.Dirs[3].Reserve[0]; got < total-1e-6 || got > total+1e-6 {
		t.Fatalf("силы потеряны: %v из %v", got, total)
	}
}
