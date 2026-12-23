package ui

import (
	"fmt"
	"image/color"
	"math"
	"time"

	"github.com/exrise/droneebla/internal/sim"
)

// Чек-лист «Первые шаги»: плашка в правом нижнем слоте (там же, где подсказка по клавишам F1).
// Пункты отмечаются сами — по состоянию партии (sim.View) и по приказам, которые отправил интерфейс.
// Прогресс (маска выполненных пунктов) и флаг «больше не показывать» лежат в settings.json.

const (
	tutReady    = iota // расставить резерв и нажать «Готово»
	tutResearch        // выбрать исследование
	tutOrder           // добавить позицию в госзаказ
	tutMove            // отправить юнит маршем
	tutFront           // позиция или главный удар на фронте
	tutLayer           // включить слой карты
	tutStrike          // первый удар после начала войны
	tutSave            // сохранить игру (F5)
	tutCount
)

type tutStep struct {
	title string
	tip   string
	tab   int // вкладка левой панели, которую открывает клик по пункту (−1 — никакой)
}

var tutSteps = [tutCount]tutStep{
	tutReady:    {"Расставить резерв перед войной", "Перед войной есть время на подготовку: поставьте резерв на карту (панель справа внизу) и нажмите «Готово».", -1},
	tutResearch: {"Выбрать исследование", "Раздел «Наука»: выберите, что изучать. Пока исследование не выбрано, наука стоит.", 4},
	tutOrder:    {"Добавить позицию в госзаказ", "Раздел «Госзаказ»: добавьте технику или боеприпасы в очередь производства.", 1},
	tutMove:     {"Отправить юнит маршем", "Выберите юнит (например, через раздел «Арсенал») и щёлкните правой кнопкой по своей территории.", 2},
	tutFront:    {"Позиция или главный удар на фронте", "Раздел «Фронт»: задайте позицию (оборона, наступление) или назначьте главный удар на карте.", 0},
	tutLayer:    {"Включить слой карты", "Кнопки слоёв над картой: ПВО, спутники, логистика, энергия, ресурсы.", -1},
	tutStrike:   {"Нанести первый удар", "После начала войны выберите пусковую, площадку БПЛА или аэродром и нажмите «Удар» (F).", -1},
	tutSave:     {"Сохранить игру (F5)", "Сохраняет хост: F5 или кнопка с дискетой в верхней строке. Сохранение загрузит кнопка «Продолжить».", -1},
}

// tutActive — входит ли пункт в список в этой партии: сохранять может только хост.
func (g *Game) tutActive(i int) bool {
	if i == tutSave {
		return g.sess != nil && g.sess.IsHost()
	}
	return true
}

// tutProgress считает выполненные пункты среди действующих.
func (g *Game) tutProgress() (done, total int) {
	for i := 0; i < tutCount; i++ {
		if !g.tutActive(i) {
			continue
		}
		total++
		if g.set.Tutorial&(1<<i) != 0 {
			done++
		}
	}
	return
}

// tutEnabled — показывать ли чек-лист (его можно закрыть насовсем и вернуть в настройках).
func (g *Game) tutEnabled() bool {
	return g.view != nil && g.sess != nil && !g.set.TutorialDone
}

// tutNote отмечает пункт выполненным. quiet — без сообщения (при загрузке партии).
func (g *Game) tutNote(step int, quiet bool) {
	bit := 1 << step
	if g.set.Tutorial&bit != 0 {
		return
	}
	g.set.Tutorial |= bit
	g.saveSettings()
	if quiet || g.set.TutorialDone || !g.tutActive(step) {
		return
	}
	done, total := g.tutProgress()
	if done >= total {
		g.set.TutorialDone, g.tutOpen = true, false
		g.toast("Первые шаги пройдены. Вернуть список можно в настройках.")
		return
	}
	g.toast(fmt.Sprintf("Первые шаги %d/%d: выполнено «%s»", done, total, tutSteps[step].title))
}

// tutNoteCmd отмечает пункты по приказу, который игрок только что отдал.
func (g *Game) tutNoteCmd(c sim.Command) {
	switch c.Kind {
	case sim.CmdResearch:
		g.tutNote(tutResearch, false)
	case sim.CmdOrderAdd:
		g.tutNote(tutOrder, false)
	case sim.CmdMove:
		g.tutNote(tutMove, false)
	case sim.CmdPosture:
		g.tutNote(tutFront, false)
	case sim.CmdMainEffort:
		if c.Int == 1 {
			g.tutNote(tutFront, false)
		}
	}
}

