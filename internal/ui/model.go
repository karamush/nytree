// Package ui — модель Bubble Tea для анимированной новогодней ёлки.
package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/karamush/nytree/internal/canvas"
	"github.com/karamush/nytree/internal/config"
	"github.com/karamush/nytree/internal/fireworks"
	"github.com/karamush/nytree/internal/snow"
	"github.com/karamush/nytree/internal/tree"
)

const (
	defaultW = 80
	defaultH = 24

	// Сколько строк нужно кроме самой ёлки: пустая строка, текст, подсказка.
	// В режиме обратного отсчёта добавляется ещё одна строка под отсчёт.
	baseExtraRows = 3
)

var (
	fillPalette      = []int{46, 40, 34, 28}
	edgePalette      = []int{40, 34, 28, 22}
	lightPalette     = []int{196, 226, 46, 51, 201, 208, 93}
	ornPalette       = []int{196, 201, 51, 226, 208, 93, 231}
	starChars        = []rune{'*', '+', '★', '✦'}
	starPalette      = []int{226, 220, 214, 231}
	textPalette      = []int{226, 214, 208, 196, 201, 51, 46}
	countdownPalette = []int{51, 45, 123, 231}
)

type tickMsg struct{}

// Model — состояние приложения.
type Model struct {
	cfg config.Config

	width, height int
	frame         int
	paused        bool
	snowOn        bool

	tree      *tree.Tree
	snow      *snow.System
	fireworks *fireworks.System
	canvas    *canvas.Canvas
}

// New создаёт модель с настройками по умолчанию.
func New(cfg config.Config) *Model {
	m := &Model{
		cfg:    cfg,
		width:  defaultW,
		height: defaultH,
		snowOn: true,
	}
	m.snow = snow.New(m.width, m.height, m.snowCount())
	m.fireworks = fireworks.New(m.width, m.height)
	m.relayout()
	return m
}

// Init запускает тик анимации и задаёт заголовок окна терминала.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.tick(), tea.SetWindowTitle(m.cfg.Title))
}

func (m *Model) tick() tea.Cmd {
	return tea.Tick(m.cfg.Speed, func(time.Time) tea.Msg {
		return tickMsg{}
	})
}

// snowCount пересчитывает число частиц под площадь окна: cfg.Snow задаёт
// плотность на эталонный экран 80×24, поэтому снег покрывает всю ширину и
// высоту любого терминала.
func (m *Model) snowCount() int {
	if !m.snowOn || m.cfg.Snow <= 0 {
		return 0
	}
	const baseArea = 80 * 24
	n := int(math.Round(float64(m.cfg.Snow) * float64(m.width*m.height) / float64(baseArea)))
	if n < 1 {
		n = 1
	}
	return n
}

func trunkRows(h int) int {
	if h >= 6 {
		return 2
	}
	return 1
}

// extraRows — число строк под ёлкой (пустая строка, текст, отсчёт, подсказка).
func (m *Model) extraRows() int {
	if m.cfg.Countdown {
		return baseExtraRows + 1
	}
	return baseExtraRows
}

// blinkStep — номер шага мигания: игрушки и гирлянда обновляются раз в
// cfg.Blink кадров, а не каждый кадр.
func (m *Model) blinkStep() int {
	return m.frame / max(m.cfg.Blink, 1)
}

// fits сообщает, помещается ли ёлка высоты h в текущее окно.
func (m *Model) fits(h int) bool {
	return 1+h+trunkRows(h)+m.extraRows() <= m.height && 2*h+1 <= m.width
}

// fitHeight подбирает высоту ёлки. При cfg.Height == 0 берётся максимальная
// высота, помещающаяся в окно; явно заданная высота ограничивается окном.
func (m *Model) fitHeight() int {
	if m.cfg.Height > 0 {
		h := m.cfg.Height
		for h > 3 && !m.fits(h) {
			h--
		}
		return h
	}
	cand := min((m.width-1)/2, m.height-m.extraRows()-2)
	if cand < 3 {
		return 3
	}
	for cand > 3 && !m.fits(cand) {
		cand--
	}
	return cand
}

