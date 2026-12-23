// Package netplay — сетевая игра (хост-авторитарная модель) и локальные
// сессии. Хост считает всю симуляцию и отправляет клиенту только то, что
// клиент видит; клиент отправляет приказы.
package netplay

import (
	"compress/flate"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/exrise/droneebla/internal/ai"
	"github.com/exrise/droneebla/internal/crash"
	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/version"
	"github.com/exrise/droneebla/internal/world"
)

// SurrenderTeamMsg — отказ в капитуляции, когда за сторону играют несколько человек: решать за остальных нельзя.
const SurrenderTeamMsg = "Сдаться можно, только если вы один на своей стороне"

// Version — версия протокола.
const Version = 24

// DefaultPort — порт по умолчанию.
const DefaultPort = 27015

// Session — то, с чем работает интерфейс.
type Session interface {
	View() *sim.View
	Send(c sim.Command)
	Messages() []string
	Side() int
	SetSide(s int)      // только песочница
	Lobby() *LobbyState // лобби сетевой игры (nil — не сетевая)
	PickSide(side int)  // выбрать сторону в лобби
	StartGame()         // начать партию (только хост)
	SendNote(n Note)    // голосовой дебаг-комментарий: хост сохраняет и распознаёт речь
	ToggleBot(side int) // добавить или убрать бота за сторону (только хост, до начала партии)
	IsHost() bool
	Sandbox() bool
	Status() string // "" — идёт игра
	Lost() bool     // связь с хостом потеряна окончательно (переподключение не удалось)
	Save(path string) error
	Close()
}

// StatusLobby — состояние клиента, пока партия не началась.
const StatusLobby = "Лобби"

// Hello — первое сообщение клиента.
type Hello struct {
	Version  int
	DataHash string
	Name     string // имя игрока (пусто — «Игрок N»)
}

// PlayerName — имя этого игрока в сетевой игре; выставляет интерфейс до создания или подключения к игре.
var PlayerName string

// MaxNameRunes — предельная длина имени игрока.
const MaxNameRunes = 20

// CleanName приводит имя игрока к допустимому виду: без управляющих символов и лишних пробелов, не длиннее MaxNameRunes.
func CleanName(s string) string {
	var out []rune
	space := false
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		need := 1
		if space && len(out) > 0 {
			need = 2 // пробел между словами и сам знак
		}
		if len(out)+need > MaxNameRunes {
			break
		}
		if need == 2 {
			out = append(out, ' ')
		}
		space = false
		out = append(out, r)
	}
	return string(out)
}

// MaxPerSide — сколько игроков может играть за одну сторону; всего до 6.
const MaxPerSide = 3

// Welcome — ответ хоста.
type Welcome struct {
	ID    int // номер игрока (0 — хост)
	Error string
}

// Pick — выбор стороны клиентом.
type Pick struct{ Side int }

// LobbyPlayer — игрок в лобби.
type LobbyPlayer struct {
	ID   int
	Name string
	Side int // -1 — сторона ещё не выбрана
	Host bool
}

// LobbyState — состояние лобби, которое хост рассылает всем игрокам.
type LobbyState struct {
	You     int // номер получателя
	Players []LobbyPlayer
	Started bool
	Max     int
	Bots    [2]bool // за сторону играет бот (занимает одно место)
}

// Count — сколько игроков на стороне side.
func (l *LobbyState) Count(side int) int {
	n := 0
	for _, p := range l.Players {
		if p.Side == side {
			n++
		}
	}
	return n
}

// Me — запись получателя.
func (l *LobbyState) Me() LobbyPlayer {
	for _, p := range l.Players {
		if p.ID == l.You {
			return p
		}
	}
	return LobbyPlayer{ID: l.You, Side: -1}
}

// Msg — конверт сетевого сообщения.
type Msg struct {
	Hello   *Hello
	Welcome *Welcome
	Cmd     *sim.Command
	View    *sim.View
	Notice  string
	Lobby   *LobbyState
	Pick    *Pick
	Voice   *VoiceChunk // кусок голосового комментария (клиент → хост)
}

// conn — gob поверх сжатого потока.
type conn struct {
	c   net.Conn
	fw  *flate.Writer
	enc *gob.Encoder
	dec *gob.Decoder
	mu  sync.Mutex
	lim *limitReader // предел размера входящего сообщения (только на стороне хоста)
}

// maxClientMsg — самое большое сообщение от клиента (в разжатом виде): приказы малы, куски голоса — 64 КБ.
const maxClientMsg = 4 << 20

var errMsgTooBig = errors.New("слишком большое сообщение")

// limitReader не даёт прочитать больше max байт между сбросами счётчика (защита от «бомбы» в сжатом потоке).
type limitReader struct {
	r   io.Reader
	n   int64
	max int64
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.n >= l.max {
		return 0, errMsgTooBig
	}
	if rem := l.max - l.n; int64(len(p)) > rem {
		p = p[:rem]
	}
	n, err := l.r.Read(p)
	l.n += int64(n)
	return n, err
}

func newConn(c net.Conn) *conn { return newConnLimit(c, 0) }

