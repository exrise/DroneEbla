// aitrain — самообучение компьютерных игроков: боты играют сами с собой, эволюция подбирает настройки ai.json.
//
//	go run ./cmd/aitrain -hours 8 -out train [-resume]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"

	"github.com/exrise/droneebla/internal/ai/train"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/world"
)

func main() {
	hours := flag.Float64("hours", 8, "бюджет времени обучения, часов (включая финальную проверку)")
	pop := flag.Int("pop", 16, "размер популяции на сторону")
	games := flag.Int("games", 4, "партий на особь за поколение (нечётные — против равных, чётные — против зала славы и исходной настройки)")
	days := flag.Int("days", 5, "длина партии, игровых суток")
	workers := flag.Int("workers", runtime.NumCPU()-1, "параллельных партий")
	out := flag.String("out", "train", "папка результатов")
	seed := flag.Int64("seed", 1, "начальное зерно")
	resume := flag.Bool("resume", false, "продолжить с чекпойнта в папке результатов")
	finalGames := flag.Int("final-games", 12, "партий финальной проверки на каждого кандидата (0 — не проверять)")
	minGens := flag.Int("min-gens", 40, "минимум поколений в бюджете: если партии медленные, они укорачиваются (0 — не урезать)")
	dataDir := flag.String("data", "", "папка data с правками (как рядом с игрой); пусто — встроенные значения")
	w := train.DefaultWeights()
	flag.Float64Var(&w.Win, "w-win", w.Win, "вес победы/поражения")
	flag.Float64Var(&w.Terr, "w-terr", w.Terr, "вес сдвига доли тайлов")
	flag.Float64Var(&w.Ind, "w-ind", w.Ind, "вес сохранности зданий")
	flag.Float64Var(&w.Men, "w-men", w.Men, "вес людей на фронте")
	flag.Float64Var(&w.Morale, "w-morale", w.Morale, "вес морали")
	only := flag.String("only", "", "обучать только одну сторону: ru или ua (вторая играет исходной настройкой); пусто — обе")
	play := flag.String("play", "", "сыграть одну партию двух ботов из этого файла (формат ai.json, например train/best_ai.json) и выйти")
	flag.Parse()

	if err := os.MkdirAll(*out, 0o755); err != nil {
		fatal(err)
	}
	logf, closeLog := logger(filepath.Join(*out, "train.log"))
	defer closeLog()

	cat, err := data.Load(*dataDir)
	if err != nil {
		fatal(err)
	}
	m, err := world.Load()
	if err != nil {
		fatal(err)
	}
	if *play != "" {
		playOne(cat, m, *play, *seed, *days, w)
		return
	}
	cfg := train.Config{
		Pop: *pop, Games: *games, Days: *days, Workers: max(1, *workers), Hours: *hours, Seed: *seed, W: w, Out: *out,
		FinalGames: *finalGames, MinGens: *minGens, Resume: *resume, Logf: logf,
	}
	switch *only {
	case "":
	case "ru":
		cfg.Train = [2]bool{true, false}
	case "ua":
		cfg.Train = [2]bool{false, true}
	default:
		fatal(fmt.Errorf("-only: ожидалось ru или ua, получено %q", *only))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	t := train.NewTrainer(&train.Env{Cat: cat, Map: m}, cfg)
	logf("старт: популяция %d, партий на особь %d, суток %d, потоков %d, бюджет %.1f ч, результаты в %s", cfg.Pop, cfg.Games, cfg.Days, cfg.Workers, cfg.Hours, *out)
	if err := t.Run(ctx); err != nil {
		fatal(err)
	}
	logf("готово: %s", filepath.Join(*out, "best_ai.json"))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "ошибка:", err)
	os.Exit(1)
}

// logger пишет сообщения в консоль и в файл.
func logger(path string) (func(string, ...any), func()) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fatal(err)
	}
	return func(format string, args ...any) {
		line := time.Now().Format("15:04:05 ") + fmt.Sprintf(format, args...)
		fmt.Println(line)
		fmt.Fprintln(f, line)
	}, func() { f.Close() }
}
