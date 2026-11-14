package netplay

import (
	"os"
	"path/filepath"
	"sort"
)

// PruneLogs оставляет в папке журналов dir только keep новейших журналов партий (*.jsonl) и
// keep новейших папок голосовых заметок (dir/notes/*); остальное удаляется. keep <= 0 — ничего не трогать.
func PruneLogs(dir string, keep int) {
	if keep <= 0 || dir == "" {
		return
	}
	prune(dir, keep, false)
	prune(filepath.Join(dir, "notes"), keep, true)
}

// prune удаляет всё, кроме keep новейших файлов (dirs=false, только *.jsonl) или папок (dirs=true).
func prune(dir string, keep int, dirs bool) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path string
		mod  int64
	}
	var items []item
	for _, e := range ents {
		if e.IsDir() != dirs || (!dirs && filepath.Ext(e.Name()) != ".jsonl") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{filepath.Join(dir, e.Name()), info.ModTime().UnixNano()})
	}
	if len(items) <= keep {
		return
	}
	sort.Slice(items, func(a, b int) bool { return items[a].mod > items[b].mod })
	for _, it := range items[keep:] {
		if dirs {
			os.RemoveAll(it.path)
		} else {
			os.Remove(it.path)
		}
	}
}
