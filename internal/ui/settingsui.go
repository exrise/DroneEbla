package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/exrise/droneebla/internal/netplay"
)

// Экран настроек: разделы сверху, в разделе — строки «что это» слева и переключатель справа.
// Один и тот же экран открывается из главного меню и из меню партии.

var settingsPages = []string{"Экран", "Интерфейс", "Управление", "Сеть"}

const (
	setPageScreen = iota
	setPageUI
	setPageKeys
	setPageNet
)

func (g *Game) drawSettings() {
	x, y, w, foot := g.menuPanel("Настройки", "", 660, true)
	g.drawSettingsPage(x, y, w, foot+44)
}

// drawSettingsPage рисует разделы и строки выбранного раздела между y и bottom; что не поместилось — прокручивается.
func (g *Game) drawSettingsPage(x, y, w, bottom int) {
	u := &g.ui
	if i := u.Segments(x, y, min(w, 640), 36, settingsPages, g.setPage, nil); i >= 0 && i != g.setPage {
		g.setPage = i
		g.nameField.Focused = false
	}
	top := y + 52
	area := image.Rect(x-8, top, x+w+14, bottom)
	key := "settings" + settingsPages[g.setPage]
	sc := int(g.scrollBegin(key, area, 40))
	old := u.screen
	u.screen = u.sub(area.Min.X, area.Min.Y, area.Dx(), area.Dy())
	u.clip = area
	end := top - sc + 6
	switch g.setPage {
	case setPageScreen:
		end = g.settingsScreen(x, end, w-8)
	case setPageUI:
		end = g.settingsUI(x, end, w-8)
	case setPageKeys:
		end = g.hotkeyTable(x, end, w-8, 2)
	case setPageNet:
		end = g.settingsNet(x, end, w-8)
	}
	u.screen, u.clip = old, image.Rectangle{}
	g.scrollEnd(key, area, float64(end+sc-top), 0)
}

// settingRow — строка настройки: название и пояснение слева, справа место шириной ctrlW под переключатель высотой ctrlH.
func (g *Game) settingRow(title, note string, nc color.Color, x, y, w, ctrlH int, ctrl func(x, y, w int)) int {
	u := &g.ui
	cw := min(460, w*56/100)
	drawText(u.screen, title, float64(x), float64(y+6), 15, colText, 0)
	h := 28
	for _, l := range wrap(note, 13, float64(w-cw-36)) {
		if l == "" {
			continue
		}
		drawText(u.screen, l, float64(x), float64(y+h), 13, nc, 0)
		h += 18
	}
	ctrl(x+w-cw, y, cw)
	y += max(h, ctrlH) + 14
	fillRect(u.screen, float64(x), float64(y), float64(w), 1, color.RGBA{26, 26, 26, 26})
	return y + 15
}

func (g *Game) settingsScreen(x, y, w int) int {
	u := &g.ui
	y = g.settingRow("Режим экрана", "Переключается и клавишей F11.", colDim, x, y, w, 34, func(x, y, w int) {
		cur := 0
		if g.set.Fullscreen {
			cur = 1
		}
		if i := u.Segments(x, y, w, 34, []string{"Окно", "Полный экран"}, cur, nil); i >= 0 && i != cur {
			g.setFullscreen(i == 1)
		}
	})

	mw, mh := monitorDIP()
	choices := windowChoices(mw, mh)
	cur := [2]int{g.set.WinW, g.set.WinH}
	have := false
	for _, c := range choices {
		have = have || c == cur
	}
	if !have && (mw <= 0 || cur[0] <= mw) {
		choices = append(append([][2]int{}, choices...), cur) // текущий размер (например, подобранный мышью)
	}
	note := "Можно менять и мышью — потянув за край окна."
	if g.set.Fullscreen {
		note = "В полном экране не используется."
	}
	const cols = 3
	rows := (len(choices) + cols - 1) / cols
	y = g.settingRow("Размер окна", note, colDim, x, y, w, rows*38-4, func(x, y, w int) {
		bw := (w - 4*(cols-1)) / cols
		for i, c := range choices {
			on := !g.set.Fullscreen && cur == c
			if u.ButtonState(x+i%cols*(bw+4), y+i/cols*38, bw, 34, fmt.Sprintf("%d×%d", c[0], c[1]), on, !g.set.Fullscreen) {
				g.setWindowSize(c[0], c[1])
			}
		}
	})

	return g.settingRow("Качество отрисовки", fmt.Sprintf("Меньше — быстрее, но картинка мягче. Сейчас кадр %d×%d.", g.frameW, g.frameH), colDim, x, y, w, 34, func(x, y, w int) {
		labels, cur := percentLabels(qualitySteps, g.set.Quality)
		if i := u.Segments(x, y, w, 34, labels, cur, nil); i >= 0 {
			g.setQuality(qualitySteps[i])
		}
	})
}

