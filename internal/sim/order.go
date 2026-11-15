package sim

import (
	"cmp"
	"slices"
)

// Порядок обхода. Обход map в Go случаен, а в симуляции порядок влияет на исход: кто первым возьмёт
// общий запас ракет, в какой последовательности вызывается генератор случайных чисел, как складываются
// числа с плавающей точкой. Поэтому симуляция обходит здания, юниты и боеприпасы по возрастанию номера —
// и одинаковое зерно даёт одинаковую партию (воспроизведение багов, честное сравнение ботов).
//
// Списки кэшируются и сбрасываются при каждом добавлении и удалении. Обход идёт по снимку: удаление
// элемента во время обхода не портит его, но удалённый позже по ходу элемент ещё встретится — там, где
// тело цикла может удалять чужие элементы, нужна проверка «ещё на месте».

// buildingsByID — здания в порядке номеров.
func (w *World) buildingsByID() []*Building {
	if w.bldSorted == nil || len(w.bldSorted) != len(w.Buildings) {
		s := make([]*Building, 0, len(w.Buildings))
		for _, b := range w.Buildings {
			s = append(s, b)
		}
		slices.SortFunc(s, func(a, b *Building) int { return cmp.Compare(a.ID, b.ID) })
		w.bldSorted = s
	}
	return w.bldSorted
}

// unitsByID — юниты в порядке номеров.
func (w *World) unitsByID() []*Unit {
	if w.unitSorted == nil || len(w.unitSorted) != len(w.Units) {
		s := make([]*Unit, 0, len(w.Units))
		for _, u := range w.Units {
			s = append(s, u)
		}
		slices.SortFunc(s, func(a, b *Unit) int { return cmp.Compare(a.ID, b.ID) })
		w.unitSorted = s
	}
	return w.unitSorted
}

// projsByID — летящие боеприпасы в порядке номеров.
func (w *World) projsByID() []*Projectile {
	if w.projSorted == nil || len(w.projSorted) != len(w.Projs) {
		s := make([]*Projectile, 0, len(w.Projs))
		for _, p := range w.Projs {
			s = append(s, p)
		}
		slices.SortFunc(s, func(a, b *Projectile) int { return cmp.Compare(a.ID, b.ID) })
		w.projSorted = s
	}
	return w.projSorted
}

// delUnit удаляет юнит.
func (w *World) delUnit(id uint32) {
	delete(w.Units, id)
	w.unitSorted = nil
}

// delProj удаляет боеприпас.
func (w *World) delProj(id uint32) {
	delete(w.Projs, id)
	w.projSorted = nil
}

// delBuilding удаляет здание.
func (w *World) delBuilding(id uint32) {
	delete(w.Buildings, id)
	w.bldSorted = nil
}

// knownByID — разведданные стороны в порядке номеров (без кэша: контакты меняются каждый шаг).
func knownByID(sd *Side) []*Contact {
	s := make([]*Contact, 0, len(sd.Known))
	for _, c := range sd.Known {
		s = append(s, c)
	}
	slices.SortFunc(s, func(a, b *Contact) int { return cmp.Compare(a.ID, b.ID) })
	return s
}

// sortedKeys — ключи карты по возрастанию.
func sortedKeys[K cmp.Ordered, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
