package ui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"newyear-tree/internal/config"
)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

func TestCountdownText(t *testing.T) {
	loc := time.Local
	cases := []struct {
		now  time.Time
		want string
	}{
		{time.Date(2026, 12, 31, 23, 59, 59, 0, loc), "До Нового года: 0 дней 00:00:01"},
		{time.Date(2026, 12, 30, 12, 0, 0, 0, loc), "До Нового года: 1 день 12:00:00"},
		{time.Date(2026, 1, 2, 0, 0, 0, 0, loc), "До Нового года: 364 дня 00:00:00"},
	}
	for _, tc := range cases {
		if got := CountdownText(tc.now); got != tc.want {
			t.Errorf("CountdownText(%v) = %q, want %q", tc.now, got, tc.want)
		}
	}
}

func TestViewContainsTextAndTree(t *testing.T) {
	cfg := config.Default()
	cfg.Text = "С Новым годом!"
	cfg.Countdown = false
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	v := m.View()
	plain := stripANSI(v)
	if !strings.Contains(plain, "С Новым годом!") {
		t.Errorf("в кадре нет текста:\n%s", plain)
	}
	if !strings.Contains(plain, "/") || !strings.Contains(plain, "\\") {
		t.Errorf("в кадре нет ёлки:\n%s", plain)
	}
	lines := strings.Split(plain, "\n")
	if len(lines) != 40 {
		t.Errorf("ожидалось 40 строк, получилось %d", len(lines))
	}
}

func TestFitsSmallTerminal(t *testing.T) {
	cfg := config.Default()
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: 20, Height: 10})
	v := m.View()
	if lines := strings.Split(stripANSI(v), "\n"); len(lines) != 10 {
		t.Errorf("ожидалось 10 строк, получилось %d", len(lines))
	}
}

// По умолчанию ёлка занимает всю доступную высоту окна и растёт при ресайзе.
func TestTreeGrowsWithTerminal(t *testing.T) {
	cfg := config.Default()
	cfg.Height = 0
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	h1 := m.tree.H
	if h1 != 24 { // 30 - 3(подписи) - 1(звезда) - 2(ствол) = 24
		t.Fatalf("высота ёлки при окне 30 строк = %d, ожидалось 24", h1)
	}
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	h2 := m.tree.H
	if h2 <= h1 {
		t.Fatalf("после увеличения окна ёлка не выросла: было %d, стало %d", h1, h2)
	}
	if h2 != 44 { // 50 - 3 - 1 - 2
		t.Fatalf("высота ёлки при окне 50 строк = %d, ожидалось 44", h2)
	}
}

// Клавиша s должна выключать и снова включать снег.
func TestSnowToggle(t *testing.T) {
	cfg := config.Default()
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if m.snow.Count() == 0 {
		t.Fatal("снег не появился при старте")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	if m.snow.Count() != 0 {
		t.Fatalf("снег не выключился: %d частиц", m.snow.Count())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	if m.snow.Count() == 0 {
		t.Fatal("снег не включился обратно")
	}
	// После включения частицы должны быть живыми и разнесёнными по ширине.
	maxX := 0.0
	for _, p := range m.snow.P {
		if p.Speed <= 0 {
			t.Fatal("после включения есть снежинки с нулевой скоростью")
		}
		if p.X > maxX {
			maxX = p.X
		}
	}
	if maxX <= 80 {
		t.Errorf("снег после включения не на всю ширину: maxX=%.1f", maxX)
	}
}

// Плотность снега масштабируется с размером окна.
func TestSnowScalesWithWindow(t *testing.T) {
	cfg := config.Default()
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	small := m.snow.Count()
	m.Update(tea.WindowSizeMsg{Width: 240, Height: 72})
	big := m.snow.Count()
	if big <= small*4 {
		t.Errorf("снег не масштабируется с окном: было %d, стало %d", small, big)
	}
}

func TestCountdownMode(t *testing.T) {
	cfg := config.Default()
	cfg.Countdown = true
	m := New(cfg)
	v := stripANSI(m.View())
	if !strings.Contains(v, "До Нового года") && !strings.Contains(v, "С Новым годом") {
		t.Errorf("нет отсчёта в кадре:\n%s", v)
	}
}
