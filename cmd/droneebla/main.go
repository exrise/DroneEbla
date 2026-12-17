// Attrition — стратегия в реальном времени о современной войне на истощение.
package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/exrise/droneebla/internal/crash"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/netplay"
	"github.com/exrise/droneebla/internal/ui"
	"github.com/exrise/droneebla/internal/version"
	"github.com/exrise/droneebla/internal/world"
)

//go:embed icon.png
var iconPNG []byte

func main() {
	defer func() {
		if r := recover(); r != nil {
			crash.Fatal("запуск", r, nil)
		}
	}()
	exe, err := os.Executable()
	if err != nil {
		exe = "."
	}
	dir := filepath.Dir(exe)
	if d := os.Getenv("DRONEEBLA_DIR"); d != "" {
		dir = d
	}
	dataDir := filepath.Join(dir, "data")
	saveDir := filepath.Join(dir, "saves")

	// Журнал и отчёты об ошибках — до всего остального, чтобы любой сбой запуска оставил след.
	logPath := filepath.Join(dir, "attrition.log")
	if logf, _ := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); logf != nil {
		log.SetOutput(logf)
	}
	log.Printf("Attrition %s запущен", version.Version)
	prevCrash := crash.Init(dir, logPath)

	updated, kept, syncErr := data.SyncDir(dataDir)
	if syncErr != nil {
		log.Printf("Не удалось обновить папку data: %v", syncErr)
	}
	writeReadme(dataDir)

	cat, err := data.Load(dataDir)
	if err != nil {
		fatal("Ошибка в игровых данных (папка data): " + err.Error())
	}
	m, err := world.Load()
	if err != nil {
		fatal("Ошибка карты: " + err.Error())
	}
	ebiten.SetWindowTitle("Attrition — война на истощение")
	if icon, err := png.Decode(bytes.NewReader(iconPNG)); err == nil {
		ebiten.SetWindowIcon([]image.Image{icon})
	}
	settingsPath := filepath.Join(dir, "settings.json")
	st := ui.LoadSettings(settingsPath)
	netplay.KeepLogs = st.KeepLogs
	if mon := ebiten.Monitor(); mon != nil {
		st.FitToMonitor(mon.Size())
	}
	ebiten.SetWindowSize(st.WinW, st.WinH)
	ebiten.SetFullscreen(st.Fullscreen)
	ebiten.SetWindowSizeLimits(1280, 720, -1, -1)
	// Закрытие окна обрабатывает сама игра: хост перед выходом сохраняет партию (ui.Game.quit).
	ebiten.SetWindowClosingHandled(true)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetTPS(60)
	// Страховка: куча Go не должна раздуваться мусором до гигабайт.
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(2 << 30)
	if os.Getenv("DRONEEBLA_PROF") != "" {
		ui.StartProfiling(dir)
	}
	g := ui.New(cat, m, dataDir, saveDir)
	g.SetSettings(st, settingsPath)
	if syncErr != nil {
		g.Notice("Не удалось обновить файлы в папке data (" + syncErr.Error() + "): игра использует встроенные значения там, где файлов нет.")
	}
	if len(updated) > 0 {
		g.Notice("Файлы данных обновлены до новой версии: " + strings.Join(updated, ", "))
	}
	if len(kept) > 0 {
		g.Notice("Эти файлы в папке data изменены вами и не обновлялись (новые параметры в них не попали; удалите файл, чтобы получить новую версию): " + strings.Join(kept, ", "))
	}
	if prevCrash != "" {
		g.Notice("Прошлый запуск завершился аварийно. Отчёт: " + prevCrash)
	}
	err = ebiten.RunGame(g)
	g.Shutdown()
	if err != nil {
		fatal(err.Error())
	}
}

// writeReadme кладёт в папку data пояснение.
func writeReadme(dir string) {
	readme := filepath.Join(dir, "README.txt")
	if _, err := os.Stat(readme); err != nil {
		os.WriteFile(readme, []byte(dataReadme), 0o644)
	}
}

const dataReadme = `Игровые данные Attrition.

Здесь лежат все цифры игры: здания (buildings.json), юниты (units.json),
боеприпасы (munitions.json), снаряжение фронта (front.json), дерево
технологий (tech.json), стартовые условия сторон (sides.json), реальные
объекты на карте (objects.json) и общие правила (rules.json).

Файлы можно править в любом текстовом редакторе. Изменения применяются при
следующем запуске игры. Чтобы вернуть значения по умолчанию — удалите файл,
игра создаст его заново.

Файлы, которые вы не меняли, игра сама обновляет при выходе новой версии.
Изменённые вами файлы она не трогает — новые параметры в них не попадут.

В сетевой игре файлы у обоих игроков должны совпадать, иначе подключение
будет отклонено.
`

// fatal пишет ошибку в журнал, показывает окно с сообщением (игра собрана без консоли) и завершает работу.
func fatal(msg string) {
	log.Println(msg)
	fmt.Fprintln(os.Stderr, msg)
	crash.Show("Attrition — ошибка", msg)
	os.Exit(1)
}
