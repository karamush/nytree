// Package snow моделирует падающий снег из нескольких слоёв частиц.
package snow

import (
	"math"
	"math/rand"
)

// Flake — одна снежинка.
type Flake struct {
	X, Y  float64
	Speed float64 // строк в секунду
	Phase float64 // фаза бокового дрейфа
	Layer int     // 0 — дальний, 1 — средний, 2 — ближний
}

// System — набор частиц снега.
type System struct {
	W, H int
	P    []Flake
	rng  *rand.Rand
	wind float64
	t    float64
}

// New создаёт систему снега.
func New(w, h, count int) *System {
	s := &System{W: max(w, 1), H: max(h, 1), rng: rand.New(rand.NewSource(42))}
	s.ensure(count)
	return s
}

// Count возвращает число частиц.
func (s *System) Count() int { return len(s.P) }

// ensure приводит число частиц к count: лишние отбрасываются, недостающие
// создаются полностью инициализированными (с ненулевой скоростью и случайной
// позицией по всему экрану).
func (s *System) ensure(count int) {
	if count < 0 {
		count = 0
	}
	for len(s.P) < count {
		s.P = append(s.P, s.newFlake(true))
	}
	if len(s.P) > count {
		s.P = s.P[:count]
	}
}

func (s *System) newFlake(anywhere bool) Flake {
	roll := s.rng.Float64()
	layer := 0
	speed := 2 + s.rng.Float64()*3
	switch {
	case roll >= 0.85:
		layer = 2
		speed = 10 + s.rng.Float64()*8
	case roll >= 0.55:
		layer = 1
		speed = 5 + s.rng.Float64()*4
	}
	f := Flake{
		X:     s.rng.Float64() * float64(max(s.W, 1)),
		Speed: speed,
		Phase: s.rng.Float64() * 2 * math.Pi,
		Layer: layer,
	}
	if anywhere {
		f.Y = s.rng.Float64() * float64(max(s.H, 1))
	}
	return f
}

// Resize подстраивает частицы под новый размер экрана: существующие
// пропорционально растягиваются на всю новую ширину и высоту, новые
// создаются сразу по всему экрану.
func (s *System) Resize(w, h, count int) {
	w, h = max(w, 1), max(h, 1)
	oldW, oldH := max(s.W, 1), max(s.H, 1)

	if len(s.P) > count {
		s.P = s.P[:max(count, 0)]
	}
	if w != oldW || h != oldH {
		for i := range s.P {
			p := &s.P[i]
			p.X = p.X * float64(w) / float64(oldW)
			p.Y = p.Y * float64(h) / float64(oldH)
			if p.X < 0 || p.X >= float64(w) {
				p.X = s.rng.Float64() * float64(w)
			}
			if p.Y < 0 || p.Y >= float64(h) {
				p.Y = s.rng.Float64() * float64(h)
			}
		}
	}
	s.W, s.H = w, h
	s.ensure(count)
}

// Update сдвигает снег на dt секунд.
func (s *System) Update(dt float64) {
	s.t += dt
	s.wind = math.Sin(s.t/7) * 1.4
	w := float64(max(s.W, 1))
	h := float64(max(s.H, 1))
	for i := range s.P {
		p := &s.P[i]
		drift := math.Sin(p.Phase+s.t*1.5)*0.9 + s.wind*(0.4+0.3*float64(p.Layer))
		p.X += drift * dt
		p.Y += p.Speed * dt

		if p.Y >= h {
			*p = s.newFlake(false)
			p.Y = -s.rng.Float64()
		}
		if p.X < 0 {
			p.X += w
		} else if p.X >= w {
			p.X -= w
		}
	}
}

// Draw рисует снежинки через колбэк draw. Рисуются только ближние к зрителю
// поверх дальних, чтобы визуально не было каши.
func (s *System) Draw(draw func(x, y int, r rune, sgr string)) {
	for layer := 0; layer <= 2; layer++ {
		var r rune
		var sgr string
		switch layer {
		case 0:
			r, sgr = '.', "\x1b[38;5;244m"
		case 1:
			r, sgr = '*', "\x1b[38;5;255m"
		default:
			r, sgr = '❄', "\x1b[1;38;5;51m"
		}
		for _, p := range s.P {
			if p.Layer != layer {
				continue
			}
			x := int(math.Round(p.X))
			y := int(math.Round(p.Y))
			if y < 0 || y >= s.H || x < 0 || x >= s.W {
				continue
			}
			draw(x, y, r, sgr)
		}
	}
}
