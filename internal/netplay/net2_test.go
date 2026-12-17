package netplay

import (
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/exrise/droneebla/internal/data"
	"github.com/exrise/droneebla/internal/sim"
	"github.com/exrise/droneebla/internal/world"
)

// newTestHost — сетевой хост на свободном порту; возвращает хост и адрес для подключения.
func newTestHost(t *testing.T) (*Host, string) {
	t.Helper()
	cat, err := data.Load("")
	if err != nil {
		t.Fatal(err)
	}
	m, err := world.Load()
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHost(sim.New(cat, m, false), data.RU, 0, DataHash(""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, net.JoinHostPort("127.0.0.1", itoa(h.ln.Addr().(*net.TCPAddr).Port))
}

func connectTest(t *testing.T, addr string) *Client {
	t.Helper()
	cl, err := Connect(addr, DataHash(""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}

// Приказы клиента доходят до хоста строго в том порядке, в котором отданы.
func TestClientCommandsKeepOrder(t *testing.T) {
	h, addr := newTestHost(t)
	cl := connectTest(t, addr)
	cl.PickSide(data.UA)
	waitFor(t, "выбор стороны", func() bool { return cl.Side() == data.UA })
	h.StartGame()
	var mu sync.Mutex
	var got []int
	h.mu.Lock()
	h.cmdHook = func(c sim.Command) {
		if c.Kind == sim.CmdResFund {
			mu.Lock()
			got = append(got, c.Int)
			mu.Unlock()
		}
	}
	h.mu.Unlock()
	const n = 200
	for i := 0; i < n; i++ {
		cl.Send(sim.Command{Kind: sim.CmdResFund, Int: i})
	}
	waitFor(t, "доставка всех приказов", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == n
	})
	mu.Lock()
	defer mu.Unlock()
	for i, v := range got {
		if v != i {
			t.Fatalf("приказ %d пришёл на месте %d: порядок нарушен", v, i)
		}
	}
}

// Молчащее соединение не мешает другим игрокам подключаться.
func TestSilentConnectionDoesNotBlockAccept(t *testing.T) {
	_, addr := newTestHost(t)
	silent, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	start := time.Now()
	done := make(chan error, 1)
	go func() {
		cl, err := Connect(addr, DataHash(""))
		if err == nil {
			cl.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatalf("подключение ждало молчащее соединение дольше %v", time.Since(start))
	}
}

// Сообщение больше предела (даже если оно сжимается в крошку) отключает отправителя, остальные не страдают.
func TestOversizedMessageDropsPlayer(t *testing.T) {
	h, addr := newTestHost(t)
	good := connectTest(t, addr)
	bad := connectTest(t, addr)
	waitFor(t, "два игрока", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.players) == 2
	})
	bad.enqueue(&Msg{Notice: strings.Repeat("\x00", maxClientMsg+1024)})
	waitFor(t, "отключение нарушителя", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.players) == 1
	})
	good.PickSide(data.UA)
	waitFor(t, "второй игрок продолжает работать", func() bool { return good.Side() == data.UA })
}

func TestCleanName(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"  Ива  ", "Ива"},
		{"А\tБ", "А Б"},
		{"Командир   Первый", "Командир Первый"},
		{"\x00\x01", ""},
		{"", ""},
		{"аб\x00вг", "абвг"},
		{"12345678901234567890дальше", "12345678901234567890"},
		{"Один Два Три Четыре Пять Шесть", "Один Два Три Четыре"},
	} {
		if got := CleanName(c.in); got != c.want {
			t.Errorf("CleanName(%q) = %q, ожидалось %q", c.in, got, c.want)
		}
		if n := len([]rune(CleanName(c.in))); n > MaxNameRunes {
			t.Errorf("CleanName(%q): %d знаков больше предела", c.in, n)
		}
	}
}

