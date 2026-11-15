package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	xdraw "golang.org/x/image/draw"

	"github.com/exrise/droneebla/internal/netplay"
	"github.com/exrise/droneebla/internal/voice"
)

// Голосовой дебаг-комментарий: зажатая F8 пишет речь с микрофона, при нажатии берётся снимок экрана. После отпускания
// запись, снимок и контекст (камера, выбранный объект, вкладка, игровое время) уходят хосту, который распознаёт речь
// через Whisper и сохраняет комментарий вместе со срезом состояния и сейвом.

const (
	voiceMinSec     = 0.4  // запись короче считается случайным нажатием
	voiceShotWidth  = 1280 // ширина снимка экрана в комментарии
	voiceShotJPEGQ  = 80
	voiceDefaultMax = 40
)

type voiceNote struct {
	rec      *voice.Recorder
	meta     netplay.NoteMeta
	shotWant bool   // снимок нужно сделать в ближайшем Draw
	jpg      []byte // готовый снимок
	shotDone bool
	wav      []byte // готовая запись (после отпускания клавиши)
	wavDone  bool
	started  time.Time
}

func (g *Game) voiceKeys() {
	vn := &g.voice
	if g.sess == nil || g.view == nil {
		return
	}
	if vn.rec == nil && !vn.wavDone && inpututil.IsKeyJustPressed(ebiten.KeyF8) {
		maxSec := g.set.VoiceMaxSec
		if maxSec <= 0 || maxSec > 45 {
			maxSec = voiceDefaultMax
		}
		rec, err := voice.Start(maxSec)
		if err != nil {
			g.toast("Комментарий: " + err.Error())
			return
		}
		sel := ""
		if g.sel.Kind != "" {
			sel = fmt.Sprintf("%s:%d", g.sel.Kind, g.sel.ID)
		}
		tab := ""
		if g.tab >= 0 && g.tab < len(tabNames) {
			tab = tabNames[g.tab]
		}
		*vn = voiceNote{rec: rec, shotWant: true, started: time.Now(), meta: netplay.NoteMeta{
			GameTime: g.view.Time, Side: g.sess.Side(), CamX: g.cam.CX, CamY: g.cam.CY, Zoom: g.cam.Z, Selection: sel, Tab: tab, Speed: g.view.Speed}}
		return
	}
	if vn.rec != nil && (inpututil.IsKeyJustReleased(ebiten.KeyF8) || !ebiten.IsKeyPressed(ebiten.KeyF8) || vn.rec.Full()) {
		sec := vn.rec.Seconds()
		pcm := vn.rec.Stop()
		vn.rec = nil
		if sec < voiceMinSec {
			*vn = voiceNote{}
			g.toast("Комментарий слишком короткий — держите F8, пока говорите")
			return
		}
		vn.wav, vn.wavDone = voice.EncodeWAV(pcm), true
	}
	if vn.wavDone && (vn.shotDone || !vn.shotWant) {
		g.sess.SendNote(netplay.Note{Meta: vn.meta, WAV: vn.wav, JPG: vn.jpg})
		g.toast("Комментарий отправлен хосту…")
		*vn = voiceNote{}
	}
}

// voiceShot делает снимок экрана для комментария; вызывается из Draw после отрисовки кадра.
func (g *Game) voiceShot(screen *ebiten.Image) {
	vn := &g.voice
	if !vn.shotWant || vn.shotDone {
		return
	}
	b := screen.Bounds()
	src := image.NewRGBA(b)
	screen.ReadPixels(src.Pix)
	w := b.Dx()
	h := b.Dy()
	if w > voiceShotWidth {
		h = h * voiceShotWidth / w
		w = voiceShotWidth
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, xdraw.Src, nil)
	var buf bytes.Buffer
	if jpeg.Encode(&buf, dst, &jpeg.Options{Quality: voiceShotJPEGQ}) == nil {
		vn.jpg = buf.Bytes()
	}
	vn.shotDone = true
}

// drawVoiceIndicator показывает идущую запись; вызывается из Draw поверх всего.
func (g *Game) drawVoiceIndicator() {
	vn := &g.voice
	if vn.rec == nil {
		return
	}
	u := &g.ui
	w, h := 330.0, 36.0
	// Внизу по центру карты, выше строки тостов: сверху лежит панель игры, а у кромки экрана индикатор терялся.
	mx0, mx1 := float64(leftW), float64(u.W)
	if g.view != nil {
		mx1 -= infoW
	}
	x, y := (mx0+mx1)/2-w/2, float64(u.H)-46-36*float64(toastMax)-8
	u.plate(x, y, w, h, color.RGBA{20, 20, 24, 225}, colBad)
	pulse := 0.5 + 0.5*math.Sin(time.Since(vn.started).Seconds()*6)
	disc(u.screen, x+18, y+h/2, 6, color.RGBA{230, uint8(40 + 40*pulse), 40, 255})
	sec := vn.rec.Seconds()
	drawText(u.screen, fmt.Sprintf("Запись %0.1f с — отпустите F8", sec), x+34, y+8, 14, colText, 0)
	fillRect(u.screen, x+34, y+h-8, (w-48)*vn.rec.Level(), 3, colGood)
}
