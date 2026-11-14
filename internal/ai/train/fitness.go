package train

// Weights — веса составляющих оценки партии для стороны.
type Weights struct {
	Win    float64 // победа / поражение (по взятию Киева или освобождению страны)
	Terr   float64 // сдвиг доли тайлов стороны среди двух сторон (в долях, поэтому вес большой)
	Ind    float64 // разница сохранности зданий: HP к начальному у своей минус у противника
	Men    float64 // разница изменения людей на фронте (к началу)
	Morale float64 // разница морали, делённая на 100
}

// DefaultWeights — веса по умолчанию.
func DefaultWeights() Weights {
	return Weights{Win: 100, Terr: 1000, Ind: 40, Men: 10, Morale: 10}
}

func ratio(a, b float64) float64 {
	if b <= 0 {
		return 1
	}
	return a / b
}

func clip(x, lim float64) float64 {
	if x > lim {
		return lim
	}
	if x < -lim {
		return -lim
	}
	return x
}

// Terr — сдвиг доли тайлов стороны s в процентных пунктах.
func (r Result) Terr(s int) float64 {
	a, b := r.Stats[s], r.Stats[1-s]
	t0, t1 := float64(a.Tiles0+b.Tiles0), float64(a.Tiles+b.Tiles)
	if t0 <= 0 || t1 <= 0 {
		return 0
	}
	return 100 * (float64(a.Tiles)/t1 - float64(a.Tiles0)/t0)
}

// IndDiff — разница сохранности зданий (своя минус противника, доли).
func (r Result) IndDiff(s int) float64 {
	a, b := r.Stats[s], r.Stats[1-s]
	return ratio(a.HP, a.HP0) - ratio(b.HP, b.HP0)
}

// MenDiff — разница изменения людей на фронте (доли).
func (r Result) MenDiff(s int) float64 {
	a, b := r.Stats[s], r.Stats[1-s]
	return clip(ratio(a.Men, a.Men0)-ratio(b.Men, b.Men0), 2)
}

// Score — оценка партии для стороны s; чем больше, тем лучше.
func (w Weights) Score(r Result, s int) float64 {
	a, b := r.Stats[s], r.Stats[1-s]
	t0, t1 := float64(a.Tiles0+b.Tiles0), float64(a.Tiles+b.Tiles)
	var terr float64
	if t0 > 0 && t1 > 0 {
		terr = float64(a.Tiles)/t1 - float64(a.Tiles0)/t0
	}
	f := w.Terr*terr + w.Ind*r.IndDiff(s) + w.Men*r.MenDiff(s) + w.Morale*(a.Morale-b.Morale)/100
	switch r.Winner {
	case s:
		f += w.Win
	case 1 - s:
		f -= w.Win
	}
	return f
}