// relayout пересоздаёт ёлку и холст под текущий размер терминала.
func (m *Model) relayout() {
	if m.width < 1 {
		m.width = 1
	}
	if m.height < 1 {
		m.height = 1
	}
	cfg := m.cfg
	cfg.Height = m.fitHeight()
	m.tree = tree.Generate(cfg)
	if m.canvas == nil || m.canvas.W != m.width || m.canvas.H != m.height {
		m.canvas = canvas.New(m.width, m.height)
	}
	if m.snow != nil {
		m.snow.Resize(m.width, m.height, m.snowCount())
	}
	if m.fireworks != nil {
		m.fireworks.Resize(m.width, m.height)
		treeX := (m.width - m.tree.W) / 2
		m.fireworks.SetTreeBounds(treeX, treeX+m.tree.W-1)
	}
}

// IsNewYear сообщает, что сейчас Новый год (1 января по местному времени).
func IsNewYear(now time.Time) bool {
	return now.Month() == time.January && now.Day() == 1
}

// fireworksActiveAt — салюты включены флагом -fireworks или сами загораются
// в Новый год.
func (m *Model) fireworksActiveAt(now time.Time) bool {
	return m.cfg.Fireworks || IsNewYear(now)
}

// Update обрабатывает сообщения Bubble Tea.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.relayout()
		return m, nil

	case tickMsg:
		if !m.paused {
			m.frame++
			dt := m.cfg.Speed.Seconds()
			m.snow.Update(dt)
			if m.fireworksActiveAt(time.Now()) {
				m.fireworks.Update(dt)
			}
		}
		return m, m.tick()

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		case " ":
			m.paused = !m.paused
		case "s":
			m.snowOn = !m.snowOn
			m.snow.Resize(m.width, m.height, m.snowCount())
		}
	}
	return m, nil
}

// View рисует один кадр.
func (m *Model) View() string {
	c := m.canvas
	c.Clear()

	if m.height < 4 || m.width < 5 {
		return "Терминал слишком маленький для ёлки :("
	}

	t := m.tree
	foliageRows := t.H
	tRows := trunkRows(t.H)
	treeRows := 1 + foliageRows + tRows

	// Раскладка по вертикали: подсказка — в последней строке, над ней текст,
	// ещё выше (если включён) обратный отсчёт, а между текстом и ёлкой —
	// пустая строка.
	hintY := m.height - 1
	textY := m.height - 2
	countdownY := -1
	if m.cfg.Countdown {
		countdownY = m.height - 2
		textY = m.height - 3
	}
	top := textY - 1 - treeRows
	if top < 0 {
		top = 0
	}
	treeX := (m.width - t.W) / 2

	// Салюты рисуются первыми, под ёлкой: даже если частицы залетят в её
	// сторону, они окажутся за ветвями и не появятся на самой ёлке.
	if m.fireworks != nil && m.fireworksActiveAt(time.Now()) {
		m.fireworks.Draw(func(x, y int, r rune, sgr string) {
			c.Set(x, y, r, sgr)
		})
	}

	// Макушка.
	m.drawStar(treeX, top)
	// Листва.
	for r := 0; r < foliageRows; r++ {
		y := top + 1 + r
		for col, cell := range t.Foliage[r] {
			if cell.R == 0 {
				continue
			}
			m.drawTreeCell(treeX, y, col, r, cell, foliageRows)
		}
	}
	// Ствол.
	for i, row := range t.Trunk {
		y := top + 1 + foliageRows + i
		for col, cell := range row {
			if cell.R != 0 {
				c.Set(treeX+col, y, cell.R, canvas.Fg(94))
			}
		}
	}

	// Снег поверх ёлки, но под текстом, чтобы подпись всегда читалась.
	if m.snow != nil && m.snow.Count() > 0 {
		m.snow.Draw(func(x, y int, r rune, sgr string) {
			c.Set(x, y, r, sgr)
		})
	}

	// Текст под ёлкой, а под ним — обратный отсчёт (если включён).
	m.drawCentered(m.cfg.Text, textY, canvas.FgBold(textPalette[(m.frame/10)%len(textPalette)]))
	if countdownY >= 0 {
		cd := CountdownText(time.Now())
		sgr := canvas.FgBold(countdownPalette[(m.frame/10)%len(countdownPalette)])
		m.drawCentered(cd, countdownY, sgr)
	}

	// Подсказка внизу.
	hint := "q — выход · пробел — пауза · s — снег"
	if m.paused {
		hint = "⏸ ПАУЗА · " + hint
	}
	m.drawCentered(hint, hintY, canvas.Fg(240))

	return c.String()
}