// newConnLimit — соединение, у которого входящее сообщение не может быть больше max байт (0 — без предела).
func newConnLimit(c net.Conn, max int64) *conn {
	fw, _ := flate.NewWriter(c, flate.BestSpeed)
	k := &conn{c: c, fw: fw, enc: gob.NewEncoder(fw)}
	var r io.Reader = flate.NewReader(c)
	if max > 0 {
		k.lim = &limitReader{r: r, max: max}
		r = k.lim
	}
	k.dec = gob.NewDecoder(r)
	return k
}

func (k *conn) send(m *Msg) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if err := k.enc.Encode(m); err != nil {
		return err
	}
	return k.fw.Flush()
}

func (k *conn) recv() (*Msg, error) {
	if k.lim != nil {
		k.lim.n = 0
	}
	var m Msg
	err := k.dec.Decode(&m)
	return &m, err
}

// DataHash — отпечаток игровых данных (у обоих игроков должен совпадать).
func DataHash(override string) string {
	h := sha256.New()
	for _, f := range data.Files {
		b, err := os.ReadFile(filepath.Join(override, f))
		if err != nil || override == "" {
			b, _ = data.DefaultFile(f)
		}
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// LocalIPs — адреса этого компьютера (адрес Radmin VPN обычно 26.x.x.x).
func LocalIPs() []string {
	var out []string
	ifs, _ := net.InterfaceAddrs()
	for _, a := range ifs {
		if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil && !ip.IP.IsLoopback() {
			s := ip.IP.String()
			out = append(out, s)
		}
	}
	sort.Slice(out, func(a, b int) bool {
		return strings.HasPrefix(out[a], "26.") && !strings.HasPrefix(out[b], "26.")
	})
	return out
}

// ---------------------------------------------------------------------
// Хост и песочница.

// Host — локальная симуляция; при сетевой игре принимает до 5 клиентов (до 3 игроков на сторону).
type Host struct {
	mu sync.Mutex
	// lobbyMu держится от снимка лобби до его отправки: иначе два одновременных изменения могли уйти клиенту
	// в обратном порядке, и у него навсегда оставался старый состав (а без своей стороны он не шлёт приказы).
	// Берётся раньше mu.
	lobbyMu  sync.Mutex
	w        *sim.World
	side     int // сторона хоста
	sandbox  bool
	ln       net.Listener
	players  []*player
	nextID   int
	started  bool // сетевая партия началась (до этого — лобби)
	network  bool
	msgs     []string
	stop     chan struct{}
	view     *sim.View
	viewAt   time.Time
	dataHash string
	ai       *ai.AI    // компьютерный противник (одиночная игра)
	bots     [2]*ai.AI // боты за стороны в сетевой игре (добавляет хост в лобби)
	noteDir  string    // папка голосовых комментариев партии
	noteN    int
	crashed  string // непусто, если симуляция упала: партия остановлена, это текст для игроков

	greeting atomic.Int32 // сколько соединений сейчас проходят рукопожатие

	tickHook func()            // только для тестов: вызывается в начале каждого шага цикла хоста
	cmdHook  func(sim.Command) // только для тестов: вызывается для каждого приказа клиента перед выполнением
}

// maxGreeting — сколько соединений одновременно может проходить рукопожатие (остальные закрываются сразу).
const maxGreeting = 16

// player — подключённый клиент.
type player struct {
	id      int
	name    string // имя в лобби (уникальное)
	k       *conn
	side    int // -1 — не выбрана
	sending bool
	lastEv  uint64
	layers  layerMemo // слои карты, отправленные игроку в последний раз
	asm     assembler // собираемые голосовые комментарии
}

// LogDir — папка журналов партий; пусто — журнал не ведётся (например, в тестах).
var LogDir string

// KeepLogs — сколько новейших журналов партий и папок голосовых заметок хранить; 0 — не чистить.
var KeepLogs = 30

// EmergencyDir — папка аварийных сохранений (crash_<время>.sav) на случай падения симуляции; пусто — не сохранять.
var EmergencyDir string

// startLog открывает журнал партии: <LogDir>/<время>_<режим>.jsonl.
func startLog(w *sim.World, mode string, extra map[string]any) {
	if LogDir == "" {
		return
	}
	if err := os.MkdirAll(LogDir, 0o755); err != nil {
		return
	}
	name := time.Now().Format("2006-01-02_15-04-05") + "_" + mode + ".jsonl"
	f, err := os.Create(filepath.Join(LogDir, name))
	if err != nil {
		return
	}
	if extra == nil {
		extra = map[string]any{}
	}
	extra["protocol"] = Version
	extra["version"] = version.Version
	w.SetRecorder(f, mode, extra)
	PruneLogs(LogDir, KeepLogs)
}

// NewSandbox — одиночная игра без сети.
func NewSandbox(w *sim.World, side int) *Host {
	startLog(w, "sandbox", map[string]any{"side": side})
	w.NetHost = false
	w.Human = side
	h := &Host{w: w, side: side, sandbox: true, stop: make(chan struct{})}
	go h.loop()
	return h
}

// NewSolo — одиночная игра: человек играет за сторону human, другой стороной
// управляет ИИ. Правила и туман войны те же, что в сетевой игре.
func NewSolo(w *sim.World, human int) *Host {
	w.Sandbox, w.Solo, w.Human, w.NetHost = true, true, human, false
	w.StartPlacement()
	startLog(w, "solo", map[string]any{"human": human})
	h := &Host{w: w, side: human, sandbox: true, ai: ai.NewLevel(w.Catalog(), 1-human, w.AILevel), stop: make(chan struct{})}
	go h.loop()
	return h
}

// NewHost — сетевая игра: ждёт клиента на порту.
func NewHost(w *sim.World, side int, port int, dataHash string) (*Host, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}
	w.StartPlacement()
	w.NetHost, w.HostSide = true, side
	startLog(w, "network", map[string]any{"host_side": side, "data_hash": dataHash})
	h := &Host{w: w, side: side, ln: ln, stop: make(chan struct{}), dataHash: dataHash, network: true, nextID: 1}
	go h.accept()
	go h.loop()
	h.startAnnounce()
	return h, nil
}

func (h *Host) accept() {
	defer crash.Guard("netplay.accept")
	for {
		c, err := h.ln.Accept()
		if err != nil {
			return
		}
		// Рукопожатие — в своей горутине: молчащее соединение не должно задерживать остальных.
		if h.greeting.Add(1) > maxGreeting {
			h.greeting.Add(-1)
			c.Close()
			continue
		}
		go func() {
			defer h.greeting.Add(-1)
			defer crash.Guard("netplay.greet", func(any) { c.Close() })
			h.greet(c)
		}()
	}
}

// greet проверяет первое сообщение нового соединения и принимает игрока.
func (h *Host) greet(c net.Conn) {
	keepAlive(c)
	k := newConnLimit(c, maxClientMsg)
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	m, err := k.recv()
	c.SetReadDeadline(time.Time{})
	if err != nil || m.Hello == nil {
		c.Close()
		return
	}
	if m.Hello.Version != Version {
		k.send(&Msg{Welcome: &Welcome{Error: "разные версии игры"}})
		c.Close()
		return
	}
	if m.Hello.DataHash != h.dataHash {
		k.send(&Msg{Welcome: &Welcome{Error: "игровые данные (папка data) у игроков различаются"}})
		c.Close()
		return
	}
	h.lobbyMu.Lock() // пока новичок не получил приветствие, ему не шлют ничего другого
	h.mu.Lock()
	if len(h.players) >= 2*MaxPerSide-1 {
		h.mu.Unlock()
		h.lobbyMu.Unlock()
		k.send(&Msg{Welcome: &Welcome{Error: "в игре уже 6 игроков"}})
		c.Close()
		return
	}
	p := &player{id: h.nextID, k: k, side: -1}
	h.nextID++
	p.name = h.uniqueName(m.Hello.Name, p.id)
	h.players = append(h.players, p)
	h.note(fmt.Sprintf("%s подключился: %s", p.name, c.RemoteAddr().String()))
	h.msgs = append(h.msgs, p.name+" подключился")
	ls := h.lobbyFor(p.id)
	h.mu.Unlock()
	k.send(&Msg{Welcome: &Welcome{ID: p.id}})
	k.send(&Msg{Lobby: ls})
	h.lobbyMu.Unlock()
	h.broadcastLobby(p.id)
	go h.readPlayer(p)
}

// hostName — имя хоста в лобби.
func (h *Host) hostName() string {
	if n := CleanName(PlayerName); n != "" {
		return n
	}
	return "Хост"
}

// uniqueName — имя нового игрока: чужое и пустое заменяется на «Игрок N», совпадающее с занятым получает номер (под блокировкой).
func (h *Host) uniqueName(raw string, id int) string {
	base := CleanName(raw)
	if base == "" {
		return fmt.Sprintf("Игрок %d", id)
	}
	name := base
	for n := 2; h.nameTaken(name); n++ {
		name = fmt.Sprintf("%s (%d)", base, n)
	}
	return name
}

func (h *Host) nameTaken(name string) bool {
	if strings.EqualFold(name, h.hostName()) {
		return true
	}
	for _, p := range h.players {
		if strings.EqualFold(p.name, name) {
			return true
		}
	}
	return false
}

// note пишет заметку в журнал партии (под блокировкой хоста).
func (h *Host) note(text string) { h.w.RecordNote(text) }

// humans — сколько живых игроков на стороне (хост тоже считается).
func (h *Host) humans(side int) int {
	n := 0
	if h.side == side {
		n++
	}
	for _, p := range h.players {
		if p.side == side {
			n++
		}
	}
	return n
}

// taken — сколько мест на стороне занято: живые игроки и бот.
func (h *Host) taken(side int) int {
	n := h.humans(side)
	if h.bots[side] != nil {
		n++
	}
	return n
}

// present — есть ли у стороны кто-то, кто ею играет.
func (h *Host) present(side int) bool { return h.humans(side) > 0 || h.bots[side] != nil }

// ToggleBot — хост добавляет бота за сторону или убирает его; только до начала партии.
func (h *Host) ToggleBot(side int) {
	h.mu.Lock()
	if !h.network || h.started || side < 0 || side > 1 {
		h.mu.Unlock()
		return
	}
	if h.bots[side] != nil {
		h.bots[side] = nil
		h.note("Бот убран: " + data.SideNames[side])
	} else {
		if h.taken(side) >= MaxPerSide {
			h.mu.Unlock()
			return
		}
		h.bots[side] = ai.New(h.w.Catalog(), side)
		h.note("Добавлен бот: " + data.SideNames[side])
	}
	h.mu.Unlock()
	h.broadcastLobby(-1)
}

// lobbyFor — состояние лобби для игрока id.
func (h *Host) lobbyFor(id int) *LobbyState {
	ls := &LobbyState{You: id, Started: h.started, Max: MaxPerSide, Bots: [2]bool{h.bots[0] != nil, h.bots[1] != nil}}
	ls.Players = append(ls.Players, LobbyPlayer{ID: 0, Name: h.hostName(), Side: h.side, Host: true})
	for _, p := range h.players {
		ls.Players = append(ls.Players, LobbyPlayer{ID: p.id, Name: p.name, Side: p.side})
	}
	return ls
}

// broadcastLobby рассылает лобби всем клиентам, кроме except (−1 — всем).
func (h *Host) broadcastLobby(except int) {
	h.lobbyMu.Lock()
	defer h.lobbyMu.Unlock()
	h.mu.Lock()
	type out struct {
		k  *conn
		ls *LobbyState
	}
	var outs []out
	for _, p := range h.players {
		if p.id != except {
			outs = append(outs, out{p.k, h.lobbyFor(p.id)})
		}
	}
	h.mu.Unlock()
	for _, o := range outs {
		o.k.send(&Msg{Lobby: o.ls})
	}
}

// pick — выбор стороны игроком (под блокировкой).
func (h *Host) pick(p *player, side int) string {
	if side < 0 || side > 1 {
		return "Неверная сторона"
	}
	if p.side == side {
		return ""
	}
	if h.started && p.side >= 0 {
		return "После начала партии сторону менять нельзя"
	}
	if h.taken(side) >= MaxPerSide {
		return fmt.Sprintf("За %s уже %d игрока", data.SideNames[side], MaxPerSide)
	}
	p.side = side
	h.note(fmt.Sprintf("%s выбрал сторону: %s", p.name, data.SideNames[side]))
	return ""
}

// dropPlayer убирает игрока из партии и закрывает его соединение.
func (h *Host) dropPlayer(p *player, why string) {
	h.mu.Lock()
	for i, q := range h.players {
		if q == p {
			h.players = append(h.players[:i], h.players[i+1:]...)
			break
		}
	}
	h.note(fmt.Sprintf("%s отключился: %s", p.name, why))
	h.msgs = append(h.msgs, fmt.Sprintf("%s отключился (%s)", p.name, why))
	h.mu.Unlock()
	p.k.c.Close()
	h.broadcastLobby(-1)
}

// safeApply выполняет приказ под блокировкой хоста (вызывающий её держит); паника в приказе не роняет игру.
func (h *Host) safeApply(c sim.Command) (e string) {
	defer crash.Guard("приказ "+c.Kind, func(any) {
		e = "Внутренняя ошибка при выполнении приказа (отчёт — файл crash_*.txt рядом с игрой)"
	})
	return h.w.Apply(c)
}

func (h *Host) readPlayer(p *player) {
	// Сбой в обработке сообщений одного игрока отключает его, а не всю партию.
	defer crash.Guard("netplay.readPlayer", func(any) { h.dropPlayer(p, "внутренняя ошибка хоста") })
	for {
		m, err := p.k.recv()
		if err != nil {
			why := "соединение закрыто"
			if err != io.EOF {
				why = err.Error()
			}
			h.dropPlayer(p, why)
			return
		}
		if m.Pick != nil {
			h.mu.Lock()
			e := h.pick(p, m.Pick.Side)
			h.mu.Unlock()
			if e != "" {
				p.k.send(&Msg{Notice: e})
			}
			h.broadcastLobby(-1)
			continue
		}
		if m.Voice != nil {
			h.handleVoice(p, m.Voice)
			continue
		}
		if m.Cmd != nil {
			h.mu.Lock()
			c := *m.Cmd
			e := ""
			switch {
			case p.side < 0 || !h.started:
				e = "Сначала выберите сторону и дождитесь начала игры"
			case c.Kind == sim.CmdSpeed || c.Kind == sim.CmdPause:
				e = "Скоростью и паузой управляет хост"
			case c.Kind == sim.CmdSurrender && h.humans(p.side) > 1:
				e = SurrenderTeamMsg
			default:
				c.Side, c.Player = p.side, p.id
				if h.cmdHook != nil {
					h.cmdHook(c)
				}
				e = h.apply(c, p.name)
			}
			h.mu.Unlock()
			if e != "" {
				p.k.send(&Msg{Notice: e})
			}
		}
	}
}

// apply выполняет приказ игрока. Если за сторону играют несколько человек, он записывается в журнал команды
// с именем игрока. Вызывается под блокировкой.
func (h *Host) apply(c sim.Command, name string) string {
	var note sim.TeamNote
	ok := false
	if h.network && h.humans(c.Side) > 1 {
		note, ok = h.w.DescribeCommand(c)
	}
	e := h.safeApply(c)
	if e == "" && ok {
		note.Name = name
		h.w.AddTeamNote(c.Side, note)
	}
	return e
}

// running — идёт ли время: партия началась и у каждой стороны есть живой игрок.
func (h *Host) running() bool {
	if h.crashed != "" {
		return false
	}
	if h.sandbox {
		return true
	}
	return h.started && h.present(0) && h.present(1)
}

type outView struct {
	p *player
	v *sim.View
}

func (h *Host) loop() {
	defer crash.Guard("netplay.loop")
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	last := time.Now()
	sendAcc := 0.0
	for {
		select {
		case <-h.stop:
			return
		case now := <-t.C:
			dt := now.Sub(last).Seconds()
			last = now
			if dt > 0.5 {
				dt = 0.5
			}
			outs, ok := h.tick(dt, &sendAcc)
			if !ok {
				h.broadcastNotice(h.crashText())
				return
			}
			for _, o := range outs {
				go func(o outView) {
					defer crash.Guard("netplay.send")
					err := o.p.k.send(&Msg{View: o.v})
					h.mu.Lock()
					o.p.sending = false
					if err == nil {
						if n := len(o.v.Events); n > 0 && o.v.Events[n-1].ID > o.p.lastEv {
							o.p.lastEv = o.v.Events[n-1].ID
						}
					}
					h.mu.Unlock()
					if err != nil {
						o.p.k.c.Close()
					}
				}(o)
			}
		}
	}
}

// tick — один шаг цикла хоста под блокировкой: симуляция, ИИ, подготовка представлений для клиентов.
// false — симуляция упала: она остановлена, партия сохранена аварийно, цикл надо прекращать.
func (h *Host) tick(dt float64, sendAcc *float64) (outs []outView, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			h.simPanic(r)
			outs, ok = nil, false
		}
	}()
	if h.tickHook != nil {
		h.tickHook()
	}
	if h.running() {
		h.w.Update(dt)
		if h.ai != nil && (!h.w.Paused() || h.w.Placement) {
			h.ai.Tick(h.w)
		}
		for _, b := range h.bots {
			if b != nil && (!h.w.Paused() || h.w.Placement) {
				b.Tick(h.w)
			}
		}
	}
	*sendAcc += dt
	if h.started && *sendAcc >= 0.2 {
		*sendAcc = 0
		outs = h.collectViews()
	}
	return outs, true
}

