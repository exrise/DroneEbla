//go:build !windows

package voice

import "errors"

// Recorder — запись с микрофона (на этой платформе не поддерживается).
type Recorder struct{}

// Start начинает запись; maxSec — предел длительности.
func Start(maxSec int) (*Recorder, error) {
	return nil, errors.New("запись с микрофона поддерживается только в Windows")
}

// Stop останавливает запись и возвращает отсчёты.
func (r *Recorder) Stop() []byte { return nil }

// Seconds — сколько секунд записано.
func (r *Recorder) Seconds() float64 { return 0 }

// Level — громкость последнего блока, 0…1.
func (r *Recorder) Level() float64 { return 0 }

// Full — достигнут ли предел длительности.
func (r *Recorder) Full() bool { return false }