// percentLabels — подписи «Авто, 75%, 100%…» и номер выбранной.
func percentLabels(steps []float64, v float64) ([]string, int) {
	labels, cur := make([]string, len(steps)), 0
	for i, s := range steps {
		labels[i] = "Авто"
		if s > 0 {
			labels[i] = fmt.Sprintf("%.0f%%", s*100)
		}
		if s == v {
			cur = i
		}
	}
	return labels, cur
}

func (g *Game) settingsUI(x, y, w int) int {
	u := &g.ui
	note, nc := fmt.Sprintf("Сейчас %.0f%%. Ctrl с «+» и «−» — крупнее и мельче, Ctrl+0 — авто.", g.effScale*100), color.Color(colDim)
	if g.capped {
		note, nc = fmt.Sprintf("Выбрано %.0f%%, но при таком размере окна помещается только %.0f%%.", g.set.Scale*100, g.effScale*100), colWarn
	}
	y = g.settingRow("Масштаб интерфейса", note, nc, x, y, w, 34, func(x, y, w int) {
		labels, cur := percentLabels(scaleSteps, g.set.Scale)
		ww, wh := ebiten.WindowSize()
		fits := func(i int) bool {
			s := scaleSteps[i]
			return s == 0 || layoutScale(float64(ww), float64(wh), g.dsf, s) >= s*g.dsf-1e-9
		}
		if i := u.Segments(x, y, w, 34, labels, cur, fits); i >= 0 {
			g.setScale(scaleSteps[i])
		}
	})
	y = g.settingRow("Полупрозрачные панели", "Под панелями видна размытая карта. Клавиша F9. Выключите, если игра идёт медленно.", colDim, x, y, w, 34, func(x, y, w int) {
		cur := 0
		if !g.glass {
			cur = 1
		}
		if i := u.Segments(x, y, w, 34, []string{"Включены", "Выключены"}, cur, func(int) bool { return !g.fxFailed }); i >= 0 && i != cur {
			g.setGlass(i == 0)
		}
	})
	if g.glass {
		y = g.settingRow("Плотность панелей", "Правее — темнее, карта просвечивает меньше.", colDim, x, y, w, 34, func(x, y, w int) {
			if v, ch := u.Slider("glass", x, y, w-56, 34, g.set.GlassOpacity); ch {
				g.setGlassOpacity(v)
			}
			drawText(u.screen, fmt.Sprintf("%.0f%%", g.set.GlassOpacity*100), float64(x+w), float64(y+8), 15, colText, 2)
		})
	}
	y = g.settingRow("Прокрутка карты у края", "Карта едет, когда курсор у края окна. Авто — только в полном экране.", colDim, x, y, w, 34, func(x, y, w int) {
		if i := u.Segments(x, y, w, 34, edgeLabels[:], g.set.EdgeScroll, nil); i >= 0 {
			g.set.EdgeScroll = i
			g.saveSettings()
		}
	})
	return g.settingRow("Первые шаги", "Список дел на первые минуты партии. Пункты отмечаются сами.", colDim, x, y, w, 34, func(x, y, w int) {
		cur := 0
		if g.set.TutorialDone {
			cur = 1
		}
		if i := u.Segments(x, y, w, 34, []string{"Показывать", "Скрыть"}, cur, nil); i >= 0 && i != cur {
			if i == 0 {
				g.set.Tutorial = 0 // список возвращается с чистого листа
				g.tutInit = false
			}
			g.set.TutorialDone = i == 1
			g.saveSettings()
		}
	})
}

