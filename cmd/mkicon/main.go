// mkicon рисует значок игры (знак из internal/brand) и записывает PNG для окна
// (cmd/droneebla/icon.png) и для ресурсов exe (cmd/droneebla/winres/).
//
//	go run ./cmd/mkicon
package main

import (
	"flag"
	"image"
	"image/png"
	"os"
	"path/filepath"

	"github.com/exrise/droneebla/internal/brand"
)

func write(path string, img image.Image) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}

func main() {
	out := flag.String("out", "cmd/droneebla", "папка cmd/droneebla")
	flag.Parse()
	write(filepath.Join(*out, "icon.png"), brand.Icon(256))
	write(filepath.Join(*out, "winres", "icon.png"), brand.Icon(256))
	write(filepath.Join(*out, "winres", "icon16.png"), brand.Icon(16))
}