// simPanic вызывается под блокировкой хоста из recover: пишет отчёт, пытается сохранить партию
// (состояние после сбоя может быть неполным, поэтому сохранение защищено отдельно) и останавливает симуляцию.
func (h *Host) simPanic(r any) {
	report := crash.Report("симуляция (netplay.loop)", r)
	saved := ""
	if EmergencyDir != "" {
		func() {
			defer func() { recover() }()
			os.MkdirAll(EmergencyDir, 0o755)
			p := filepath.Join(EmergencyDir, "crash_"+time.Now().Format("2006-01-02_15-04-05")+".sav")
			if h.w.Save(p) == nil {
				saved = p
			}
		}()
	}
	text := "Симуляция остановлена из-за внутренней ошибки. Отчёт: " + report
	if saved != "" {
		text += ". Партия сохранена: " + saved
	}
	h.crashed = text
	func() {
		defer func() { recover() }()
		h.note(text)
	}()
	go crash.Show("Attrition — внутренняя ошибка", text)
}

// crashText — сообщение об остановке симуляции (пусто, если она не падала).
func (h *Host) crashText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.crashed
}

// broadcastNotice рассылает всем игрокам текстовое сообщение.
func (h *Host) broadcastNotice(text string) {
	h.lobbyMu.Lock()
	defer h.lobbyMu.Unlock()
	h.mu.Lock()
	var ks []*conn
	for _, p := range h.players {
		ks = append(ks, p.k)
	}
	h.mu.Unlock()
	for _, k := range ks {
		k.send(&Msg{Notice: text})
	}
}

