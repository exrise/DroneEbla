package netplay

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneLogs(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-100 * time.Hour)
	mk := func(rel string, age int, isDir bool) {
		p := filepath.Join(dir, rel)
		if isDir {
			os.MkdirAll(p, 0o755)
			os.WriteFile(filepath.Join(p, "notes.md"), []byte("x"), 0o644)
		} else {
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte("x"), 0o644)
		}
		ts := base.Add(time.Duration(age) * time.Hour)
		os.Chtimes(p, ts, ts)
	}
	for i := 0; i < 5; i++ {
		mk("g"+string(rune('a'+i))+".jsonl", i, false)
		mk("notes/n"+string(rune('a'+i)), i, true)
	}
	mk("readme.txt", 0, false) // чужие файлы не трогаем
	PruneLogs(dir, 2)
	left := func(sub string) []string {
		ents, _ := os.ReadDir(filepath.Join(dir, sub))
		var out []string
		for _, e := range ents {
			out = append(out, e.Name())
		}
		return out
	}
	if got := left(""); len(got) != 4 { // 2 журнала + папка notes + readme.txt
		t.Fatalf("после чистки в корне: %v", got)
	}
	for _, name := range []string{"gd.jsonl", "ge.jsonl", "readme.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("новейший файл %s удалён", name)
		}
	}
	if got := left("notes"); len(got) != 2 {
		t.Fatalf("после чистки заметок: %v", got)
	}
	for _, name := range []string{"nd", "ne"} {
		if _, err := os.Stat(filepath.Join(dir, "notes", name)); err != nil {
			t.Errorf("новейшая папка %s удалена", name)
		}
	}
	// keep = 0 — ничего не удаляется.
	before := len(left(""))
	PruneLogs(dir, 0)
	if len(left("")) != before {
		t.Error("keep=0 не должен ничего удалять")
	}
}
