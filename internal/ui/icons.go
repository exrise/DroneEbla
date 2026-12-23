package ui

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/exrise/droneebla/internal/data"
)

type imageDst = *ebiten.Image

// Значки на карте в духе штабных: рамка показывает, чьё это и что за класс, а знак внутри — что именно,
// чтобы объекты различались без подписей. Всё рисуется без сглаживания.

// farZoom — ниже этого масштаба (пикселей на км) мелкие объекты и техника не рисуются.
const farZoom = 0.75

// smallBuilding — объект, который на дальнем масштабе только забивает карту.
func smallBuilding(bt *data.BuildingType) bool {
	switch buildingShape(bt) {
	case "bridge", "oil", "store", "rail", "launch", "training":
		return bt.ID != "strategic_depot" && bt.ID != "rail_hub"
	case "energy":
		return bt.Power <= 0 // подстанции; электростанции видны всегда
	}
	return false
}

// smallUnit — лёгкая техника: на дальнем масштабе остаются крупные комплексы ПВО и пусковые.
func smallUnit(ut *data.UnitType) bool {
	switch ut.Kind {
	case "ad":
		return ut.Interceptor == "" || ut.RangeKm < 30
	case "launcher":
		return false
	}
	return true
}

// dome — купол ПВО радиуса r с основанием на высоте base.
func dome(dst imageDst, cx, base, r float64, c color.Color, filled bool) {
	const n = 8
	px, py := cx-r, base
	for i := 1; i <= n; i++ {
		a := math.Pi * (1 + float64(i)/n)
		qx, qy := cx+r*math.Cos(a), base+r*math.Sin(a)
		if filled {
			triangle(dst, cx, base, px, py, qx, qy, c)
		} else {
			line(dst, px, py, qx, qy, c, 1.5)
		}
		px, py = qx, qy
	}
	if !filled {
		line(dst, cx-r, base, cx+r, base, c, 1.5)
	}
}

// unitGlyph рисует знак вида юнита внутри рамки; s — полуразмер.
func unitGlyph(dst imageDst, ut *data.UnitType, cx, cy, s float64, c color.Color) {
	cx, cy = math.Round(cx), math.Round(cy)
	switch ut.Kind {
	case "ad":
		switch {
		case ut.Interceptor == "": // пушки, МОГ, дроны-перехватчики — купол с точкой
			dome(dst, cx, cy+s*0.7, s*1.15, c, false)
			disc(dst, cx, cy+s*0.15, math.Max(1, s*0.3), c)
		case ut.RangeKm >= 30: // дальнего действия — сплошной купол с ракетой
			dome(dst, cx, cy+s*0.8, s*1.15, c, true)
			line(dst, cx, cy+s*0.2, cx, cy-s, c, 1.5)
		default: // ближнего действия — контур купола
			dome(dst, cx, cy+s*0.7, s*1.15, c, false)
		}
	case "radar": // тарелка на мачте
		circle(dst, cx, cy-s*0.2, math.Max(2, s*0.75), c, 1.5)
		line(dst, cx, cy-s*0.2, cx+s*0.7, cy-s, c, 1.5)
		line(dst, cx, cy+s*0.5, cx, cy+s, c, 1.5)
	case "reb": // ломаная помехи
		line(dst, cx-s, cy+s*0.5, cx-s*0.2, cy-s*0.8, c, 1.5)
		line(dst, cx-s*0.2, cy-s*0.8, cx+s*0.2, cy+s*0.8, c, 1.5)
		line(dst, cx+s*0.2, cy+s*0.8, cx+s, cy-s*0.5, c, 1.5)
	case "rtr": // антенна, принимающая сигнал
		line(dst, cx, cy+s, cx, cy-s*0.2, c, 1.5)
		disc(dst, cx, cy-s*0.4, math.Max(1, s*0.25), c)
		for _, k := range []float64{-1, 1} {
			line(dst, cx+k*s*0.55, cy-s*0.9, cx+k*s, cy-s*0.3, c, 1.5)
			line(dst, cx+k*s, cy-s*0.3, cx+k*s*0.55, cy+s*0.3, c, 1.5)
		}
	case "launcher": // ракета вверх
		triangle(dst, cx, cy-s, cx+s*0.8, cy, cx-s*0.8, cy, c)
		fillRect(dst, cx-s*0.3, cy, s*0.6, s*0.9, c)
	default:
		disc(dst, cx, cy, math.Max(1.5, s*0.5), c)
	}
}

// buildingShape — какой знак у здания.
func buildingShape(bt *data.BuildingType) string {
	switch {
	case bt.Bridge:
		return "bridge"
	case len(bt.Aircraft) > 0 || bt.ID == "airfield":
		return "air"
	case bt.ID == "naval_base":
		return "naval"
	case bt.OilPort || bt.ID == "grain_port":
		return "port"
	case bt.ID == "refinery":
		return "refinery"
	case bt.ID == "research":
		return "research"
	case bt.ID == "data_center":
		return "data"
	case bt.ID == "training_center":
		return "training"
	case bt.ID == "oilfield":
		return "oil"
	case bt.ID == "depot" || bt.ID == "strategic_depot" || bt.ID == "trade_warehouse":
		return "store"
	case bt.Power > 0 || bt.Transfer > 0:
		return "energy"
	case bt.Supply > 0:
		return "rail"
	case len(bt.Launch) > 0:
		return "launch"
	}
	return "factory"
}

