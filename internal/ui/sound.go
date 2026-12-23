package ui

// Звук. Все сигналы синтезируются в коде. Устройства вывода может не быть — тогда игра молча работает:
// поэтому библиотека oto используется напрямую (обёртка ebiten/audio при ошибке устройства закрывает игру).

import (
	"bytes"
	"encoding/binary"
	"log"
	"math"
	"math/rand"
	"time"

	"github.com/ebitengine/oto/v3"

	"github.com/exrise/droneebla/internal/sim"
)

type soundKind int

const (
	sndClick soundKind = iota
	sndMessage
	sndAlarm
	sndLaunch
	sndBoom
	sndCount
)

const (
	sampleRate = 44100
	soundsMax  = 8 // сколько звуков играет одновременно
)

// soundGap — не чаще этого повторяется один и тот же звук: залп в сотню дронов не превращается в треск.
var soundGap = [sndCount]time.Duration{40 * time.Millisecond, 500 * time.Millisecond, 8 * time.Second, 700 * time.Millisecond, 600 * time.Millisecond}

// soundPlayer — звуковое устройство и уже синтезированные сигналы.
type soundPlayer struct {
	ctx    *oto.Context
	ready  chan struct{}
	pcm    [sndCount][]byte
	last   [sndCount]time.Time
	active []*oto.Player // пока звук играет, на плеер нужна ссылка
	failed bool
}

// newSoundPlayer открывает устройство. Вызывается один раз за запуск; при ошибке возвращает немой проигрыватель.
func newSoundPlayer() *soundPlayer {
	p := &soundPlayer{}
	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{SampleRate: sampleRate, ChannelCount: 2, Format: oto.FormatSignedInt16LE})
	if err != nil {
		log.Printf("звук недоступен: %v", err)
		p.failed = true
		return p
	}
	p.ctx, p.ready = ctx, ready
	for k := soundKind(0); k < sndCount; k++ {
		p.pcm[k] = pcmBytes(synth(k))
	}
	return p
}

// play запускает сигнал k с громкостью volume (0..1). Не готово, сломано или слишком часто — молчит.
func (p *soundPlayer) play(k soundKind, volume float64, now time.Time) {
	if p == nil || p.failed || volume <= 0 {
		return
	}
	select {
	case <-p.ready:
	default:
		return // устройство ещё открывается
	}
	if err := p.ctx.Err(); err != nil {
		log.Printf("звук отключён: %v", err)
		p.failed = true
		return
	}
	if now.Sub(p.last[k]) < soundGap[k] {
		return
	}
	n := 0
	for _, pl := range p.active {
		if pl.IsPlaying() {
			p.active[n] = pl
			n++
		}
	}
	p.active = p.active[:n]
	if n >= soundsMax {
		return
	}
	p.last[k] = now
	pl := p.ctx.NewPlayer(bytes.NewReader(p.pcm[k]))
	pl.SetVolume(volume)
	pl.Play()
	p.active = append(p.active, pl)
}

// pcmBytes переводит моносигнал (−1..1) в стерео 16 бит.
func pcmBytes(s []float64) []byte {
	b := make([]byte, len(s)*4)
	for i, v := range s {
		x := uint16(int16(math.Max(-1, math.Min(1, v)) * 32000))
		binary.LittleEndian.PutUint16(b[i*4:], x)
		binary.LittleEndian.PutUint16(b[i*4+2:], x)
	}
	return b
}

// synth строит сигнал вида k. Шум берётся из своего генератора с постоянным зерном: партия от звука не зависит.
func synth(k soundKind) []float64 {
	rng := rand.New(rand.NewSource(int64(k) + 1))
	wave := func(sec float64, f func(t, rest float64) float64) []float64 {
		n := int(sec * sampleRate)
		s := make([]float64, n)
		for i := range s {
			t := float64(i) / sampleRate
			// Короткие нарастание и спад убирают щелчки на краях.
			edge := math.Min(1, math.Min(t/0.005, (sec-t)/0.01))
			s[i] = f(t, 1-t/sec) * math.Max(0, edge)
		}
		return s
	}
	sine := func(freq, t float64) float64 { return math.Sin(2 * math.Pi * freq * t) }
	switch k {
	case sndClick:
		return wave(0.035, func(t, rest float64) float64 { return 0.18 * sine(1300, t) * rest * rest })
	case sndMessage:
		a := wave(0.08, func(t, rest float64) float64 { return 0.28 * sine(660, t) * rest })
		return append(a, wave(0.14, func(t, rest float64) float64 { return 0.28 * sine(880, t) * rest })...)
	case sndAlarm:
		var s []float64
		for i := 0; i < 4; i++ {
			freq := 740.0
			if i%2 == 1 {
				freq = 520
			}
			s = append(s, wave(0.18, func(t, _ float64) float64 {
				return 0.22 * (sine(freq, t) + 0.33*sine(freq*3, t))
			})...)
		}
		return s
	case sndLaunch: // свист с шумом: фильтр постепенно открывается
		low := 0.0
		return wave(0.55, func(t, rest float64) float64 {
			a := 0.02 + 0.25*(1-rest)
			low += a * (rng.Float64()*2 - 1 - low)
			return 0.9 * low * math.Min(1, t/0.12) * rest
		})
	default: // взрыв: низкий удар и гаснущий шум
		low := 0.0
		return wave(0.9, func(t, rest float64) float64 {
			low += 0.07 * (rng.Float64()*2 - 1 - low)
			decay := math.Exp(-4.5 * t)
			return (1.8*low + 0.45*sine(55, t)) * decay * rest
		})
	}
}

// soundCues решает по представлению партии, что сейчас должно прозвучать.
type soundCues struct {
	started bool
	side    int
	time    float64
	lastEv  uint64
	projs   map[uint32]bool
}

// update возвращает сигналы для нового представления. Первое представление (вход в партию, смена стороны,
// загрузка) только запоминается.
func (c *soundCues) update(v *sim.View) []soundKind {
	quiet := !c.started || v.Side != c.side || v.Time < c.time
	c.started, c.side, c.time = true, v.Side, v.Time
	var want [sndCount]bool
	seen := make(map[uint32]bool, len(v.Projs))
	for _, p := range v.Projs {
		seen[p.ID] = true
		if c.projs[p.ID] {
			continue
		}
		if p.Side == v.Side {
			want[sndLaunch] = true
		} else {
			want[sndAlarm] = true // в небе новая цель противника
		}
	}
	c.projs = seen
	last := c.lastEv
	if quiet {
		c.lastEv = 0
	}
	for _, e := range v.Events {
		if e.ID > c.lastEv {
			c.lastEv = e.ID
		}
		if e.ID <= last {
			continue
		}
		switch {
		case e.Kind == sim.EventHit || e.Kind == sim.EventStrikeResult && e.Got > 0:
			want[sndBoom] = true
			if e.Level >= 2 {
				want[sndAlarm] = true
			}
		case e.Level >= 2:
			want[sndAlarm] = true
		case e.Level == 1:
			want[sndMessage] = true
		}
	}
	if quiet {
		return nil
	}
	var out []soundKind
	for k, on := range want {
		if on {
			out = append(out, soundKind(k))
		}
	}
	return out
}

// sound проигрывает сигнал с учётом настроек.
func (g *Game) sound(k soundKind) {
	if !g.set.Sound {
		return
	}
	g.snd.play(k, g.set.Volume, time.Now())
}
