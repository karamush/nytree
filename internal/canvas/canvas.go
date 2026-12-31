// Package canvas — простой буфер ячеек для отрисовки TUI-кадров.
package canvas

import (
	"strconv"
	"strings"
)

// Cell — один символ кадра с ANSI-стилем (пустая строка — без стиля).
type Cell struct {
	R   rune
	SGR string
}

// Canvas — двумерный буфер ячеек.
type Canvas struct {
	W, H  int
	Cells []Cell
}

// New создаёт пустой холст.
func New(w, h int) *Canvas {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	c := &Canvas{W: w, H: h, Cells: make([]Cell, w*h)}
	c.Clear()
	return c
}

// Resize пересоздаёт холст другого размера.
func (c *Canvas) Resize(w, h int) {
	nc := New(w, h)
	*c = *nc
}

// Clear заполняет холст пробелами.
func (c *Canvas) Clear() {
	for i := range c.Cells {
		c.Cells[i] = Cell{R: ' '}
	}
}

// Set рисует символ в точке (x, y), если она в пределах холста.
func (c *Canvas) Set(x, y int, r rune, sgr string) {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return
	}
	c.Cells[y*c.W+x] = Cell{R: r, SGR: sgr}
}

// String рендерит холст в строку с ANSI-последовательностями.
func (c *Canvas) String() string {
	var b strings.Builder
	b.Grow(c.W * c.H * 2)
	const reset = "\x1b[0m"
	for y := 0; y < c.H; y++ {
		cur := ""
		for x := 0; x < c.W; x++ {
			cell := c.Cells[y*c.W+x]
			if cell.SGR != cur {
				if cur != "" {
					b.WriteString(reset)
				}
				if cell.SGR != "" {
					b.WriteString(cell.SGR)
				}
				cur = cell.SGR
			}
			r := cell.R
			if r == 0 {
				r = ' '
			}
			b.WriteRune(r)
		}
		if cur != "" {
			b.WriteString(reset)
		}
		if y < c.H-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// Fg возвращает SGR-код цвета переднего плана из палитры 256 цветов.
func Fg(color int) string {
	return "\x1b[38;5;" + strconv.Itoa(color) + "m"
}

// FgBold возвращает жирный SGR-код цвета переднего плана.
func FgBold(color int) string {
	return "\x1b[1;38;5;" + strconv.Itoa(color) + "m"
}
