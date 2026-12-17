// Package voice записывает речь с микрофона: 16 кГц, моно, 16 бит — формат, который ждёт whisper.cpp.
package voice

import (
	"encoding/binary"
	"math"
)

// Rate — частота дискретизации записи, Гц.
const Rate = 16000

// BytesPerSec — размер одной секунды записи.
const BytesPerSec = Rate * 2

// EncodeWAV оборачивает сырые отсчёты (16 бит, моно, little endian) в WAV-файл.
func EncodeWAV(pcm []byte) []byte {
	out := make([]byte, 44, 44+len(pcm))
	copy(out[0:], "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(36+len(pcm)))
	copy(out[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:], 1) // моно
	binary.LittleEndian.PutUint32(out[24:], Rate)
	binary.LittleEndian.PutUint32(out[28:], BytesPerSec)
	binary.LittleEndian.PutUint16(out[32:], 2)
	binary.LittleEndian.PutUint16(out[34:], 16)
	copy(out[36:], "data")
	binary.LittleEndian.PutUint32(out[40:], uint32(len(pcm)))
	return append(out, pcm...)
}

// Peak — громкость последних отсчётов, 0…1 (для индикатора записи).
func Peak(pcm []byte) float64 {
	peak := 0.0
	for i := 0; i+1 < len(pcm); i += 2 {
		v := math.Abs(float64(int16(binary.LittleEndian.Uint16(pcm[i:])))) / 32768
		if v > peak {
			peak = v
		}
	}
	return peak
}
