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

func TestCountdownMode(t *testing.T) {
	cfg := config.Default()
	cfg.Countdown = true
	m := New(cfg)
	v := stripANSI(m.View())
	if !strings.Contains(v, "До Нового года") && !strings.Contains(v, "С Новым годом") {
		t.Errorf("нет отсчёта в кадре:\n%s", v)
	}
}
