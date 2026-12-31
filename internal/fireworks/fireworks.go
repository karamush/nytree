// Package fireworks моделирует салюты: ракеты взлетают снизу и взрываются
// разноцветными частицами, которые расходятся, тормозят и гаснут.
package fireworks

import (
	"math"
	"math/rand"

	"github.com/karamush/nytree/internal/canvas"
)

const (
	// Отношение ширины ячейки к высоте: чтобы залпы выглядели круглыми.
	aspect = 2.2
	// Гравитация и торможение частиц (в строках/сек и 1/сек).
	gravity = 4.5
	drag    = 1.3
)

var palette = []int{196, 46, 51, 226, 201, 208, 93, 231, 45, 123, 190}

type rocket struct {
	x, y, vy, targetY float64
	color             int
}

type particle struct {
	x, y, vx, vy float64
	age, life    float64
	color        int
}

// System — набор ракет и частиц салюта.
type System struct {
	W, H int

	rng       *rand.Rand
	rockets   []rocket
	particles []particle
	spawnIn   float64

	// Горизонтальные границы ёлки: салюты запускаются только вне них.
	treeLeft, treeRight int
	hasTree             bool
}

// New создаёт систему салютов.
func New(w, h int) *System {
	s := &System{rng: rand.New(rand.NewSource(7))}
	s.Resize(w, h)
	s.spawnIn = 0.35
	return s
}

// Resize подстраивает систему под размер экрана.
func (s *System) Resize(w, h int) {
	s.W, s.H = max(w, 1), max(h, 1)
}

// SetTreeBounds задаёт горизонтальные границы ёлки (включительно).
// Ракеты будут запускаться только левее или правее, чтобы залпы не
// появлялись на самой ёлке.
func (s *System) SetTreeBounds(left, right int) {
	s.treeLeft, s.treeRight, s.hasTree = left, right, true
}

// Count возвращает число ракет и частиц.
func (s *System) Count() int { return len(s.rockets) + len(s.particles) }

// Particles возвращает число частиц в залпах.
func (s *System) Particles() int { return len(s.particles) }

// Update сдвигает салют на dt секунд: запускает новые ракеты, двигает их,
// взрывает по достижении цели и обновляет частицы.
func (s *System) Update(dt float64) {
	if dt <= 0 {
		return
	}

	s.spawnIn -= dt
	if s.spawnIn <= 0 {
		s.spawn()
		s.spawnIn = 0.45 + s.rng.Float64()*0.75
	}

	rockets := s.rockets[:0]
	for _, r := range s.rockets {
		r.y += r.vy * dt
		if r.y <= r.targetY {
			s.explode(r)
			continue
		}
		rockets = append(rockets, r)
	}
	s.rockets = rockets

	particles := s.particles[:0]
	for _, p := range s.particles {
		p.age += dt
		if p.age >= p.life {
			continue
		}
		p.x += p.vx * dt
		p.y += p.vy * dt
		p.vy += gravity * dt
		f := math.Exp(-drag * dt)
		p.vx *= f
		p.vy *= f
		particles = append(particles, p)
	}
	s.particles = particles
}

// pickX выбирает колонну для запуска ракеты: только в свободных полосах
// слева или справа от ёлки (с отступом от экрана и от ветвей).
func (s *System) pickX() (float64, bool) {
	if !s.hasTree {
		if s.W < 6 {
			return 0, false
		}
		return 2 + s.rng.Float64()*float64(s.W-4), true
	}

	const edgeMargin = 2 // отступ от края экрана
	const treeMargin = 3 // отступ от ветвей ёлки
	l0, l1 := edgeMargin, s.treeLeft-treeMargin-1
	r0, r1 := s.treeRight+treeMargin+1, s.W-1-edgeMargin
	lw, rw := l1-l0+1, r1-r0+1
	if lw < 4 {
		lw = 0
	}
	if rw < 4 {
		rw = 0
	}
	if lw == 0 && rw == 0 {
		return 0, false
	}
	if lw > 0 && (rw == 0 || s.rng.Intn(lw+rw) < lw) {
		return float64(l0) + s.rng.Float64()*float64(lw-1), true
	}
	return float64(r0) + s.rng.Float64()*float64(rw-1), true
}

func (s *System) spawn() {
	if s.W < 6 || s.H < 6 {
		return
	}
	x, ok := s.pickX()
	if !ok {
		return
	}
	startY := float64(s.H) - 4
	targetY := 1 + s.rng.Float64()*float64(max(s.H/2-1, 1))
	if targetY >= startY-1 {
		targetY = math.Max(1, startY/2)
	}
	dur := 0.45 + s.rng.Float64()*0.35
	s.rockets = append(s.rockets, rocket{
		x:       x,
		y:       startY,
		vy:      (targetY - startY) / dur,
		targetY: targetY,
		color:   palette[s.rng.Intn(len(palette))],
	})
}

func (s *System) explode(r rocket) {
	n := 22 + s.rng.Intn(18)
	color2 := palette[s.rng.Intn(len(palette))]
	for i := 0; i < n; i++ {
		angle := 2*math.Pi*float64(i)/float64(n) + s.rng.Float64()*0.35
		speed := 5 + s.rng.Float64()*8.5
		life := 0.75 + s.rng.Float64()*0.65
		col := r.color
		if i%2 == 0 && s.rng.Float64() < 0.4 {
			col = color2
		}
		s.particles = append(s.particles, particle{
			x:     r.x,
			y:     r.y,
			vx:    math.Cos(angle) * speed * aspect,
			vy:    math.Sin(angle) * speed,
			life:  life,
			color: col,
		})
	}
}

// Draw рисует ракеты с хвостами и частицы залпов. Координаты за пределами
// экрана пропускаются.
func (s *System) Draw(draw func(x, y int, r rune, sgr string)) {
	put := func(x, y int, r rune, sgr string) {
		if x < 0 || y < 0 || x >= s.W || y >= s.H {
			return
		}
		draw(x, y, r, sgr)
	}
	for _, r := range s.rockets {
		x := int(math.Round(r.x))
		y := int(math.Round(r.y))
		put(x, y, '|', canvas.FgBold(r.color))
		for k := 1; k <= 2; k++ {
			put(x, y+k, '.', canvas.Fg(r.color))
		}
	}
	for _, p := range s.particles {
		frac := p.age / p.life
		var ch rune
		var sgr string
		switch {
		case frac < 0.3:
			ch, sgr = '✦', canvas.FgBold(p.color)
		case frac < 0.6:
			ch, sgr = '*', canvas.FgBold(p.color)
		case frac < 0.85:
			ch, sgr = '+', canvas.Fg(p.color)
		default:
			ch, sgr = '.', canvas.Fg(244)
		}
		put(int(math.Round(p.x)), int(math.Round(p.y)), ch, sgr)
	}
}
