package brand

import "testing"

// Слово целиком помещается в картинку, а в логотипе есть обе «территории»: светлая слева и акцентная справа.
func TestWord(t *testing.T) {
	img := Word(60)
	b := img.Bounds()
	if b.Dy() != 60 || b.Dx() < 60*5 {
		t.Fatalf("размер %v", b)
	}
	count := func(x0, x1 int) (ink, hot int) {
		for y := 0; y < b.Dy(); y++ {
			for x := x0; x < x1; x++ {
				switch img.NRGBAAt(x, y) {
				case Ink:
					ink++
				case Accent:
					hot++
				}
			}
		}
		return
	}
	if ink, hot := count(0, b.Dx()/2); ink == 0 || hot != 0 {
		t.Fatalf("левая половина: %d светлых, %d акцентных", ink, hot)
	}
	if ink, hot := count(b.Dx()*9/10, b.Dx()); hot <= ink {
		t.Fatalf("правый край: %d светлых, %d акцентных", ink, hot)
	}
}

// Углы значка прозрачны, центр — нет.
func TestIcon(t *testing.T) {
	for _, n := range []int{16, 256} {
		img := Icon(n)
		if a := img.NRGBAAt(0, 0).A; a > 40 {
			t.Errorf("%d: угол непрозрачен (%d)", n, a)
		}
		if a := img.NRGBAAt(n/2, n/2).A; a != 255 {
			t.Errorf("%d: центр прозрачен (%d)", n, a)
		}
	}
}
