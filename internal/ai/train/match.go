// Package train — самообучение ботов: эволюция настроек data.AISide через партии «ИИ против ИИ».
// Итог обучения — обычный ai.json; во время игры языковая модель не нужна.
package train

import (
	"regexp"
	"strconv"

	"github.com/exrise/droneebla/internal/ai"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/world"
)

// Env — общие неизменяемые данные партий: каталог и карта читаются всеми горутинами.
type Env struct {
	Cat *data.Catalog
	Map *world.MapData
}

// SideStat — итоги партии для одной стороны.
type SideStat struct {
	Tiles0, Tiles int     // тайлов в начале и в конце
	HP0, HP       float64 // суммарное HP зданий
	Men0, Men     float64 // люди на фронте, тыс.
	Morale        float64
	Sent, Reached int // боеприпасов выпущено и долетело
	Strikes       int // приказов на удар
}

// Result — итог одной партии.
type Result struct {
	Seed   int64
	Winner int // -1 — ничья по времени
	Reason string
	Days   float64 // сколько игровых суток прошло
	Stats  [2]SideStat
}

var reReach = regexp.MustCompile(`^Итог удара \((.+?)\): долетело (\d+) из (\d+)`)

func snapshot(w *sim.World, s int) (tiles int, hp, men float64) {
	for _, o := range w.Owner {
		if int(o) == s+1 {
			tiles++
		}
	}
	for _, b := range w.Buildings {
		if b.Side == s {
			hp += b.HP
		}
	}
	d := w.Sides[s].Dirs
	for i := range d {
		men += d[i].Men
	}
	return
}

// Play проводит одну партию двух ботов с заданными настройками. stop (может быть nil) прерывает партию досрочно;
// прерванная партия возвращается с ok=false.
func Play(env *Env, seed int64, cfgs [2]data.AISide, days int, stop func() bool) (res Result, ok bool) {
	w := sim.New(env.Cat, env.Map, true)
	w.Solo = false
	w.Seed = seed
	w.Attach(env.Cat, env.Map)
	w.StartPlacement()
	res.Seed, res.Winner = seed, -1
	var bots [2]*ai.AI
	for s := range bots {
		bots[s] = ai.NewWithConfig(env.Cat, s, cfgs[s], seed*2+int64(s)+7919)
		s := s
		bots[s].OnCommand = func(c sim.Command, err string) {
			if err == "" && c.Kind == sim.CmdStrike {
				res.Stats[s].Strikes++
			}
		}
		bots[s].Place(w)
	}
	for s := 0; s < 2; s++ {
		res.Stats[s].Tiles0, res.Stats[s].HP0, res.Stats[s].Men0 = snapshot(w, s)
	}
	var seen [2]uint64
	steps := days * 1440
	k := 0
	for k = 1; k <= steps && w.Winner < 0; k++ {
		if k%240 == 0 && stop != nil && stop() {
			return res, false
		}
		w.Step(1)
		for s := range bots {
			bots[s].Tick(w)
			ev := w.Sides[s].Events
			// журнал растёт в конец: разбираем только новое
			i := len(ev)
			for i > 0 && ev[i-1].ID > seen[s] {
				i--
			}
			for ; i < len(ev); i++ {
				seen[s] = ev[i].ID
				if m := reReach.FindStringSubmatch(ev[i].Text); m != nil {
					a, _ := strconv.Atoi(m[2])
					b, _ := strconv.Atoi(m[3])
					res.Stats[s].Reached += a
					res.Stats[s].Sent += b
				}
			}
		}
	}
	res.Days = float64(k-1) / 1440
	res.Winner, res.Reason = w.Winner, w.WinReason
	for s := 0; s < 2; s++ {
		st := &res.Stats[s]
		st.Tiles, st.HP, st.Men = snapshot(w, s)
		st.Morale = w.Sides[s].Morale
	}
	return res, true
}
