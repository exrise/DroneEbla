//go:build windows

package voice

import (
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Запись через WinMM (waveIn): не требует cgo и сторонних библиотек. Буферы по 100 мс опрашиваются из горутины.

var (
	winmm              = syscall.NewLazyDLL("winmm.dll")
	procWaveInOpen     = winmm.NewProc("waveInOpen")
	procWaveInClose    = winmm.NewProc("waveInClose")
	procWaveInPrepare  = winmm.NewProc("waveInPrepareHeader")
	procWaveInUnprep   = winmm.NewProc("waveInUnprepareHeader")
	procWaveInAddBuf   = winmm.NewProc("waveInAddBuffer")
	procWaveInStart    = winmm.NewProc("waveInStart")
	procWaveInStop     = winmm.NewProc("waveInStop")
	procWaveInReset    = winmm.NewProc("waveInReset")
	procWaveInGetError = winmm.NewProc("waveInGetErrorTextW")
)

const (
	waveMapper = 0xFFFFFFFF
	whdrDone   = 1
	bufCount   = 4
	bufBytes   = BytesPerSec / 10
)

type waveFormat struct {
	Tag        uint16
	Channels   uint16
	SampleRate uint32
	AvgBytes   uint32
	BlockAlign uint16
	Bits       uint16
	Size       uint16
}

type waveHdr struct {
	Data     uintptr
	Length   uint32
	Recorded uint32
	User     uintptr
	Flags    uint32
	Loops    uint32
	Next     uintptr
	Reserved uintptr
}

// Recorder — идущая запись с микрофона.
type Recorder struct {
	h     uintptr
	hdrs  [bufCount]*waveHdr
	bufs  [bufCount][]byte
	next  int
	max   int
	mu    sync.Mutex
	pcm   []byte
	level float64
	stop  chan struct{}
	done  chan struct{}
}

func mmErr(what string, code uintptr) error {
	buf := make([]uint16, 128)
	procWaveInGetError.Call(code, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return fmt.Errorf("%s: %s", what, syscall.UTF16ToString(buf))
}

// Start начинает запись с микрофона по умолчанию; maxSec — предел длительности.
func Start(maxSec int) (*Recorder, error) {
	r := &Recorder{max: maxSec * BytesPerSec, stop: make(chan struct{}), done: make(chan struct{})}
	f := waveFormat{Tag: 1, Channels: 1, SampleRate: Rate, AvgBytes: BytesPerSec, BlockAlign: 2, Bits: 16}
	if rc, _, _ := procWaveInOpen.Call(uintptr(unsafe.Pointer(&r.h)), waveMapper, uintptr(unsafe.Pointer(&f)), 0, 0, 0); rc != 0 {
		return nil, mmErr("микрофон недоступен", rc)
	}
	for i := range r.hdrs {
		r.bufs[i] = make([]byte, bufBytes)
		r.hdrs[i] = &waveHdr{Data: uintptr(unsafe.Pointer(&r.bufs[i][0])), Length: bufBytes}
		procWaveInPrepare.Call(r.h, uintptr(unsafe.Pointer(r.hdrs[i])), unsafe.Sizeof(waveHdr{}))
		procWaveInAddBuf.Call(r.h, uintptr(unsafe.Pointer(r.hdrs[i])), unsafe.Sizeof(waveHdr{}))
	}
	if rc, _, _ := procWaveInStart.Call(r.h); rc != 0 {
		r.release()
		return nil, mmErr("не удалось начать запись", rc)
	}
	go r.poll()
	return r, nil
}

// drain забирает готовые буферы по порядку и возвращает их в очередь.
func (r *Recorder) drain(requeue bool) {
	for {
		h := r.hdrs[r.next]
		if h.Flags&whdrDone == 0 {
			return
		}
		n := int(h.Recorded)
		r.mu.Lock()
		if n > 0 && len(r.pcm) < r.max {
			if len(r.pcm)+n > r.max {
				n = r.max - len(r.pcm)
			}
			r.pcm = append(r.pcm, r.bufs[r.next][:n]...)
			r.level = Peak(r.bufs[r.next][:n])
		}
		r.mu.Unlock()
		if !requeue {
			h.Flags &^= whdrDone
		} else {
			procWaveInAddBuf.Call(r.h, uintptr(unsafe.Pointer(h)), unsafe.Sizeof(waveHdr{}))
		}
		r.next = (r.next + 1) % bufCount
	}
}

func (r *Recorder) poll() {
	defer close(r.done)
	t := time.NewTicker(30 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-r.stop:
			return
		case <-t.C:
			r.drain(true)
		}
	}
}

func (r *Recorder) release() {
	for i := range r.hdrs {
		if r.hdrs[i] != nil {
			procWaveInUnprep.Call(r.h, uintptr(unsafe.Pointer(r.hdrs[i])), unsafe.Sizeof(waveHdr{}))
		}
	}
	procWaveInClose.Call(r.h)
}

// Stop останавливает запись и возвращает отсчёты (16 бит, моно, 16 кГц).
func (r *Recorder) Stop() []byte {
	close(r.stop)
	<-r.done
	procWaveInStop.Call(r.h)
	procWaveInReset.Call(r.h) // отдаёт недозаполненные буферы
	r.drain(false)
	r.release()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pcm
}

// Seconds — сколько секунд записано.
func (r *Recorder) Seconds() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return float64(len(r.pcm)) / BytesPerSec
}

// Level — громкость последнего блока, 0…1.
func (r *Recorder) Level() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.level
}

// Full — достигнут ли предел длительности.
func (r *Recorder) Full() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.pcm) >= r.max
}
