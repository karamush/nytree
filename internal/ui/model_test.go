package ui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/karamush/nytree/internal/config"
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

// В режиме -countdown текст и отсчёт показываются вместе, а ёлка становится
// на строку ниже, чтобы всё поместилось.
func TestCountdownShownWithText(t *testing.T) {
	plainCfg := config.Default()
	plainCfg.Countdown = false
	plain := New(plainCfg)
	plain.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	cfg := config.Default()
	cfg.Countdown = true
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	v := stripANSI(m.View())
	if !strings.Contains(v, cfg.Text) {
		t.Errorf("в кадре нет текста вместе с отсчётом:\n%s", v)
	}
	if !strings.Contains(v, "До Нового года") && !strings.Contains(v, "С Новым годом") {
		t.Errorf("нет отсчёта в кадре:\n%s", v)
	}
	if m.tree.H != plain.tree.H-1 {
		t.Errorf("высота ёлки с отсчётом = %d, без отсчёта = %d, ожидалось на 1 меньше", m.tree.H, plain.tree.H)
	}
	if lines := strings.Split(v, "\n"); len(lines) != 30 {
		t.Errorf("ожидалось 30 строк, получилось %d", len(lines))
	}
}

// Мигание игрушек и гирлянды по умолчанию обновляется раз в 2 кадра.
func TestBlinkCadence(t *testing.T) {
	cfg := config.Default()
	cfg.Countdown = false
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	viewAt := func(frame int) string {
		m.frame = frame
		return m.View()
	}
	v0, v1, v2, v3, v4 := viewAt(0), viewAt(1), viewAt(2), viewAt(3), viewAt(4)
	for i, v := range []string{v1, v2, v3} {
		if v != v0 {
			t.Errorf("кадр %d отличается от кадра 0, хотя при blink=2 гирлянда должна меняться раз в 4 кадра", i+1)
		}
	}
	if v0 == v4 {
		t.Error("на 4-м кадре картинка не изменилась, хотя при blink=2 гирлянда должна мигнуть")
	}

	// С blink=1 мигание вдвое чаще: гирлянда меняется каждые 2 кадра.
	cfg1 := config.Default()
	cfg1.Countdown = false
	cfg1.Blink = 1
	m1 := New(cfg1)
	m1.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m1.frame = 0
	a := m1.View()
	m1.frame = 1
	b := m1.View()
	m1.frame = 2
	c := m1.View()
	if a != b {
		t.Error("при blink=1 картинка изменилась на нечётном кадре")
	}
	if b == c {
		t.Error("при blink=1 гирлянда не мигнула на втором кадре")
	}
}

// Салюты включаются флагом -fireworks, а без флага — автоматически в Новый год.
func TestFireworksActivation(t *testing.T) {
	loc := time.Local
	cases := []struct {
		now  time.Time
		want bool
	}{
		{time.Date(2026, 12, 31, 23, 59, 59, 0, loc), false},
		{time.Date(2027, 1, 1, 0, 0, 0, 0, loc), true},
		{time.Date(2027, 1, 1, 23, 59, 59, 0, loc), true},
		{time.Date(2027, 1, 2, 0, 0, 0, 0, loc), false},
		{time.Date(2026, 7, 1, 12, 0, 0, 0, loc), false},
	}
	for _, tc := range cases {
		if got := IsNewYear(tc.now); got != tc.want {
			t.Errorf("IsNewYear(%v) = %v, ожидалось %v", tc.now, got, tc.want)
		}
	}

	cfg := config.Default()
	m := New(cfg)
	if m.fireworksActiveAt(time.Date(2026, 12, 31, 23, 59, 59, 0, loc)) {
		t.Error("без флага салюты не должны идти до Нового года")
	}
	if !m.fireworksActiveAt(time.Date(2027, 1, 1, 0, 0, 0, 0, loc)) {
		t.Error("без флага салюты должны включаться автоматически в Новый год")
	}

	cfg.Fireworks = true
	mf := New(cfg)
	if !mf.fireworksActiveAt(time.Date(2026, 7, 1, 12, 0, 0, 0, loc)) {
		t.Error("с флагом -fireworks салюты должны идти в любое время")
	}
}

// С флагом -fireworks ракеты взлетают и взрываются в залпы.
func TestFireworksAnimateWithFlag(t *testing.T) {
	cfg := config.Default()
	cfg.Fireworks = true
	cfg.Countdown = false
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	sawParticles := false
	for i := 0; i < 80; i++ {
		m.Update(tickMsg{})
		if m.fireworks.Particles() > 0 {
			sawParticles = true
		}
	}
	if !sawParticles {
		t.Fatal("салюты не дали залпов за 8 секунд")
	}
}

// Плотность снега по умолчанию уменьшена на 20% (64 частицы на 80×24).
func TestDefaultSnowDensity(t *testing.T) {
	cfg := config.Default()
	if cfg.Snow != 64 {
		t.Fatalf("snow по умолчанию = %d, ожидалось 64", cfg.Snow)
	}
	if cfg.Blink != 2 {
		t.Fatalf("blink по умолчанию = %d, ожидалось 2", cfg.Blink)
	}
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := m.snow.Count(); got != 64 {
		t.Errorf("частиц снега на 80×24 = %d, ожидалось 64", got)
	}
}