func (m *Model) drawStar(x, y int) {
	st := m.tree.Star
	if st.R == 0 {
		return
	}
	step := m.blinkStep()
	ch := starChars[(step/4+st.Phase)%len(starChars)]
	sgr := canvas.FgBold(starPalette[(step/3)%len(starPalette)])
	m.canvas.Set(x+m.tree.StarCol, y, ch, sgr)
}

func (m *Model) drawTreeCell(x, y, col, row int, cell tree.Cell, rows int) {
	var r rune
	var sgr string
	switch cell.Kind {
	case tree.KindEdge:
		r = cell.R
		sgr = canvas.Fg(edgePalette[gradIdx(row, rows, len(edgePalette))])
	case tree.KindFill:
		r = cell.R
		sgr = canvas.Fg(fillPalette[gradIdx(row, rows, len(fillPalette))])
	case tree.KindLight:
		r = cell.R
		step := m.blinkStep()
		lit := (step/2+cell.Phase)%3 != 0
		if lit {
			sgr = canvas.FgBold(lightPalette[(step/6+cell.Phase)%len(lightPalette)])
		} else {
			sgr = canvas.Fg(238)
		}
	case tree.KindOrnament:
		r = cell.R
		step := m.blinkStep()
		sgr = canvas.FgBold(ornPalette[(step/8+cell.Phase)%len(ornPalette)])
	case tree.KindTrunk:
		r = cell.R
		sgr = canvas.Fg(94)
	}
	if r != 0 {
		m.canvas.Set(x+col, y, r, sgr)
	}
}

func gradIdx(row, rows, n int) int {
	if rows <= 1 {
		return 0
	}
	idx := row * n / rows
	if idx >= n {
		idx = n - 1
	}
	return idx
}

func (m *Model) drawCentered(s string, y int, sgr string) {
	runes := []rune(s)
	if len(runes) > m.width {
		runes = runes[:m.width]
	}
	x := (m.width - len(runes)) / 2
	if x < 0 {
		x = 0
	}
	for i, r := range runes {
		m.canvas.Set(x+i, y, r, sgr)
	}
}

// CountdownText возвращает строку обратного отсчёта до ближайшего Нового года.
func CountdownText(now time.Time) string {
	loc := now.Location()
	target := time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, loc)
	if !now.Before(target) {
		target = time.Date(now.Year()+1, time.January, 1, 0, 0, 0, 0, loc)
	}
	d := target.Sub(now)
	if d <= 0 {
		return "С Новым годом!"
	}
	secs := int64(d / time.Second)
	days := secs / 86400
	hh := (secs % 86400) / 3600
	mm := (secs % 3600) / 60
	ss := secs % 60
	dayWord := "дней"
	switch {
	case days%10 == 1 && days%100 != 11:
		dayWord = "день"
	case days%10 >= 2 && days%10 <= 4 && (days%100 < 12 || days%100 > 14):
		dayWord = "дня"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "До Нового года: %d %s %02d:%02d:%02d", days, dayWord, hh, mm, ss)
	return b.String()
}