// collectViews строит представления для клиентов (под блокировкой): одно на сторону,
// с общим туманом войны; события фильтруются по курсору каждого игрока.
func (h *Host) collectViews() []outView {
	var outs []outView
	for side := 0; side < 2; side++ {
		var due []*player
		minEv := ^uint64(0)
		for _, p := range h.players {
			if p.side == side && !p.sending {
				due = append(due, p)
				if p.lastEv < minEv {
					minEv = p.lastEv
				}
			}
		}
		if len(due) == 0 {
			continue
		}
		base := h.w.BuildView(side, minEv)
		base.Mates = h.humans(side)
		for _, p := range due {
			vv := *base
			vv.Events = nil
			for _, e := range base.Events {
				if e.ID > p.lastEv {
					vv.Events = append(vv.Events, e)
				}
			}
			// Скоростью и паузой управляет хост: клиент видит их, но не меняет.
			stripSameLayers(&vv, &p.layers)
			vv.TimeLocked = true
			vv.MySpeed = vv.Speed
			vv.Pausing = vv.Paused
			p.sending = true
			outs = append(outs, outView{p, &vv})
		}
	}
	return outs
}

// View — представление для локального игрока.
func (h *Host) View() *sim.View {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.crashed != "" {
		return h.view // состояние после сбоя не пересобираем: показываем последнее целое представление (или ничего)
	}
	if h.view != nil && time.Since(h.viewAt) < 90*time.Millisecond && h.view.Side == h.side {
		return h.view
	}
	h.view = h.w.BuildView(h.side, 0)
	if h.network {
		h.view.Mates = h.humans(h.side)
	}
	h.viewAt = time.Now()
	return h.view
}

