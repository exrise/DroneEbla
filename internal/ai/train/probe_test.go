package train

import (
	"os"
	"testing"
	"time"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/world"
)

func loadEnv(t testing.TB) *Env {
	cat, err := data.Load("")
	if err != nil {
		t.Fatal(err)
	}
	m, err := world.Load()
	if err != nil {
		t.Fatal(err)
	}
	return &Env{Cat: cat, Map: m}
}

func TestProbe(t *testing.T) {
	if os.Getenv("TRAIN_PROBE") == "" {
		t.Skip()
	}
	env := loadEnv(t)
	cfg := [2]data.AISide{env.Cat.AI.Sides["ru"], env.Cat.AI.Sides["ua"]}
	t0 := time.Now()
	r, _ := Play(env, 1, cfg, 2, nil)
	t.Logf("2 суток: %v, %+v", time.Since(t0), r)
}
