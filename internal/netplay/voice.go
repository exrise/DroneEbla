package netplay

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/exrise/droneebla/internal/crash"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/stt"
)

// Голосовые дебаг-комментарии. Игрок (хост или клиент) записывает речь и снимок экрана, клиент отправляет их хосту
// кусками по VoiceChunkSize, чтобы не задерживать приказы в том же потоке. Хост сохраняет файлы, делает срез состояния и
// сейв, распознаёт речь на локальном сервере whisper.cpp и пишет заметку в журнал партии и в notes.md.

// Настройки хоста (выставляются интерфейсом из settings.json).
var (
	WhisperURL  string // адрес сервера whisper.cpp; пусто — речь не распознаётся, сохраняется только запись
	WhisperLang = "ru"
)

// Предельные размеры заметки: 45 секунд речи и небольшой снимок экрана.
const (
	VoiceChunkSize = 64 << 10
	MaxNoteWAV     = 45*32000 + 1<<16
	MaxNoteJPG     = 1 << 20
	maxPendingNote = 3
)

// NoteMeta — контекст голосового комментария на момент нажатия клавиши.
type NoteMeta struct {
	GameTime  float64 // игровое время по представлению игрока, мин
	Side      int
	CamX      float64
	CamY      float64
	Zoom      float64
	Selection string
	Tab       string
	Speed     int
}

// Note — голосовой комментарий: контекст, запись речи (WAV) и снимок экрана (JPEG, может быть пустым).
type Note struct {
	Meta NoteMeta
	WAV  []byte
	JPG  []byte
}

// VoiceChunk — кусок заметки в сетевом сообщении. Kind: "meta", "wav" или "jpg"; Last — последний кусок этого вида.
type VoiceChunk struct {
	NoteID uint32
	Kind   string
	Last   bool
	Data   []byte
	Meta   *NoteMeta
}

// chunkNote режет заметку на сообщения.
func chunkNote(id uint32, n Note) []*VoiceChunk {
	out := []*VoiceChunk{{NoteID: id, Kind: "meta", Last: true, Meta: &n.Meta}}
	for _, part := range []struct {
		kind string
		b    []byte
	}{{"wav", n.WAV}, {"jpg", n.JPG}} {
		b := part.b
		for {
			k := len(b)
			if k > VoiceChunkSize {
				k = VoiceChunkSize
			}
			out = append(out, &VoiceChunk{NoteID: id, Kind: part.kind, Data: b[:k], Last: k == len(b)})
			b = b[k:]
			if len(b) == 0 {
				break
			}
		}
	}
	return out
}

type pendingNote struct {
	meta             *NoteMeta
	wav, jpg         []byte
	wavDone, jpgDone bool
}

// assembler собирает заметки игрока из кусков.
type assembler struct {
	pend  map[uint32]*pendingNote
	order []uint32
}

// add принимает кусок; при получении последнего куска всех видов возвращает готовую заметку.
func (a *assembler) add(c *VoiceChunk) (*Note, error) {
	if a.pend == nil {
		a.pend = map[uint32]*pendingNote{}
	}
	p := a.pend[c.NoteID]
	if p == nil {
		if len(a.pend) >= maxPendingNote {
			old := a.order[0]
			a.order = a.order[1:]
			delete(a.pend, old)
		}
		p = &pendingNote{}
		a.pend[c.NoteID] = p
		a.order = append(a.order, c.NoteID)
	}
	fail := func(msg string) (*Note, error) {
		delete(a.pend, c.NoteID)
		return nil, fmt.Errorf("%s", msg)
	}
	switch c.Kind {
	case "meta":
		if c.Meta == nil {
			return fail("пустой контекст комментария")
		}
		p.meta = c.Meta
	case "wav":
		if len(p.wav)+len(c.Data) > MaxNoteWAV {
			return fail("запись слишком длинная")
		}
		p.wav = append(p.wav, c.Data...)
		p.wavDone = p.wavDone || c.Last
	case "jpg":
		if len(p.jpg)+len(c.Data) > MaxNoteJPG {
			return fail("снимок экрана слишком велик")
		}
		p.jpg = append(p.jpg, c.Data...)
		p.jpgDone = p.jpgDone || c.Last
	default:
		return fail("неизвестный вид куска")
	}
	if p.meta == nil || !p.wavDone || !p.jpgDone {
		return nil, nil
	}
	delete(a.pend, c.NoteID)
	return &Note{Meta: *p.meta, WAV: p.wav, JPG: p.jpg}, nil
}

// SendNote — хост отправляет свой комментарий напрямую в обработку.
func (h *Host) SendNote(n Note) {
	h.mu.Lock()
	side := h.side
	h.mu.Unlock()
	h.processNote(0, side, n)
}

var noteCounter atomic.Uint32

// SendNote — клиент отправляет комментарий хосту кусками.
func (cl *Client) SendNote(n Note) {
	id := noteCounter.Add(1)
	go func() {
		defer crash.Guard("netplay.client.note")
		for _, c := range chunkNote(id, n) {
			// Куски идут через общий поток-отправитель по одному и уступают дорогу приказам.
			select {
			case cl.bulk <- &Msg{Voice: c}:
			case <-cl.done:
				return
			}
		}
	}()
}