// Send — приказ локального игрока.
func (h *Host) Send(c sim.Command) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.crashed != "" {
		return
	}
	c.Side = h.side
	e := ""
	if c.Kind == sim.CmdSurrender && h.humans(h.side) > 1 {
		e = SurrenderTeamMsg
	} else {
		e = h.apply(c, h.hostName())
	}
	h.view = nil
	if e != "" {
		h.msgs = append(h.msgs, e)
	}
}

// Messages — накопленные сообщения.
func (h *Host) Messages() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.msgs
	h.msgs = nil
	return m
}

func (h *Host) Side() int { return h.side }

// Lobby, PickSide и StartGame нужны только сетевой игре.

// SetSide — смена стороны в песочнице.
func (h *Host) SetSide(s int) {
	if h.sandbox && h.ai == nil {
		h.mu.Lock()
		h.side = s
		h.w.Human = s
		h.view = nil
		h.mu.Unlock()
	}
}

func (h *Host) IsHost() bool  { return true }
func (h *Host) Sandbox() bool { return h.sandbox }
func (h *Host) Lost() bool    { return false }

func (h *Host) Status() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.crashed != "" {
		return h.crashed
	}
	if h.network && h.started {
		for side := 0; side < 2; side++ {
			if !h.present(side) {
				return fmt.Sprintf("За сторону «%s» никого нет — пауза до возвращения игроков", data.SideNames[side])
			}
		}
	}
	return ""
}