// send отправляет приказ игрока и учитывает его в чек-листе.
func (g *Game) send(c sim.Command) {
	g.tutNoteCmd(c)
	g.sess.Send(c)
}

// tutorialUpdate вызывается каждый кадр: отмечает пункты по состоянию партии и при старте выбирает вид слота.
func (g *Game) tutorialUpdate() {
	v := g.view
	if v == nil || g.set.TutorialDone {
		return
	}
	quiet := !g.tutInit
	if !g.tutInit {
		g.tutInit = true
		// В одиночной игре и песочнице список открыт сразу, в сетевой — свёрнут в кнопку.
		g.tutOpen = v.Sandbox
	}
	if !v.Placement {
		g.tutNote(tutReady, quiet)
	}
	if v.Stats.Launched > 0 {
		g.tutNote(tutStrike, quiet)
	}
}

// drawTutorial — раскрытая плашка чек-листа в правом нижнем слоте.
func (g *Game) drawTutorial() {
	u := &g.ui
	done, total := g.tutProgress()
	const rowH, head, foot = 27, 66, 46
	h := head + total*rowH + foot
	x, y := u.W-infoW-8, u.H-h-8
	g.noteRight(y)
	u.Panel(x, y, infoW, h)
	drawDisplay(u.screen, "Первые шаги", float64(x+16), float64(y+12), 22, colText, 0)
	drawText(u.screen, fmt.Sprintf("%d из %d", done, total), float64(x+28)+displayWidth("Первые шаги", 22), float64(y+19), 13, colDim, 0)
	if u.closeButton(x+infoW-38, y+10) {
		g.tutOpen = false
		return
	}
	if total > 0 {
		u.Bar(x+16, y+47, infoW-32, 4, float64(done)/float64(total), colAccent)
	}
	ry := y + head
	next := true // первый невыполненный пункт выделяется
	for i := 0; i < tutCount; i++ {
		if !g.tutActive(i) {
			continue
		}
		st := tutSteps[i]
		c, ic, icon := color.RGBA{200, 207, 212, 255}, colDim, rune(icSquare)
		switch {
		case g.set.Tutorial&(1<<i) != 0:
			c, ic, icon = colOff, colGood, icSquareCheck
		case next:
			next = false
			c, ic = colText, colAccent
			u.box(float64(x+8), float64(ry), infoW-16, rowH-2, radBox, rgba4(colAccent, 0.12), rgba4(colAccent, 0.35))
		}
		cy := float64(ry) + float64(rowH-2)/2
		hover := u.mouseIn(x+8, ry, infoW-16, rowH)
		if hover && st.tab >= 0 {
			u.rowHi(float64(x+8), float64(ry), infoW-16, rowH-2)
		}
		drawIcon(u.screen, icon, float64(x+27), cy, 19, ic)
		drawText(u.screen, st.title, float64(x+46), cy-8, 13, c, 0)
		if st.tab >= 0 {
			drawIcon(u.screen, icChevronRight, float64(x+infoW-26), cy, 16, colDim)
		}
		u.Tooltip(x+8, ry, infoW-16, rowH, st.tip)
		if st.tab >= 0 && u.clicked(x+8, ry, infoW-16, rowH) {
			g.openTab(st.tab)
			g.tutPulseTab, g.tutPulseUntil = st.tab, time.Now().Add(6*time.Second)
		}
		ry += rowH
	}
	by := y + h - foot + 6
	if u.ButtonState(x+16, by, 176, 28, "Больше не показывать", false, true) {
		g.set.TutorialDone, g.tutOpen = true, false
		g.saveSettings()
		g.toast("Список скрыт. Вернуть его можно в настройках, раздел «Интерфейс».")
	}
	if u.ButtonState(x+infoW-16-140, by, 140, 28, "Клавиши (F1)", false, true) {
		g.helpOpen = true
	}
}

// tutTabDot — пульсирующая точка у вкладки, которую открыл клик по пункту чек-листа.
func (g *Game) tutTabDot(i, bx, by, bw int) {
	if g.tutPulseTab != i || !time.Now().Before(g.tutPulseUntil) {
		return
	}
	u := &g.ui
	pulse := 0.5 + 0.5*math.Sin(float64(u.in.tick)/12)
	cx, cy := float64(bx+bw-6), float64(by+5)
	disc(u.screen, cx, cy, 5+1.5*pulse, withAlpha(colWarn, uint8(110+90*pulse)))
	disc(u.screen, cx, cy, 3.5, colWarn)
}
