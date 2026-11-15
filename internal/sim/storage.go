package sim

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/exrise/droneebla/internal/data"
)

// Склады: вместимость по ресурсам (fuel, steel, ammo, electronics, единицы) и «арсенал» для ракет, дронов и ЗУР
// (очки мощности: размер боеприпаса — его cap_points). Вместимость — сумма целых складов (с учётом повреждений) плюс
// небольшая полевая база; запас сверх вместимости ресурсов сгорает, заказы на боеприпасы при полном арсенале стоят,
// а при падении вместимости (удар по складу) излишек арсенала сгорает.

// storageRes — ключ вместимости для ресурса; пусто — ресурс не хранится на складах (деньги).
func storageRes(i int) string {
	switch i {
	case data.ResFuel:
		return "fuel"
	case data.ResSteel:
		return "steel"
	case data.ResAmmo:
		return "ammo"
	case data.ResElectronics:
		return "electronics"
	}
	return ""
}

// hiddenCaps — вместимость скрытых складов стороны с учётом исследований.
func (w *World) hiddenCaps(s int) map[string]float64 {
	hidden := w.cat.Sides[s].HiddenStorage
	if len(hidden) == 0 {
		hidden = w.cat.Rules.StorageBase
	}
	k := w.Sides[s].eff("storage_cap")
	out := make(map[string]float64, len(hidden))
	for key, v := range hidden {
		out[key] = v * (1 + k)
	}
	return out
}

// storageCaps — вместимость складов стороны по ключам.
func (w *World) storageCaps(s int) map[string]float64 {
	sd := w.Sides[s]
	out := map[string]float64{}
	hidden := w.cat.Sides[s].HiddenStorage
	if len(hidden) == 0 {
		hidden = w.cat.Rules.StorageBase
	}
	for k, v := range hidden { // скрытые склады: уничтожить нельзя, заполняются первыми
		out[k] = v
	}
	for _, b := range w.buildingsByID() {
		if b.Side != s || b.Built < 1 {
			continue
		}
		bt := w.cat.BuildingByID[b.Type]
		if len(bt.Storage) == 0 {
			continue
		}
		e := Efficiency(w.cat.Rules, b.frac()) * b.scale()
		for k, v := range bt.Storage {
			out[k] += v * e
		}
	}
	if k := sd.eff("storage_cap"); k != 0 {
		for key := range out {
			out[key] *= 1 + k
		}
	}
	return out
}

// munSize — сколько места в арсенале занимает один боеприпас.
func (w *World) munSize(id string) float64 {
	m := w.cat.MunitionByID[id]
	if m == nil {
		return 0
	}
	return math.Max(m.CapPoints, 0.2)
}

// ArsenalUsed — занято в арсенале стороны.
func (w *World) ArsenalUsed(s int) float64 {
	used := 0.0
	st := w.Sides[s].Stocks
	for _, id := range sortedKeys(st) {
		used += st[id] * w.munSize(id)
	}
	return used
}

// arsenalBlocks — полный ли арсенал для выпуска очередной партии боеприпаса item.
func (w *World) arsenalBlocks(s int, item string) bool {
	if w.Cheat || w.cat.MunitionByID[item] == nil {
		return false
	}
	capA := w.Sides[s].StorageCap["arsenal"]
	return w.ArsenalUsed(s)+w.cat.ItemBatch(item)*w.munSize(item) > capA
}

// clampStorage убирает запас ресурсов сверх вместимости. Часть, возникшая из-за падения вместимости (удар по складу,
// захват), сгорает; остальной перелив от производства и поставок автоматически продаётся по sell_rate. Потери и выручка
// копятся и раз в 6 игровых часов попадают в журнал.
func (w *World) clampStorage(s int) {
	sd := w.Sides[s]
	if sd.StorageCapSeen == nil {
		sd.StorageCapSeen = map[string]float64{}
	}
	for i := range sd.Res {
		key := storageRes(i)
		if key == "" {
			continue
		}
		capK := sd.StorageCap[key]
		prev, seen := sd.StorageCapSeen[key]
		sd.StorageCapSeen[key] = capK
		if sd.Res[i] <= capK {
			continue
		}
		excess := sd.Res[i] - capK
		burn := 0.0
		if seen && prev > capK {
			burn = math.Min(excess, prev-capK)
		}
		sell := excess - burn
		sd.StorageLost[i] += burn
		if rate := w.cat.Rules.SellRate[key]; rate > 0 && sell > 0 && !w.Cheat {
			gain := sell * rate
			sd.Res[data.ResMoney] += gain
			sd.SurplusSold += gain
			sd.SurplusSoldLog[i] += gain
		} else {
			sd.StorageLost[i] += sell
		}
		sd.Res[i] = capK
	}
	if w.Time-sd.StorageLogAt < 360 {
		return
	}
	var parts []string
	for i, v := range sd.StorageLost {
		if v >= 20 {
			parts = append(parts, fmt.Sprintf("%s %.0f", strings.ToLower(data.ResNames[i]), v))
		}
	}
	if len(parts) > 0 {
		w.Log(s, 2, "Удар по складам, запас сгорел: "+strings.Join(parts, ", "))
		sd.StorageLost = data.Res{}
	}
	var sold []string
	total := 0.0
	for i, v := range sd.SurplusSoldLog {
		if v > 0 {
			total += v
			sold = append(sold, strings.ToLower(data.ResNames[i]))
		}
	}
	if total >= 0.5 {
		w.Log(s, 0, fmt.Sprintf("Излишки склада проданы (%s): +%.1f", strings.Join(sold, ", "), total))
	}
	sd.SurplusSoldLog = data.Res{}
	sd.StorageLogAt = w.Time
}