// Lobby — состояние лобби (nil вне сетевой игры).
func (h *Host) Lobby() *LobbyState {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.network {
		return nil
	}
	return h.lobbyFor(0)
}

// PickSide — хост выбирает свою сторону (только до начала партии).
func (h *Host) PickSide(side int) {
	h.mu.Lock()
	if !h.network || h.started || side < 0 || side > 1 || side == h.side || h.taken(side) >= MaxPerSide {
		h.mu.Unlock()
		return
	}
	h.side = side
	h.w.HostSide = side
	h.view = nil
	h.mu.Unlock()
	h.broadcastLobby(-1)
}

// StartGame — хост начинает партию; нужен хотя бы один игрок за каждую сторону.
func (h *Host) StartGame() {
	h.mu.Lock()
	if !h.network || h.started || !h.present(0) || !h.present(1) {
		h.mu.Unlock()
		return
	}
	h.started = true
	h.note("Партия началась")
	h.mu.Unlock()
	h.broadcastLobby(-1)
}

// Save сохраняет партию.
func (h *Host) Save(path string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.w.Save(path)
}

// Close останавливает хост.
func (h *Host) Close() {
	select {
	case <-h.stop:
	default:
		close(h.stop)
	}
	h.mu.Lock()
	h.w.CloseRecorder()
	if h.ln != nil {
		h.ln.Close()
	}
	for _, p := range h.players {
		p.k.c.Close()
	}
	h.mu.Unlock()
}

// World — прямой доступ (для тестов).
func (h *Host) World() *sim.World { return h.w }

// ---------------------------------------------------------------------
// Клиент.

// Client — подключение к хосту.
type Client struct {
	mu     sync.Mutex
	k      *conn
	id     int
	lobby  *LobbyState
	view   *sim.View
	events []sim.Event
	lastEv uint64
	msgs   []string
	status string
	closed bool
	addr   string // адрес хоста для переподключения
	hash   string
	lost   bool // переподключение не удалось: связь с хостом потеряна окончательно
	// lastSide — сторона, за которую играли до обрыва (-1 — не выбирали).
	lastSide int

	// Исходящие сообщения уходят одним потоком-отправителем, чтобы приказы доходили до хоста строго по порядку.
	out  chan *Msg // приказы и выбор стороны
	bulk chan *Msg // крупные куски (голосовые комментарии): уходят, когда очередь приказов пуста
	done chan struct{}
	once sync.Once
}

// Размеры очередей исходящих сообщений клиента.
const (
	outQueue  = 1024
	bulkQueue = 4
)

// keepAlive включает TCP keep-alive: обрыв связи замечается за десятки секунд, а не часы.
func keepAlive(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetKeepAlive(true)
		tc.SetKeepAlivePeriod(15 * time.Second)
	}
}

