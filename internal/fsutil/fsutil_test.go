package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomic(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.json")
	if err := WriteFileAtomic(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(p, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "two" {
		t.Fatalf("файл содержит %q, ожидалось two", b)
	}
	if _, err := os.Stat(p + ".tmp"); err == nil {
		t.Fatal("временный файл остался")
	}
	// Ошибка записи (нет папки) не оставляет мусора и не создаёт файл.
	bad := filepath.Join(t.TempDir(), "нет", "b.json")
	if err := WriteFileAtomic(bad, []byte("x"), 0o644); err == nil {
		t.Fatal("запись в несуществующую папку должна дать ошибку")
	}
}