// drawBuildingIcon рисует значок здания: filled — заливка (свои), иначе контур (метка противника).
func drawBuildingIcon(dst imageDst, bt *data.BuildingType, cx, cy, s float64, c color.Color, filled bool) {
	cx, cy = math.Round(cx), math.Round(cy)
	h := s / 2
	ink := c // цвет знака внутри рамки
	if filled {
		ink = color.RGBA{245, 240, 225, 255}
	}
	detail := s >= 8 // на мелком значке знак превращается в кашу
	shape := buildingShape(bt)
	switch shape {
	case "energy": // ромб с молнией
		d := h * 1.25
		if filled {
			diamond(dst, cx, cy, d, c)
		} else {
			line(dst, cx, cy-d, cx+d, cy, c, 2)
			line(dst, cx+d, cy, cx, cy+d, c, 2)
			line(dst, cx, cy+d, cx-d, cy, c, 2)
			line(dst, cx-d, cy, cx, cy-d, c, 2)
		}
		if detail {
			line(dst, cx+h*0.2, cy-h*0.65, cx-h*0.3, cy+h*0.1, ink, 1.5)
			line(dst, cx-h*0.3, cy+h*0.1, cx+h*0.3, cy-h*0.1, ink, 1.5)
			line(dst, cx+h*0.3, cy-h*0.1, cx-h*0.2, cy+h*0.65, ink, 1.5)
		}
		return
	case "rail": // треугольник логистики
		if filled {
			triangle(dst, cx, cy-h*1.2, cx+h*1.2, cy+h, cx-h*1.2, cy+h, c)
		} else {
			line(dst, cx, cy-h*1.2, cx+h*1.2, cy+h, c, 2)
			line(dst, cx+h*1.2, cy+h, cx-h*1.2, cy+h, c, 2)
			line(dst, cx-h*1.2, cy+h, cx, cy-h*1.2, c, 2)
		}
		return
	case "bridge": // две планки
		if filled {
			fillRect(dst, cx-h*1.3, cy-h, h*2.6, h*0.8, c)
			fillRect(dst, cx-h*1.3, cy+h*0.2, h*2.6, h*0.8, c)
		} else {
			strokeRect(dst, cx-h*1.3, cy-h, h*2.6, h*0.8, c, 1.5)
			strokeRect(dst, cx-h*1.3, cy+h*0.2, h*2.6, h*0.8, c, 1.5)
		}
		return
	}
	if filled {
		fillRect(dst, cx-h, cy-h, s, s, c)
	} else {
		strokeRect(dst, cx-h, cy-h, s, s, c, 2)
	}
	if !detail {
		return
	}
	// seg — отрезок в долях полуразмера.
	seg := func(x0, y0, x1, y1 float64) { line(dst, cx+x0*h, cy+y0*h, cx+x1*h, cy+y1*h, ink, 1.5) }
	tri := func(x0, y0, x1, y1, x2, y2 float64) {
		triangle(dst, cx+x0*h, cy+y0*h, cx+x1*h, cy+y1*h, cx+x2*h, cy+y2*h, ink)
	}
	switch shape {
	case "factory": // цех с пилообразной крышей
		fillRect(dst, cx-h*0.7, cy, h*1.4, h*0.6, ink)
		tri(-0.7, 0, -0.7, -0.65, 0, 0)
		tri(0, 0, 0, -0.65, 0.7, 0)
	case "refinery": // капля топлива
		tri(0, -0.8, 0.45, 0.1, -0.45, 0.1)
		disc(dst, cx, cy+h*0.22, math.Max(1.5, h*0.46), ink)
	case "research": // атом
		circle(dst, cx, cy, h*0.65, ink, 1.5)
		disc(dst, cx, cy, math.Max(1, h*0.22), ink)
	case "data": // стойки серверов
		seg(-0.65, -0.5, 0.65, -0.5)
		seg(-0.65, 0, 0.65, 0)
		seg(-0.65, 0.5, 0.65, 0.5)
	case "training": // человек
		disc(dst, cx, cy-h*0.4, math.Max(1.2, h*0.28), ink)
		tri(0, -0.05, 0.6, 0.7, -0.6, 0.7)
	case "oil": // вышка
		seg(-0.55, 0.7, 0, -0.75)
		seg(0, -0.75, 0.55, 0.7)
		seg(-0.3, 0.1, 0.3, 0.1)
	case "store": // ящик накрест
		seg(-0.65, -0.65, 0.65, 0.65)
		seg(-0.65, 0.65, 0.65, -0.65)
		if bt.ID == "strategic_depot" {
			seg(-0.7, 0, 0.7, 0)
		}
	case "air": // самолёт
		seg(0, -0.75, 0, 0.7)
		seg(-0.75, 0, 0.75, 0)
		seg(-0.35, 0.55, 0.35, 0.55)
	case "naval": // якорь
		seg(0, -0.7, 0, 0.7)
		seg(-0.35, -0.4, 0.35, -0.4)
		seg(-0.65, 0.2, 0, 0.7)
		seg(0, 0.7, 0.65, 0.2)
	case "port":
		circle(dst, cx, cy, math.Max(1.5, h*0.5), ink, 1.5)
	case "launch": // площадка пуска: стрелка
		tri(0, -0.75, 0.6, 0.35, -0.6, 0.35)
	}
}