// handshake устанавливает соединение с хостом и возвращает его и номер игрока.
func handshake(addr, dataHash string) (*conn, int, error) {
	c, err := net.DialTimeout("tcp", addr, 8*time.Second)
	if err != nil {
		return nil, 0, err
	}
	keepAlive(c)
	k := newConn(c)
	if err := k.send(&Msg{Hello: &Hello{Version: Version, DataHash: dataHash, Name: CleanName(PlayerName)}}); err != nil {
		c.Close()
		return nil, 0, err
	}
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	m, err := k.recv()
	c.SetReadDeadline(time.Time{})
	if err != nil {
		c.Close()
		return nil, 0, err
	}
	if m.Welcome == nil {
		c.Close()
		return nil, 0, fmt.Errorf("неожиданный ответ хоста")
	}
	if m.Welcome.Error != "" {
		c.Close()
		return nil, 0, fmt.Errorf("%s", m.Welcome.Error)
	}
	return k, m.Welcome.ID, nil
}

// Connect подключается к хосту.
func Connect(addr string, dataHash string) (*Client, error) {
	if !strings.Contains(addr, ":") {
		addr = fmt.Sprintf("%s:%d", addr, DefaultPort)
	}
	k, id, err := handshake(addr, dataHash)
	if err != nil {
		return nil, err
	}
	cl := &Client{k: k, id: id, status: StatusLobby, addr: addr, hash: dataHash, lastSide: -1,
		out: make(chan *Msg, outQueue), bulk: make(chan *Msg, bulkQueue), done: make(chan struct{})}
	go cl.read()
	go cl.sender()
	return cl, nil
}

// sender — единственный поток, пишущий в соединение клиента: сообщения уходят в порядке постановки в очередь,
// приказы обгоняют крупные куски.
func (cl *Client) sender() {
	defer crash.Guard("netplay.client.sender")
	for {
		var m *Msg
		select {
		case m = <-cl.out:
		default:
			select {
			case m = <-cl.out:
			case m = <-cl.bulk:
			case <-cl.done:
				return
			}
		}
		cl.mu.Lock()
		k := cl.k
		cl.mu.Unlock()
		if err := k.send(m); err != nil {
			cl.sendFailed(m, err)
		}
	}
}

// sendFailed сообщает игроку, что сообщение не ушло (если клиент не закрыт нарочно).
func (cl *Client) sendFailed(m *Msg, err error) {
	what := "Не удалось отправить приказ: "
	switch {
	case m.Voice != nil:
		what = "Не удалось отправить комментарий: "
	case m.Pick != nil:
		what = "Не удалось выбрать сторону: "
	}
	cl.mu.Lock()
	if !cl.closed {
		cl.msgs = append(cl.msgs, what+err.Error())
	}
	cl.mu.Unlock()
}

// enqueue ставит сообщение в очередь отправки; если очередь переполнена (хост не отвечает), сообщение отбрасывается.
func (cl *Client) enqueue(m *Msg) {
	select {
	case cl.out <- m:
	default:
		cl.mu.Lock()
		cl.msgs = append(cl.msgs, "Связь с хостом перегружена: приказ отброшен")
		cl.mu.Unlock()
	}
}

// Попытки переподключения после обрыва связи (переменные — чтобы тесты не ждали по 10 секунд).
var (
	reconnectTries = 5
	reconnectPause = 2 * time.Second
)

func (cl *Client) read() {
	defer crash.Guard("netplay.client.read", func(any) {
		cl.setStatus("Внутренняя ошибка клиента: связь с хостом прервана")
	})
	for {
		cl.mu.Lock()
		k := cl.k
		cl.mu.Unlock()
		m, err := k.recv()
		if err != nil {
			if cl.reconnect(err) {
				continue
			}
			return
		}
		cl.mu.Lock()
		if m.View != nil {
			for _, e := range m.View.Events {
				if e.ID > cl.lastEv {
					cl.events = append(cl.events, e)
					cl.lastEv = e.ID
				}
			}
			if len(cl.events) > 300 {
				cl.events = cl.events[len(cl.events)-300:]
			}
			m.View.Events = append([]sim.Event{}, cl.events...)
			if prev := cl.view; prev != nil {
				v := m.View
				if v.SameLayers&1 != 0 {
					v.Owner = prev.Owner
				}
				if v.SameLayers&2 != 0 {
					v.Fog = prev.Fog
				}
				if v.SameLayers&4 != 0 {
					v.Fort = prev.Fort
				}
				if v.SameLayers&8 != 0 {
					v.Pressure = prev.Pressure
				}
			}
			cl.view = m.View
			cl.status = ""
		}
		if m.Lobby != nil {
			cl.lobby = m.Lobby
			if s := m.Lobby.Me().Side; s >= 0 {
				cl.lastSide = s
			}
		}
		if m.Notice != "" {
			cl.msgs = append(cl.msgs, m.Notice)
		}
		cl.mu.Unlock()
	}
}

