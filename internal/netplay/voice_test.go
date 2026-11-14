package netplay

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/world"
)

func TestChunkAssemble(t *testing.T) {
	n := Note{Meta: NoteMeta{GameTime: 12, Side: 1, Selection: "unit:5"}, WAV: bytes.Repeat([]byte{7}, 3*VoiceChunkSize+10), JPG: bytes.Repeat([]byte{9}, 100)}
	chunks := chunkNote(5, n)
	for _, c := range chunks {
		if len(c.Data) > VoiceChunkSize {
			t.Fatalf("кусок %d байт больше предела %d", len(c.Data), VoiceChunkSize)
		}
	}
	var a assembler
	var got *Note
	for i, c := range chunks {
		r, err := a.add(c)
		if err != nil {
			t.Fatal(err)
		}
		if r != nil {
			if i != len(chunks)-1 {
				t.Fatal("заметка собрана раньше последнего куска")
			}
			got = r
		}
	}
	if got == nil || !bytes.Equal(got.WAV, n.WAV) || !bytes.Equal(got.JPG, n.JPG) || got.Meta.Selection != "unit:5" {
		t.Fatal("заметка собрана неверно")
	}
	// пустой снимок экрана тоже даёт завершённую заметку
	var b assembler
	var done bool
	for _, c := range chunkNote(6, Note{WAV: []byte{1, 2}}) {
		r, _ := b.add(c)
		done = done || r != nil
	}
	if !done {
		t.Fatal("заметка без снимка не собралась")
	}
	// слишком длинная запись отклоняется
	var c assembler
	if _, err := c.add(&VoiceChunk{NoteID: 1, Kind: "wav", Data: make([]byte, MaxNoteWAV+1)}); err == nil {
		t.Fatal("слишком длинная запись должна отклоняться")
	}
}

// Сквозной тест: клиент отправляет заметку, хост сохраняет файлы, распознаёт речь и отвечает.
func TestVoiceNoteEndToEnd(t *testing.T) {
	dir := t.TempDir()
	oldLog, oldURL := LogDir, WhisperURL
	defer func() { LogDir, WhisperURL = oldLog, oldURL }()
	LogDir = dir
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"text": "ракета пролетела мимо склада"}`))
	}))
	defer srv.Close()
	WhisperURL = srv.URL

	cat, _ := data.Load("")
	m, _ := world.Load()
	w := sim.New(cat, m, false)
	hash := DataHash("")
	h, err := NewHost(w, data.RU, 27998, hash)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	cl, err := Connect("127.0.0.1:27998", hash)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	cl.PickSide(data.UA)
	waitFor(t, "выбор стороны", func() bool { return cl.Side() == data.UA })

	wav := append(make([]byte, 44), bytes.Repeat([]byte{1}, 200000)...)
	cl.SendNote(Note{Meta: NoteMeta{GameTime: 33, Side: data.UA, Tab: "Журнал"}, WAV: wav, JPG: []byte("jpegdata")})
	var reply string
	waitFor(t, "ответ хоста", func() bool {
		for _, m := range cl.Messages() {
			if strings.HasPrefix(m, "Комментарий записан") {
				reply = m
			}
		}
		return reply != ""
	})
	if !strings.Contains(reply, "ракета пролетела мимо склада") {
		t.Fatalf("ответ %q", reply)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "notes", "*", "*"))
	have := map[string]bool{}
	for _, f := range files {
		have[filepath.Ext(f)] = true
	}
	for _, ext := range []string{".wav", ".jpg", ".sav", ".md"} {
		if !have[ext] {
			t.Fatalf("нет файла %s среди %v", ext, files)
		}
	}
	md, _ := os.ReadFile(filepath.Join(filepath.Dir(files[0]), "notes.md"))
	if !strings.Contains(string(md), "Игрок 1") || !strings.Contains(string(md), "ракета пролетела мимо склада") {
		t.Fatalf("notes.md: %s", md)
	}
}
