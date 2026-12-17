package sim

import (
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Новый файл начинается с магии и заголовка, а грузится обратно.
func TestSaveHeaderRoundTrip(t *testing.T) {
	w := newTestWorld(t)
	p := filepath.Join(t.TempDir(), "n.sav")
	if err := w.Save(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !bytes.HasPrefix(b, []byte(saveMagic)) {
		t.Fatal("в начале файла нет магии")
	}
	hdr, _, err := splitSave(b)
	if err != nil || hdr == nil {
		t.Fatalf("заголовок не разобран: %v", err)
	}
	if hdr.Format != SaveFormat || hdr.MapW != w.m.W || hdr.MapH != w.m.H || hdr.Version == "" {
		t.Errorf("заголовок: %+v", hdr)
	}
	if _, err := Load(p, w.cat, w.m); err != nil {
		t.Fatal(err)
	}
}

// Сохранения прежнего формата (сразу gzip, без заголовка) продолжают читаться.
func TestLoadOldFormatSave(t *testing.T) {
	w := newTestWorld(t)
	w.Time = 123
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := gob.NewEncoder(zw).Encode(w); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	p := filepath.Join(t.TempDir(), "old.sav")
	os.WriteFile(p, buf.Bytes(), 0o644)
	w2, err := Load(p, w.cat, w.m)
	if err != nil {
		t.Fatalf("старый формат не читается: %v", err)
	}
	if w2.Time != 123 {
		t.Errorf("время %v вместо 123", w2.Time)
	}
}

// Понятные ошибки: файл из более новой версии, чужой файл, обрезанный файл, другая карта.
func TestLoadSaveErrors(t *testing.T) {
	w := newTestWorld(t)
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, b, 0o644)
		return p
	}
	good := filepath.Join(dir, "good.sav")
	if err := w.Save(good); err != nil {
		t.Fatal(err)
	}
	goodB, _ := os.ReadFile(good)

	newer := write("newer.sav", append([]byte(saveMagic+`{"version":"9.9.9","format":99,"map_w":1,"map_h":1}`+"\n"), 1, 2, 3))
	if _, err := Load(newer, w.cat, w.m); err == nil || !strings.Contains(err.Error(), "более новой") || !strings.Contains(err.Error(), "9.9.9") {
		t.Errorf("новый формат: %v", err)
	}
	other := write("other.sav", append([]byte(saveMagic+`{"version":"0.9.0","format":2,"map_w":1,"map_h":1}`+"\n"), 1, 2, 3))
	if _, err := Load(other, w.cat, w.m); err == nil || !strings.Contains(err.Error(), "другой карте") {
		t.Errorf("другая карта: %v", err)
	}
	junk := write("junk.sav", []byte("это вообще не сохранение"))
	if _, err := Load(junk, w.cat, w.m); err == nil || !strings.Contains(err.Error(), "не похож") {
		t.Errorf("мусор: %v", err)
	}
	badHdr := write("badhdr.sav", []byte(saveMagic+"{не json}\nxxx"))
	if _, err := Load(badHdr, w.cat, w.m); err == nil || !strings.Contains(err.Error(), "не похож") {
		t.Errorf("битый заголовок: %v", err)
	}
	cut := write("cut.sav", goodB[:len(goodB)/2])
	if _, err := Load(cut, w.cat, w.m); err == nil || !strings.Contains(err.Error(), "повреждено") {
		t.Errorf("обрезанный файл: %v", err)
	}
	if _, err := Load(filepath.Join(dir, "нет.sav"), w.cat, w.m); err == nil {
		t.Error("несуществующий файл должен давать ошибку")
	}
}