// Имена игроков видны в лобби; одинаковые различаются номером, пустые получают «Игрок N».
func TestLobbyPlayerNames(t *testing.T) {
	old := PlayerName
	defer func() { PlayerName = old }()
	PlayerName = "Ива"
	h, addr := newTestHost(t)
	a := connectTest(t, addr)
	b := connectTest(t, addr)
	PlayerName = ""
	c := connectTest(t, addr)
	waitFor(t, "лобби у третьего игрока", func() bool { l := c.Lobby(); return l != nil && len(l.Players) == 4 })
	names := map[int]string{}
	for _, p := range c.Lobby().Players {
		names[p.ID] = p.Name
	}
	if names[0] != "Хост" {
		t.Errorf("имя хоста без ника: %q", names[0])
	}
	_ = h
	// Хост на момент входа тоже «Ива» (имя общее на весь тест), поэтому одноимённые получают номера.
	if names[a.id] != "Ива (2)" || names[b.id] != "Ива (3)" {
		t.Errorf("имена одноимённых игроков: %q и %q", names[a.id], names[b.id])
	}
	if want := "Игрок " + itoa(c.id); names[c.id] != want {
		t.Errorf("игрок без имени: %q, ожидалось %q", names[c.id], want)
	}
}

// Если хост пропал, клиент после попыток переподключения сообщает об окончательной потере связи.
func TestClientLostAfterHostGone(t *testing.T) {
	oldTries, oldPause := reconnectTries, reconnectPause
	reconnectTries, reconnectPause = 2, 30*time.Millisecond
	defer func() { reconnectTries, reconnectPause = oldTries, oldPause }()
	h, addr := newTestHost(t)
	cl := connectTest(t, addr)
	if cl.Lost() {
		t.Fatal("связь ещё есть")
	}
	h.Close()
	waitFor(t, "окончательная потеря связи", cl.Lost)
	if st := cl.Status(); st == "" || st == StatusLobby {
		t.Errorf("статус после потери связи: %q", st)
	}
}

// Капитуляция: хост отклоняет её, пока за сторону играет больше одного человека; одинокий игрок сдаться может.
func TestSurrenderRules(t *testing.T) {
	h, addr := newTestHost(t) // хост играет за Россию
	a, b := connectTest(t, addr), connectTest(t, addr)
	a.PickSide(data.UA)
	b.PickSide(data.UA)
	waitFor(t, "двое за Украину", func() bool { return h.Lobby().Count(data.UA) == 2 })
	h.StartGame()
	waitFor(t, "представление", func() bool { return a.View() != nil })
	winner := func() int {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.w.Winner
	}
	a.Send(sim.Command{Kind: sim.CmdSurrender})
	time.Sleep(400 * time.Millisecond)
	if winner() != -1 {
		t.Fatal("двое на стороне: капитуляция одного не должна приниматься")
	}
	b.Close()
	waitFor(t, "остался один за Украину", func() bool { return h.Lobby().Count(data.UA) == 1 })
	a.Send(sim.Command{Kind: sim.CmdSurrender})
	waitFor(t, "капитуляция одинокого игрока", func() bool { return winner() == data.RU })
	waitFor(t, "итоги у клиента", func() bool { v := a.View(); return v != nil && v.Winner == data.RU && v.Final != nil })
}

// Хост, играющий вдвоём со своим соратником, тоже не может сдаться за обоих.
func TestHostSurrenderWithTeammate(t *testing.T) {
	h, addr := newTestHost(t)
	c := connectTest(t, addr)
	c.PickSide(data.RU)
	waitFor(t, "соратник хоста", func() bool { return h.Lobby().Count(data.RU) == 2 })
	h.StartGame()
	h.Send(sim.Command{Kind: sim.CmdSurrender})
	h.mu.Lock()
	w := h.w.Winner
	h.mu.Unlock()
	if w != -1 {
		t.Fatal("хост сдался за обоих игроков своей стороны")
	}
	msgs := h.Messages()
	if !slices.Contains(msgs, SurrenderTeamMsg) {
		t.Fatalf("хост не получил объяснения: %v", msgs)
	}
}