// enforceArsenal: если вместимость арсенала упала (удар по складу), излишек боеприпасов пропорционально сгорает.
func (w *World) enforceArsenal(s int) {
	sd := w.Sides[s]
	capA := sd.StorageCap["arsenal"]
	prev := sd.ArsenalCapSeen
	sd.ArsenalCapSeen = capA
	if prev <= 0 || capA >= prev-1e-6 {
		return
	}
	used := w.ArsenalUsed(s)
	if used <= capA || used <= 0 {
		return
	}
	k := capA / used
	ids := make([]string, 0, len(sd.Stocks))
	for id := range sd.Stocks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	lost := 0.0
	for _, id := range ids {
		n := sd.Stocks[id]
		keep := math.Floor(n * k)
		lost += (n - keep) * w.munSize(id)
		sd.Stocks[id] = keep
	}
	w.Log(s, 2, fmt.Sprintf("Удар по арсеналам: сгорело боеприпасов на %.0f очков мощности из %.0f", lost, used))
}

// ImportPartMin — минимум места под неполную партию закупки: меньше этого купить нельзя (десятая часть партии, не меньше 1).
func ImportPartMin(im data.ImportOffer) float64 { return math.Max(1, im.Amount*0.1) }

// ArsenalRoom — сколько штук боеприпаса item ещё помещается в арсенал при занятом used, вместимости capA
// и заказанных, но не прибывших поставках deliveries.
func ArsenalRoom(cat *data.Catalog, item string, used, capA float64, deliveries []Delivery) float64 {
	size := func(id string) float64 {
		if m := cat.MunitionByID[id]; m != nil {
			return math.Max(m.CapPoints, 0.2)
		}
		return 0
	}
	for _, d := range deliveries {
		used += d.Amount * size(d.Item)
	}
	return math.Max(0, (capA-used)/size(item))
}

// importFits — помещается ли партия ресурса или боеприпаса im на склады (арсенал) с учётом заказанного, но ещё не прибывшего.
func (w *World) importFits(s int, im data.ImportOffer) (bool, string) {
	if w.cat.MunitionByID[im.Item] != nil {
		if w.importRoom(s, im) < im.Amount {
			return false, "Арсенал полон: постройте арсенал или расходуйте боеприпасы"
		}
		return true, ""
	}
	if len(im.Item) <= 4 || im.Item[:4] != "res:" {
		return true, ""
	}
	sd := w.Sides[s]
	for i, k := range data.ResKeys {
		if im.Item != "res:"+k {
			continue
		}
		key := storageRes(i)
		if key == "" {
			return true, ""
		}
		have := sd.Res[i]
		for _, d := range sd.Deliveries {
			if d.Item == im.Item {
				have += d.Amount
			}
		}
		if capK := sd.StorageCap[key]; have+im.Amount > capK {
			return false, fmt.Sprintf("Склады заполнены: вместимость %.0f, с заказанным %.0f. Постройте склад или расходуйте запас", capK, have)
		}
	}
	return true, ""
}

// importRoom — сколько единиц ресурса или боеприпаса im ещё помещается на склады с учётом заказанного (для юнитов — без предела).
func (w *World) importRoom(s int, im data.ImportOffer) float64 {
	if w.cat.MunitionByID[im.Item] != nil {
		if w.Cheat {
			return math.Inf(1)
		}
		sd := w.Sides[s]
		return ArsenalRoom(w.cat, im.Item, w.ArsenalUsed(s), sd.StorageCap["arsenal"], sd.Deliveries)
	}
	if len(im.Item) <= 4 || im.Item[:4] != "res:" {
		return math.Inf(1)
	}
	sd := w.Sides[s]
	for i, k := range data.ResKeys {
		if im.Item != "res:"+k {
			continue
		}
		key := storageRes(i)
		if key == "" {
			return math.Inf(1)
		}
		have := sd.Res[i]
		for _, d := range sd.Deliveries {
			if d.Item == im.Item {
				have += d.Amount
			}
		}
		return math.Max(0, sd.StorageCap[key]-have)
	}
	return math.Inf(1)
}

// ImportRoom — свободное место на складах под закупку (для интерфейса); +Inf, если ограничения нет.
func (w *World) ImportRoom(s int, im data.ImportOffer) float64 { return w.importRoom(s, im) }
