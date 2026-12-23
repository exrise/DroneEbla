package sim

import (
	"fmt"
	"strings"

	"github.com/exrise/droneebla/internal/data"
)

// Командная игра: несколько человек управляют одной стороной. Чтобы союзники не гадали, кто что приказал,
// хост записывает приказы в журнал стороны, а на карте можно поставить метку.

// TeamNote — приказ игрока или метка на карте.
type TeamNote struct {
	ID     uint64
	Time   float64
	Name   string // имя игрока
	Text   string
	X, Y   float64
	HasPos bool
	Mark   bool // метка союзнику
	Count  int  // сколько раз подряд повторён один и тот же приказ
}

const (
	teamMax      = 60
	teamMergeMin = 30.0 // одинаковые приказы подряд в пределах этого времени склеиваются
)

// AddTeamNote дописывает запись в журнал стороны s.
func (w *World) AddTeamNote(s int, n TeamNote) {
	sd := w.Sides[s]
	n.Time, n.Count = w.Time, 1
	if k := len(sd.Team) - 1; k >= 0 && !n.Mark {
		last := &sd.Team[k]
		if last.Name == n.Name && last.Text == n.Text && n.Time-last.Time <= teamMergeMin {
			last.Count++
			last.Time, last.X, last.Y, last.HasPos = n.Time, n.X, n.Y, n.HasPos
			return
		}
	}
	w.NextEvent++
	n.ID = w.NextEvent
	sd.Team = append(sd.Team, n)
	if len(sd.Team) > teamMax {
		sd.Team = sd.Team[len(sd.Team)-teamMax:]
	}
}

// DescribeCommand — приказ словами для журнала команды. Вызывается до выполнения приказа (после него удалённой
// позиции госзаказа уже нет). ok=false — приказ в журнал не пишется. Приказ приходит по сети, поэтому
// всё в нём проверяется.
func (w *World) DescribeCommand(c Command) (n TeamNote, ok bool) {
	if c.Side < 0 || c.Side > 1 {
		return n, false
	}
	s := c.Side
	sd := w.Sides[s]
	def := w.cat.Sides[s]
	at := func(x, y float64) { n.X, n.Y, n.HasPos = x, y, true }
	building := func(what string) bool {
		b := w.Buildings[c.ID]
		if b == nil || b.Side != s {
			return false
		}
		n.Text = what + ": " + b.Name
		at(b.X, b.Y)
		return true
	}
	unit := func(what string) bool {
		u := w.Units[c.ID]
		if u == nil || u.Side != s {
			return false
		}
		n.Text = what + ": " + w.cat.ItemName(u.Type)
		at(u.X, u.Y)
		return true
	}
	onOff := func(on, off string) string {
		if c.Int != 0 {
			return on
		}
		return off
	}
	item := w.cat.ItemName(c.Item)
	dir := func() string {
		if c.Count >= 1 && c.Count <= NumDir {
			return DirNames[c.Count-1]
		}
		return "все направления"
	}
	switch c.Kind {
	case CmdMark:
		n.Text, n.Mark = "метка на карте", true
		at(c.X, c.Y)
	case CmdBuild:
		n.Text = "стройка: " + item
		at(c.X, c.Y)
	case CmdPlace:
		n.Text = "расстановка: " + item
		at(c.X, c.Y)
	case CmdUnplace:
		n.Text = "объект возвращён в резерв"
	case CmdRepair:
		return n, building(onOff("ремонт включён", "ремонт остановлен"))
	case CmdRepairFirst:
		return n, building(onOff("чинить в первую очередь", "обычная очередь ремонта"))
	case CmdMask:
		return n, building("маскировка")
	case CmdFort:
		if len(c.Pts) == 0 {
			return n, false
		}
		n.Text = fmt.Sprintf("укрепления: %d тайлов", len(c.Pts))
		at(c.Pts[0].X, c.Pts[0].Y)
	case CmdFortClear:
		n.Text = "очередь укреплений очищена"
	case CmdOrderAdd:
		if c.Count > 0 {
			n.Text = fmt.Sprintf("госзаказ: %s +%d", item, c.Count)
		} else {
			n.Text = "госзаказ: " + item + " без ограничения"
		}
	case CmdOrderDel, CmdOrderMove:
		i := sd.orderIndex(c.ID)
		if i < 0 {
			return n, false
		}
		what := "госзаказ: снята позиция "
		if c.Kind == CmdOrderMove {
			what = "госзаказ: переставлена позиция "
		}
		n.Text = what + w.cat.ItemName(sd.Orders[i].Item)
	case CmdMove:
		if !unit("марш") {
			return n, false
		}
		at(c.X, c.Y)
	case CmdStrike:
		n.Text = fmt.Sprintf("удар: %s, %d шт.", item, c.Count)
		at(c.X, c.Y)
	case CmdPalantirStrike, CmdPalantirRepeat:
		n.Text = "залп по плану «Палантира»"
	case CmdPalantir:
		n.Text = onOff("подписка на «Палантир» включена", "подписка на «Палантир» отключена")
	case CmdResearch:
		t := w.cat.TechByID[s][c.Item]
		if t == nil {
			return n, false
		}
		n.Text = "исследование: " + t.Name
	case CmdResFund:
		n.Text = fmt.Sprintf("финансирование науки: %d", c.Int)
	case CmdAgentFund:
		n.Text = onOff("финансирование агентуры включено", "финансирование агентуры отключено")
	case CmdImport:
		for _, im := range def.Imports {
			if im.ID == c.Item {
				n.Text = "закупка: " + im.Name
			}
		}
	case CmdAutoImport:
		for _, im := range def.Imports {
			if im.ID == c.Item {
				n.Text = onOff("автозакупка включена: ", "автозакупка отключена: ") + im.Name
			}
		}
	case CmdKeepStock:
		n.Text = onOff("держать запас: ", "запас не держать: ") + item
	case CmdSell:
		for i, k := range data.ResKeys {
			if k == c.Item {
				n.Text = "продажа: " + data.ResName(i, s)
			}
		}
	case CmdAircraft:
		for _, o := range def.AircraftOrders {
			if o.ID == c.Item {
				n.Text = "самолёты: " + o.Name
			}
		}
	case CmdMobilize:
		for _, m := range def.Mobilization {
			if m.ID == c.Item {
				n.Text = "набор: " + m.Name
			}
		}
	case CmdAlloc:
		if c.Count < 1 || c.Count > NumDir || len(c.Vals) != 1 {
			return n, false
		}
		sign := "больше"
		if c.Vals[0] < 0 {
			sign = "меньше"
		}
		n.Text = fmt.Sprintf("пополнение: %s %s", dir(), sign)
	case CmdPosture:
		p := int(clamp(float64(c.Int), 0, 2))
		n.Text = fmt.Sprintf("позиция: %s (%s)", strings.ToLower(PostureNames[p]), dir())
	case CmdMainEffort:
		if c.Int == 0 {
			n.Text = "главный удар снят"
		} else {
			n.Text = "главный удар задан"
			at(c.X, c.Y)
		}
	case CmdFireMode:
		return n, unit("режим огня изменён")
	case CmdPropaganda:
		n.Text = "пропагандистская кампания"
	case CmdReady:
		n.Text = onOff("готов к старту", "готовность снята")
	}
	return n, n.Text != ""
}