// reconnect пытается вернуться в игру после обрыва: заново подключается и занимает прежнюю сторону.
// Возвращает false, если клиент закрыт или хост недоступен (статус с причиной остаётся на экране).
func (cl *Client) reconnect(cause error) bool {
	cl.mu.Lock()
	if cl.closed {
		cl.mu.Unlock()
		return false
	}
	addr, hash, side := cl.addr, cl.hash, cl.lastSide
	cl.mu.Unlock()
	why := "связь с хостом потеряна: " + cause.Error()
	if cause == io.EOF {
		why = "хост закрыл соединение"
	}
	if addr == "" {
		cl.giveUp(capFirst(why))
		return false
	}
	for n := 1; n <= reconnectTries; n++ {
		cl.setStatus(fmt.Sprintf("%s. Переподключение… %d/%d", capFirst(why), n, reconnectTries))
		time.Sleep(reconnectPause)
		cl.mu.Lock()
		closed := cl.closed
		cl.mu.Unlock()
		if closed {
			return false
		}
		k, id, err := handshake(addr, hash)
		if err != nil {
			why = "не удалось переподключиться: " + err.Error()
			continue
		}
		cl.mu.Lock()
		if cl.closed {
			cl.mu.Unlock()
			k.c.Close()
			return false
		}
		cl.k, cl.id = k, id
		cl.msgs = append(cl.msgs, "Связь восстановлена")
		cl.mu.Unlock()
		if side >= 0 {
			cl.enqueue(&Msg{Pick: &Pick{Side: side}})
		}
		return true
	}
	cl.giveUp(capFirst(why))
	return false
}

// giveUp фиксирует окончательную потерю связи с хостом.
func (cl *Client) giveUp(why string) {
	cl.mu.Lock()
	cl.status, cl.lost = why, true
	cl.mu.Unlock()
}

func (cl *Client) setStatus(s string) {
	cl.mu.Lock()
	cl.status = s
	cl.mu.Unlock()
}

// Lost — связь с хостом потеряна окончательно (все попытки переподключения исчерпаны).
func (cl *Client) Lost() bool {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	return cl.lost
}

func capFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func (cl *Client) View() *sim.View {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	return cl.view
}

func (cl *Client) Send(c sim.Command) {
	if cl.Side() < 0 {
		return
	}
	c.Side = cl.Side()
	cl.enqueue(&Msg{Cmd: &c})
}

func (cl *Client) Messages() []string {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	m := cl.msgs
	cl.msgs = nil
	return m
}

func (cl *Client) Side() int {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	if cl.lobby == nil {
		return -1
	}
	return cl.lobby.Me().Side
}

// Lobby — последнее состояние лобби от хоста.
func (cl *Client) Lobby() *LobbyState {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	return cl.lobby
}

// PickSide просит хост перевести игрока на сторону side.
func (cl *Client) PickSide(side int) {
	cl.enqueue(&Msg{Pick: &Pick{Side: side}})
}

func (cl *Client) StartGame()    {}
func (cl *Client) ToggleBot(int) {}
func (cl *Client) SetSide(int)   {}
func (cl *Client) IsHost() bool  { return false }
func (cl *Client) Sandbox() bool { return false }
func (cl *Client) Save(string) error {
	return fmt.Errorf("сохранять может только хост")
}

func (cl *Client) Status() string {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	return cl.status
}

func (cl *Client) Close() {
	cl.mu.Lock()
	cl.closed = true
	k := cl.k
	cl.mu.Unlock()
	cl.once.Do(func() { close(cl.done) })
	k.c.Close()
}

// NewWorld — удобная обёртка для создания партии.
func NewWorld(cat *data.Catalog, m *world.MapData, sandbox bool) *sim.World {
	return sim.New(cat, m, sandbox)
}

// Advance — перемотка песочницы на minutes игровых минут (для отладки).
func (h *Host) Advance(minutes float64, f func(w *sim.World)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f != nil {
		f(h.w)
	}
	for k := 0.0; k < minutes; k++ {
		h.w.Step(1)
		if h.ai != nil {
			h.ai.Tick(h.w)
		}
	}
	h.view = nil
}

// layerMemo — что из слоёв карты уже отправлено игроку: контрольные суммы и сами срезы.
type layerMemo struct {
	sums [4]uint32
	ptrs [4]*uint8 // начало отправленного среза: симуляция не меняет опубликованные слои, тот же срез — тот же слой
	sent bool
}

// stripSameLayers убирает из представления слои карты, не изменившиеся с прошлой отправки этому игроку.
// Симуляция отдаёт прежний срез, если слой не менялся, — тогда хватает сравнения указателей, без CRC.
func stripSameLayers(v *sim.View, m *layerMemo) {
	layers := [4]*[]uint8{&v.Owner, &v.Fog, &v.Fort, &v.Pressure}
	for i, l := range layers {
		var p *uint8
		if len(*l) > 0 {
			p = &(*l)[0]
		}
		same := false
		if m.sent && p != nil && p == m.ptrs[i] {
			same = true
		} else {
			sum := crc32.ChecksumIEEE(*l)
			same = m.sent && sum == m.sums[i]
			m.sums[i] = sum
		}
		m.ptrs[i] = p
		if same {
			v.SameLayers |= 1 << i
			*l = nil
		}
	}
	m.sent = true
}