// handleVoice принимает кусок от игрока p (вызывается из readPlayer).
func (h *Host) handleVoice(p *player, c *VoiceChunk) {
	n, err := p.asm.add(c)
	if err != nil {
		p.k.send(&Msg{Notice: "Комментарий отклонён: " + err.Error()})
		return
	}
	if n != nil {
		h.mu.Lock()
		side := p.side
		h.mu.Unlock()
		h.processNote(p.id, side, *n)
	}
}

// who — как подписывать автора: имя для людей и короткий ключ для имён файлов.
func (h *Host) who(id int) (name, key string) {
	if id == 0 {
		return h.hostName(), "host"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.players {
		if p.id == id && p.name != "" {
			return p.name, fmt.Sprintf("p%d", id)
		}
	}
	return fmt.Sprintf("Игрок %d", id), fmt.Sprintf("p%d", id)
}

// notesDir — папка заметок текущей партии; создаётся при первой заметке (под блокировкой хоста).
func (h *Host) notesDir() string {
	if LogDir == "" {
		return ""
	}
	if h.noteDir == "" {
		mode := "solo"
		if h.network {
			mode = "network"
		}
		h.noteDir = filepath.Join(LogDir, "notes", time.Now().Format("2006-01-02_15-04-05")+"_"+mode)
	}
	return h.noteDir
}

// reply сообщает автору заметки о результате.
func (h *Host) reply(from int, text string) {
	if from == 0 {
		h.mu.Lock()
		h.msgs = append(h.msgs, text)
		h.mu.Unlock()
		return
	}
	h.mu.Lock()
	var k *conn
	for _, p := range h.players {
		if p.id == from {
			k = p.k
		}
	}
	h.mu.Unlock()
	if k != nil {
		k.send(&Msg{Notice: text})
	}
}

// noteSnapshot под блокировкой хоста делает срез состояния и сейв для заметки. dir пуст — журналы отключены.
// Паника внутри не оставляет блокировку захваченной и превращается в ошибку mkErr.
func (h *Host) noteSnapshot(key string) (dir, base string, hostTime float64, saveErr, mkErr error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	defer crash.Guard("заметка: срез состояния", func(any) {
		mkErr = errors.New("внутренняя ошибка при сохранении среза")
	})
	dir = h.notesDir()
	if dir == "" {
		return
	}
	if mkErr = os.MkdirAll(dir, 0o755); mkErr != nil {
		return
	}
	h.noteN++
	base = fmt.Sprintf("%03d_%s", h.noteN, key)
	h.w.ForceSnapshot()
	saveErr = h.w.Save(filepath.Join(dir, base+".sav"))
	hostTime = h.w.Time
	return
}

// processNote сохраняет заметку: файлы, срез состояния, сейв — сразу; распознавание речи — в фоне.
func (h *Host) processNote(from, side int, n Note) {
	name, key := h.who(from)
	dir, base, hostTime, saveErr, mkErr := h.noteSnapshot(key)
	if dir == "" {
		h.reply(from, "Комментарий не сохранён: журналы партий отключены")
		return
	}
	if mkErr != nil {
		h.reply(from, "Комментарий не сохранён: "+mkErr.Error())
		return
	}

	files := []string{}
	if len(n.WAV) > 0 {
		if os.WriteFile(filepath.Join(dir, base+".wav"), n.WAV, 0o644) == nil {
			files = append(files, base+".wav")
		}
	}
	if len(n.JPG) > 0 {
		if os.WriteFile(filepath.Join(dir, base+".jpg"), n.JPG, 0o644) == nil {
			files = append(files, base+".jpg")
		}
	}
	if saveErr == nil {
		files = append(files, base+".sav")
	}
	go func() {
		defer crash.Guard("netplay.note")
		text := "(речь не записана)"
		if len(n.WAV) > 44 {
			if WhisperURL == "" {
				text = "(не распознано: адрес сервера Whisper не задан в settings.json)"
			} else if t, err := stt.Transcribe(context.Background(), WhisperURL, WhisperLang, n.WAV); err != nil {
				text = "(не распознано: " + err.Error() + ")"
			} else if t == "" {
				text = "(тишина)"
			} else {
				text = t
			}
		}
		sideName := "—"
		if n.Meta.Side >= 0 && n.Meta.Side < 2 {
			sideName = data.SideNames[n.Meta.Side]
		}
		h.mu.Lock()
		h.w.RecordNoteData(map[string]any{
			"text": text, "kind": "voice", "player": name, "side": n.Meta.Side, "view_time": n.Meta.GameTime,
			"cam": []float64{n.Meta.CamX, n.Meta.CamY, n.Meta.Zoom}, "selection": n.Meta.Selection, "tab": n.Meta.Tab,
			"speed": n.Meta.Speed, "files": files,
		})
		h.mu.Unlock()
		entry := fmt.Sprintf("## %s · %s (%s) · игровое время %.0f мин (у игрока %.0f) · %s\n\n%s\n\nКамера: %.0f, %.0f, масштаб %.2f · выбрано: %s · вкладка: %s · файлы: %v\n\n",
			base, name, sideName, hostTime, n.Meta.GameTime, time.Now().Format("2006-01-02 15:04:05"), text,
			n.Meta.CamX, n.Meta.CamY, n.Meta.Zoom, orDash(n.Meta.Selection), orDash(n.Meta.Tab), files)
		if f, err := os.OpenFile(filepath.Join(dir, "notes.md"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			f.WriteString(entry)
			f.Close()
		}
		h.reply(from, "Комментарий записан: "+text)
	}()
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
