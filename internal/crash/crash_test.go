package crash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/exrise/droneebla/internal/version"
)

func setup(t *testing.T) string {
	t.Helper()
	NoDialog = true
	d := t.TempDir()
	logf := filepath.Join(d, "attrition.log")
	os.WriteFile(logf, []byte("строка журнала 1\nстрока журнала 2\n"), 0o644)
	mu.Lock()
	dir, logPath, shown, n = d, logf, false, 0
	mu.Unlock()
	return d
}

func TestReportWritesFile(t *testing.T) {
	d := setup(t)
	path := Report("тестовое место", "бум")
	if filepath.Dir(path) != d {
		t.Fatalf("отчёт лежит не в папке игры: %s", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"бум", "тестовое место", version.Version, "Стек:", "строка журнала 2"} {
		if !strings.Contains(s, want) {
			t.Errorf("в отчёте нет %q:\n%s", want, s)
		}
	}
	// Второй отчёт в ту же секунду не затирает первый.
	if p2 := Report("ещё", "ещё одна"); p2 == path {
		t.Error("отчёты перезаписывают друг друга")
	}
}

func TestGuardRecovers(t *testing.T) {
	d := setup(t)
	called := false
	func() {
		defer Guard("горутина", func(r any) { called = true })
		panic("упало")
	}()
	if !called {
		t.Error("onPanic не вызван")
	}
	files, _ := filepath.Glob(filepath.Join(d, "crash_*.txt"))
	if len(files) != 1 {
		t.Fatalf("ожидался один отчёт, а их %d", len(files))
	}
	// Без паники Guard ничего не делает.
	func() { defer Guard("тишина") }()
	if files, _ = filepath.Glob(filepath.Join(d, "crash_*.txt")); len(files) != 1 {
		t.Error("Guard без паники создал отчёт")
	}
	// Паника в самом onPanic не выходит наружу.
	func() {
		defer Guard("двойной сбой", func(any) { panic("вторая") })
		panic("первая")
	}()
}

func TestRunLimited(t *testing.T) {
	if got := runLimited(func() string { return "ok" }, time.Second); got != "ok" {
		t.Errorf("got %q", got)
	}
	if got := runLimited(func() string { time.Sleep(300 * time.Millisecond); return "поздно" }, 20*time.Millisecond); got != "" {
		t.Errorf("зависшая функция должна дать пустой результат, а дала %q", got)
	}
	if got := runLimited(func() string { panic("x") }, time.Second); got != "" {
		t.Errorf("упавшая функция должна дать пустой результат, а дала %q", got)
	}
}

func TestRotateNative(t *testing.T) {
	d := t.TempDir()
	// Пустой файл прошлого запуска (чистый выход) убирается молча.
	os.WriteFile(filepath.Join(d, nativeName), nil, 0o644)
	if prev := rotateNative(d); prev != "" {
		t.Fatalf("прошлый запуск был чистым, а вернулось %q", prev)
	}
	if _, err := os.Stat(filepath.Join(d, nativeName)); err == nil {
		t.Fatal("пустой файл остался")
	}
	// Непустой — переименовывается и сообщается.
	os.WriteFile(filepath.Join(d, nativeName), []byte("fatal error: ..."), 0o644)
	prev := rotateNative(d)
	if prev == "" {
		t.Fatal("отчёт о прошлом сбое не найден")
	}
	if b, _ := os.ReadFile(prev); !strings.Contains(string(b), "fatal error") {
		t.Errorf("в сохранённом отчёте %q", b)
	}
}
