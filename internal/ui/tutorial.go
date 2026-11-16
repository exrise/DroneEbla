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
	tutReady    = iota // расставить резерв и нажать «Готов»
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
	tutReady:    {"Расставить резерв и нажать «Готов»", "Перед войной есть время на подготовку: поставьте резерв на карту (панель справа внизу) и нажмите «Готов».", -1},
	tutResearch: {"Выбрать исследование", "Вкладка «Наука»: выберите, что изучать. Пока исследование не выбрано, наука стоит.", 4},
	tutOrder:    {"Добавить позицию в госзаказ", "Вкладка «Госзаказ»: добавьте технику или боеприпасы в очередь производства.", 1},
	tutMove:     {"Отправить юнит маршем", "Выберите юнит (например, через вкладку «Арсенал») и щёлкните правой кнопкой по своей территории.", 2},
	tutFront:    {"Позиция или главный удар на фронте", "Вкладка «Фронт»: задайте позицию (оборона, наступление) или назначьте главный удар на карте.", 0},
	tutLayer:    {"Включить слой карты", "Кнопки слоёв под верхней панелью справа: ПВО, разведка, логистика, энергия, ресурсы.", -1},
	tutStrike:   {"Нанести первый удар", "После начала войны выберите пусковую, площадку БПЛА или аэродром и нажмите «Удар» (F).", -1},
	tutSave:     {"Сохранить игру (F5)", "Сохраняет хост: F5 или кнопка «Сохранить» в меню партии. Сохранение загрузит кнопка «Продолжить».", -1},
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
		if g.tutOpen {
			g.helpOpen = false
		}
	}
	if !v.Placement {
		g.tutNote(tutReady, quiet)
	}
	if v.Stats.Launched > 0 {
		g.tutNote(tutStrike, quiet)
	}
}

// tutButtonW — ширина кнопки «Первые шаги N/M».
const tutButtonW = 170

// tutButton рисует кнопку «Первые шаги N/M»; по клику список открывается, а подсказка по клавишам закрывается.
func (g *Game) tutButton(x, y int) {
	u := &g.ui
	done, total := g.tutProgress()
	u.Panel(x-6, y-5, tutButtonW+12, 38)
	if u.Button(x, y, tutButtonW, 28, fmt.Sprintf("Первые шаги %d/%d", done, total)) {
		g.tutOpen, g.helpOpen = true, false
	}
	u.Tooltip(x, y, tutButtonW, 28, "Чек-лист: что сделать в первые минуты. Пункты отмечаются сами.")
}

// drawTutorial — раскрытая плашка чек-листа в правом нижнем слоте.
func (g *Game) drawTutorial() {
	u := &g.ui
	done, total := g.tutProgress()
	rows := total
	const rowH, head, foot = 24, 46, 42
	h := head + rows*rowH + foot
	x, y := u.W-infoW-8, u.H-h-8
	g.noteRight(y - 40)
	// Над плашкой — кнопка подсказки по клавишам (на подложке).
	u.Panel(x+infoW-150-6, y-34-5, 150+12, 38)
	if u.Button(x+infoW-150, y-34, 150, 28, "F1 — подсказки") {
		g.helpOpen, g.helpPinned, g.tutOpen = true, true, false
		return
	}
	u.Panel(x, y, infoW, h)
	drawBold(u.screen, "Первые шаги", float64(x+16), float64(y+10), 15, colText, 0)
	drawText(u.screen, fmt.Sprintf("%d из %d", done, total), float64(x+16)+textWidth("Первые шаги", 15)+12, float64(y+12), 13, colDim, 0)
	if u.Button(x+infoW-34, y+6, 26, 26, "×") {
		g.tutOpen = false
		return
	}
	// Полоса прогресса.
	fillRect(u.screen, float64(x+16), float64(y+37), float64(infoW-32), 3, color.RGBA{40, 40, 40, 40})
	if total > 0 {
		fillRect(u.screen, float64(x+16), float64(y+37), float64(infoW-32)*float64(done)/float64(total), 3, colGood)
	}
	pulse := 0.5 + 0.5*math.Sin(float64(u.in.tick)/12)
	ry := y + head
	next := true // первый невыполненный пункт выделяется
	for i := 0; i < tutCount; i++ {
		if !g.tutActive(i) {
			continue
		}
		st := tutSteps[i]
		isDone := g.set.Tutorial&(1<<i) != 0
		cx, cy := float64(x+26), float64(ry+rowH/2)
		c := colText
		switch {
		case isDone:
			c = colDim
			disc(u.screen, cx, cy, 7, colGood)
			line(u.screen, cx-3.5, cy, cx-1, cy+3, color.White, 2)
			line(u.screen, cx-1, cy+3, cx+4, cy-3, color.White, 2)
		case next:
			next = false
			disc(u.screen, cx, cy, 6+1.5*pulse, withAlpha(colWarn, uint8(110+90*pulse)))
			disc(u.screen, cx, cy, 4, colWarn)
		default:
			disc(u.screen, cx, cy, 6, color.RGBA{60, 60, 60, 60})
			disc(u.screen, cx, cy, 4, color.RGBA{10, 10, 10, 10})
		}
		drawText(u.screen, st.title, float64(x+42), float64(ry+5), 13, c, 0)
		u.Tooltip(x+8, ry, infoW-16, rowH, st.tip)
		if st.tab >= 0 && u.mouseIn(x+8, ry, infoW-16, rowH) && u.in.click && !u.in.consumed {
			u.in.consumed = true
			g.tab = st.tab
			g.tutPulseTab, g.tutPulseUntil = st.tab, time.Now().Add(6*time.Second)
		}
		ry += rowH
	}
	if u.Button(x+16, y+h-foot+8, 200, 26, "Больше не показывать") {
		g.set.TutorialDone, g.tutOpen = true, false
		g.saveSettings()
		g.toast("Список скрыт. Вернуть его можно в «Настройках».")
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
