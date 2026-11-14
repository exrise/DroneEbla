package voice

import (
	"encoding/binary"
	"testing"
)

func TestEncodeWAV(t *testing.T) {
	pcm := make([]byte, 6400)
	binary.LittleEndian.PutUint16(pcm[10:], 0xC000)
	w := EncodeWAV(pcm)
	if len(w) != 44+len(pcm) || string(w[:4]) != "RIFF" || string(w[8:12]) != "WAVE" || string(w[36:40]) != "data" {
		t.Fatal("неверный заголовок WAV")
	}
	if binary.LittleEndian.Uint32(w[24:]) != Rate || binary.LittleEndian.Uint16(w[22:]) != 1 || binary.LittleEndian.Uint32(w[40:]) != uint32(len(pcm)) {
		t.Fatal("неверные параметры формата")
	}
	if p := Peak(pcm); p < 0.49 || p > 0.51 {
		t.Fatalf("громкость %.2f, ждали 0.5", p)
	}
}
