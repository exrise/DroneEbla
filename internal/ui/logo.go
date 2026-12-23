package ui

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/exrise/droneebla/internal/brand"
)

// Логотип рисуется один раз на процессоре (форма букв — в internal/brand) крупнее, чем нужно на экране,
// и затем масштабируется: в главном меню он большой, на остальных экранах — маленький.

const logoMaxH = 84.0 // самая большая высота логотипа, логических единиц

var logoCache struct {
	img   *ebiten.Image
	scale float64
}

func logoImage() *ebiten.Image {
	if logoCache.img == nil || logoCache.scale != rs {
		if logoCache.img != nil {
			logoCache.img.Deallocate()
		}
		logoCache.img = ebiten.NewImageFromImage(brand.Word(int(math.Ceil(logoMaxH * rs))))
		logoCache.scale = rs
	}
	return logoCache.img
}

// drawLogo рисует слово высотой h с левым верхним углом в (x, y) и возвращает его ширину.
func (g *Game) drawLogo(x, y, h float64) float64 {
	img := logoImage()
	k := h * rs / float64(img.Bounds().Dy())
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(k, k)
	op.GeoM.Translate(math.Round(x*rs), math.Round(y*rs))
	g.ui.screen.DrawImage(img, op)
	return h * brand.WordAspect
}