func (g *Game) settingsNet(x, y, w int) int {
	u := &g.ui
	y = g.settingRow("Имя игрока", "Его видят остальные в лобби. Пусто — «Игрок N».", colDim, x, y, w, 38, func(x, y, w int) {
		g.nameField.Draw(u, x, y, w, 38)
		if g.nameField.Text != g.set.PlayerName {
			g.set.PlayerName = g.nameField.Text
			netplay.PlayerName = g.set.PlayerName
			g.saveSettings()
		}
	})
	return y
}

// ---------------------------------------------------------------------
// Таблица клавиш: одна и та же в настройках и в подсказке F1.

type hotkey struct {
	keys string // через пробел; «+», «,» и «…» — связки, остальное рисуется клавишами
	text string
}

var hotkeyGroups = []struct {
	title string
	list  []hotkey
}{
	{"Интерфейс", []hotkey{
		{"Q E", "Предыдущий, следующий раздел"},
		{"Tab", "Свернуть или показать панель раздела"},
		{"T", "Окно исследований"},
		{"Esc", "Отменить, снять выделение, меню"},
		{"F1", "Подсказка по клавишам"},
		{"F8", "Голосовой комментарий (удерживать)"},
		{"F9", "Полупрозрачные панели"},
		{"F11", "Полный экран"},
		{"Ctrl + 0", "Масштаб интерфейса: авто"},
	}},
	{"Юниты", []hotkey{
		{"ПКМ", "Марш выбранных юнитов"},
		{"F", "Планирование пуска, повторно — пуск"},
		{"Shift + ЛКМ", "Добавить к выделению или рамка"},
		{"Ctrl + 1 … 9", "Записать выбранное в группу"},
		{"1 … 9", "Выбрать группу"},
	}},
	{"Карта", []hotkey{
		{"ЛКМ", "Выбрать объект; потянуть — сдвинуть карту"},
		{"Колесо", "Масштаб карты"},
		{"W A S D", "Прокрутка карты (или стрелки)"},
		{"M", "Миникарта"},
	}},
	{"Время", []hotkey{
		{"Пробел", "Пауза"},
		{"[ ]", "Медленнее, быстрее"},
		{"F5", "Сохранить игру"},
	}},
}

// keycaps рисует сочетание клавиш от правого края x и возвращает занятую ширину.
func (u *UI) keycaps(keys string, x, y float64) float64 {
	const size, gap = 12.0, 3.0
	toks := strings.Fields(keys)
	x0 := x
	for i := len(toks) - 1; i >= 0; i-- {
		t := toks[i]
		tw := textWidth(t, size)
		if t == "+" || t == "…" {
			x -= tw + gap
			drawText(u.screen, t, x, y+3, size, colDim, 0)
			x -= gap
			continue
		}
		bw := math.Max(22, tw+12)
		x -= bw
		u.box(x, y, bw, 21, radBox, [4]float32{1, 1, 1, 0.1}, [4]float32{1, 1, 1, 0.24})
		drawText(u.screen, t, x+bw/2, y+3, size, colText, 1)
		x -= gap
	}
	return x0 - x
}

const hotkeyRow = 27

// hotkeyTable рисует группы клавиш в cols столбцов; возвращает y под таблицей.
func (g *Game) hotkeyTable(x, y, w, cols int) int {
	u := &g.ui
	cw := (w - 40*(cols-1)) / cols
	ys := make([]int, cols)
	for i := range ys {
		ys[i] = y
	}
	for _, gr := range hotkeyGroups {
		// Группа целиком идёт в самый короткий столбец.
		c := 0
		for i := range ys {
			if ys[i] < ys[c] {
				c = i
			}
		}
		cx := x + c*(cw+40)
		drawDisplay(u.screen, gr.title, float64(cx), float64(ys[c]), 18, colAccent, 0)
		ys[c] += 30
		for _, k := range gr.list {
			kw := u.keycaps(k.keys, float64(cx+cw), float64(ys[c]))
			drawText(u.screen, fitText(k.text, 13, float64(cw)-kw-8), float64(cx), float64(ys[c]+2), 13, colText, 0)
			ys[c] += hotkeyRow
		}
		ys[c] += 12
	}
	end := y
	for _, v := range ys {
		end = max(end, v)
	}
	return end
}
