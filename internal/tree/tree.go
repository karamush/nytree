// Package tree генерирует геометрию новогодней ёлки: зелень, гирлянду,
// игрушки, ствол и звезду.
package tree

import (
	"math/rand"

	"github.com/karamush/nytree/internal/config"
)

// Kind — тип ячейки ёлки.
type Kind uint8

const (
	KindEdge Kind = iota
	KindFill
	KindLight
	KindOrnament
	KindTrunk
	KindStar
)

// Cell — одна ячейка ёлки.
type Cell struct {
	Kind  Kind
	Row   int // строка листвы (для градиента)
	Phase int // фаза мерцания
	R     rune
}

// Tree — сгенерированная ёлка. Все строки имеют ширину W.
type Tree struct {
	H       int
	W       int
	Foliage [][]Cell
	Trunk   [][]Cell
	Star    Cell
	StarCol int
}

// Generate строит ёлку заданной высоты по настройкам.
func Generate(cfg config.Config) *Tree {
	h := cfg.Height
	w := 2*h + 1
	rng := rand.New(rand.NewSource(1))
	orn := cfg.OrnamentRunes()

	t := &Tree{H: h, W: w, StarCol: h, Star: Cell{Kind: KindStar, Phase: rng.Intn(8), R: '*'}}
	t.Foliage = make([][]Cell, h)

	for r := 0; r < h; r++ {
		half := r + 1
		left := h - half
		right := h + half
		row := make([]Cell, w)
		for c := left; c <= right; c++ {
			cell := Cell{Kind: KindFill, Row: r, R: '^'}
			switch {
			case c == left:
				cell = Cell{Kind: KindEdge, Row: r, R: '/'}
			case c == right:
				cell = Cell{Kind: KindEdge, Row: r, R: '\\'}
			default:
				roll := rng.Float64()
				if cfg.Lights && roll < 0.10 {
					cell = Cell{Kind: KindLight, Row: r, Phase: rng.Intn(8), R: '•'}
				} else if cfg.Ornaments && r > 0 && roll < 0.17 {
					cell = Cell{Kind: KindOrnament, Row: r, Phase: rng.Intn(8), R: orn[rng.Intn(len(orn))]}
				}
			}
			row[c] = cell
		}
		t.Foliage[r] = row
	}

	trunkRows := 1
	if h >= 6 {
		trunkRows = 2
	}
	t.Trunk = make([][]Cell, trunkRows)
	for i := range t.Trunk {
		row := make([]Cell, w)
		for c := h - 1; c <= h+1; c++ {
			row[c] = Cell{Kind: KindTrunk, R: '#'}
		}
		t.Trunk[i] = row
	}
	return t
}
