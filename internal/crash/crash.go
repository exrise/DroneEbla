// Package crash — отчёты об ошибках: игра собирается как окно без консоли, поэтому паника иначе
// закрыла бы её молча. Отчёт пишется файлом рядом с игрой, игроку показывается окно с путём к нему.
package crash

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/exrise/droneebla/internal/version"
)

// NoDialog отключает окна с сообщением (тесты, автоматические прогоны).
var NoDialog = os.Getenv("DRONEEBLA_NODIALOG") != ""

// TestPanic (переменная окружения DRONEEBLA_CRASHTEST) просит интерфейс намеренно упасть через пару секунд
// после запуска — так проверяется, что отчёт, окно и выход работают.
var TestPanic = os.Getenv("DRONEEBLA_CRASHTEST") != ""

var (
	mu      sync.Mutex
	dir     string // папка отчётов
	logPath string // журнал игры: его конец попадает в отчёт
	shown   bool   // окно с сообщением о внутренней ошибке уже показывалось
	n       int    // счётчик отчётов в этом запуске
)

// logTailBytes — сколько байт конца журнала игры кладётся в отчёт.
const logTailBytes = 8 << 10

// Init запоминает папку отчётов и журнал игры и включает запись неперехватываемых сбоев рантайма
// (например, нехватка памяти или взаимная блокировка). Возвращает путь к отчёту о прошлом аварийном
// завершении, если он остался, иначе пустую строку.
func Init(reportDir, gameLog string) (previous string) {
	mu.Lock()
	dir, logPath = reportDir, gameLog
	mu.Unlock()
	previous = rotateNative(reportDir)
	p := filepath.Join(reportDir, nativeName)
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		if debug.SetCrashOutput(f, debug.CrashOptions{}) != nil {
			f.Close()
		}
	}
	return previous
}

// SetDir задаёт папку отчётов без остальной настройки (для тестов).
func SetDir(reportDir string) {
	mu.Lock()
	dir = reportDir
	mu.Unlock()
}

const nativeName = "crash_native.txt"

// rotateNative убирает файл сбоев рантайма от прошлого запуска: пустой (чистый выход) удаляется,
// непустой переименовывается по времени, и его путь возвращается.
func rotateNative(reportDir string) string {
	p := filepath.Join(reportDir, nativeName)
	st, err := os.Stat(p)
	if err != nil {
		return ""
	}
	if st.Size() == 0 {
		os.Remove(p)
		return ""
	}
	prev := filepath.Join(reportDir, "crash_native_"+st.ModTime().Format("2006-01-02_15-04-05")+".txt")
	if os.Rename(p, prev) != nil {
		return ""
	}
	return prev
}

// Report пишет отчёт об ошибке r, возникшей в месте where, и возвращает путь к файлу.
// Вызывать нужно из отложенной функции сразу после recover, чтобы в стек попал источник паники.
func Report(where string, r any) string {
	stack := debug.Stack()
	var b strings.Builder
	fmt.Fprintf(&b, "Attrition %s — отчёт об ошибке\n", version.Version)
	fmt.Fprintf(&b, "Время: %s\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "Система: %s/%s, %s\n", runtime.GOOS, runtime.GOARCH, runtime.Version())
	fmt.Fprintf(&b, "Где: %s\n", where)
	fmt.Fprintf(&b, "Ошибка: %v\n\nСтек:\n%s\n", r, stack)
	if tail := logTail(); tail != "" {
		fmt.Fprintf(&b, "\nКонец журнала attrition.log:\n%s\n", tail)
	}
	path := write(b.String())
	log.Printf("ОШИБКА в %s: %v (отчёт: %s)", where, r, path)
	return path
}

// write сохраняет текст отчёта в новый файл crash_<время>.txt.
func write(text string) string {
	mu.Lock()
	d := dir
	n++
	seq := n
	mu.Unlock()
	if d == "" {
		d = os.TempDir()
	}
	os.MkdirAll(d, 0o755)
	name := "crash_" + time.Now().Format("2006-01-02_15-04-05")
	if seq > 1 {
		name += fmt.Sprintf("_%d", seq)
	}
	path := filepath.Join(d, name+".txt")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return "(отчёт не записан: " + err.Error() + ")"
	}
	return path
}

// logTail — конец журнала игры.
func logTail() string {
	mu.Lock()
	p := logPath
	mu.Unlock()
	if p == "" {
		return ""
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return ""
	}
	off := st.Size() - logTailBytes
	if off < 0 {
		off = 0
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return ""
	}
	b, _ := io.ReadAll(f)
	return strings.TrimSpace(string(b))
}

// Guard вызывается через defer в начале горутины: паника превращается в отчёт, а не в молчаливое
// закрытие игры. Функции onPanic (необязательные) наводят порядок после сбоя. Игра продолжает работу.
func Guard(where string, onPanic ...func(r any)) {
	r := recover()
	if r == nil {
		return
	}
	path := Report(where, r)
	for _, f := range onPanic {
		safely(func() { f(r) })
	}
	showOnce("Attrition — внутренняя ошибка", fmt.Sprintf("Произошла внутренняя ошибка (%s).\n\nОтчёт: %s\n\nИгра продолжит работу, но лучше сохраниться и перезапустить её.", where, path))
}

// Fatal — неисправимая ошибка: отчёт, аварийное сохранение (emergency возвращает описание того, что
// удалось сохранить), окно с сообщением и завершение игры.
func Fatal(where string, r any, emergency func() string) {
	path := Report(where, r)
	extra := ""
	if emergency != nil {
		extra = runLimited(emergency, 5*time.Second)
	}
	text := fmt.Sprintf("Игра столкнулась с ошибкой и будет закрыта (%s).\n\nОтчёт: %s", where, path)
	if extra != "" {
		text += "\n\n" + extra
	}
	Show("Attrition — критическая ошибка", text)
	os.Exit(2)
}

// safely выполняет f, не пропуская панику наружу.
func safely(f func()) {
	defer func() { recover() }()
	f()
}

// runLimited выполняет f не дольше d и возвращает её результат (пусто — не успела или упала).
func runLimited(f func() string, d time.Duration) string {
	ch := make(chan string, 1)
	go func() {
		defer func() { recover() }()
		ch <- f()
	}()
	select {
	case s := <-ch:
		return s
	case <-time.After(d):
		return ""
	}
}

// showOnce показывает окно о внутренней ошибке один раз за запуск: повторные ошибки только пишутся в отчёты.
func showOnce(title, text string) {
	mu.Lock()
	again := shown
	shown = true
	mu.Unlock()
	if !again {
		go Show(title, text)
	}
}

// Show показывает окно с сообщением (на Windows — системное, иначе пишет в stderr).
func Show(title, text string) {
	if NoDialog {
		return
	}
	show(title, text)
}
