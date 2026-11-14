package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/exrise/droneebla/internal/ai/train"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/world"
)

// playOne играет одну партию «бот из файла против бота из файла» и печатает итоги.
func playOne(cat *data.Catalog, m *world.MapData, path string, seed int64, days int, w train.Weights) {
	b, err := os.ReadFile(path)
	if err != nil {
		fatal(err)
	}
	var ac data.AIConfig
	if err := json.Unmarshal(b, &ac); err != nil {
		fatal(err)
	}
	cfgs := [2]data.AISide{ac.Sides["ru"], ac.Sides["ua"]}
	t0 := time.Now()
	r, _ := train.Play(&train.Env{Cat: cat, Map: m}, seed, cfgs, days, nil)
	names := [2]string{"Россия", "Украина"}
	fmt.Printf("Партия %s, сид %d, прошло %.1f сут., считалась %.0f с\n", path, seed, r.Days, time.Since(t0).Seconds())
	switch r.Winner {
	case 0, 1:
		fmt.Printf("Победитель: %s — %s\n", names[r.Winner], r.Reason)
	default:
		fmt.Println("Победителя нет (ничья по времени)")
	}
	for s := 0; s < 2; s++ {
		st := r.Stats[s]
		reach := 0.0
		if st.Sent > 0 {
			reach = 100 * float64(st.Reached) / float64(st.Sent)
		}
		fmt.Printf("%-8s тайлов %d → %d (%+.2f п.п.), здания %.0f%% от начальных, люди %.0f → %.0f тыс., мораль %.0f, ударов %d, долетело %d из %d (%.0f%%), оценка %.1f\n",
			names[s], st.Tiles0, st.Tiles, r.Terr(s), 100*st.HP/st.HP0, st.Men0, st.Men, st.Morale, st.Strikes, st.Reached, st.Sent, reach, w.Score(r, s))
	}
}
