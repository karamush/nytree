// Package config описывает настройки ёлки, задаваемые флагами запуска.
package config

import (
	"flag"
	"fmt"
	"time"
)

// Config — все параметры запуска.
type Config struct {
	Text          string
	Speed         time.Duration
	Snow          int
	Lights        bool
	Ornaments     bool
	OrnamentChars string
	Star          bool
	Height        int
	Blink         int
	NoSleepLock   bool
	Countdown     bool
	Fireworks     bool
	ShowVersion   bool
}

// Default возвращает настройки по умолчанию.
func Default() Config {
	return Config{
		Text:          "С Новым годом!",
		Speed:         100 * time.Millisecond,
		Snow:          64,
		Lights:        true,
		Ornaments:     true,
		OrnamentChars: "o@*",
		Star:          true,
		Height:        0, // 0 — автоматически, на всю высоту окна
		Blink:         2, // в два раза реже частоты кадра
		NoSleepLock:   false,
		Countdown:     false,
	}
}

// Parse разбирает аргументы командной строки. Возвращает конфиг и признак
// запроса справки (flag.ErrHelp).
func Parse(args []string) (Config, error) {
	cfg := Default()
	fs := flag.NewFlagSet("newyear-tree", flag.ContinueOnError)
	fs.StringVar(&cfg.Text, "text", cfg.Text, "текст под ёлкой")
	fs.DurationVar(&cfg.Speed, "speed", cfg.Speed, "интервал кадра (например 100ms, 50ms, 1s)")
	fs.IntVar(&cfg.Snow, "snow", cfg.Snow, "плотность снега (частиц на экран 80×24, 0 — выключить)")
	fs.BoolVar(&cfg.Lights, "lights", cfg.Lights, "включить гирлянду")
	fs.BoolVar(&cfg.Ornaments, "ornaments", cfg.Ornaments, "включить игрушки")
	fs.StringVar(&cfg.OrnamentChars, "ornament-chars", cfg.OrnamentChars, "символы игрушек")
	fs.BoolVar(&cfg.Star, "star", cfg.Star, "звезда на макушке")
	fs.IntVar(&cfg.Blink, "blink", cfg.Blink, "период мигания игрушек и гирлянды в кадрах (2 — в два раза реже частоты кадра)")
	fs.IntVar(&cfg.Height, "height", cfg.Height, "высота ёлки в строках (0 — на всю высоту окна)")
	fs.BoolVar(&cfg.NoSleepLock, "no-sleep-lock", cfg.NoSleepLock, "не блокировать засыпание экрана")
	fs.BoolVar(&cfg.Countdown, "countdown", cfg.Countdown, "показывать обратный отсчёт до Нового года отдельной строкой под текстом")
	fs.BoolVar(&cfg.Fireworks, "fireworks", cfg.Fireworks, "включить салюты (без флага запускаются автоматически в Новый год)")
	fs.BoolVar(&cfg.ShowVersion, "version", false, "показать версию и выйти")

	if err := fs.Parse(args); err != nil {
		return cfg, err
	}

	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Validate проверяет и нормализует значения.
func (c *Config) Validate() error {
	if c.Speed < 10*time.Millisecond {
		return fmt.Errorf("speed слишком маленький: %v (минимум 10ms)", c.Speed)
	}
	if c.Height < 0 {
		return fmt.Errorf("height не может быть отрицательной: %d (0 — на всю высоту окна)", c.Height)
	}
	if c.Height > 0 && c.Height < 3 {
		return fmt.Errorf("height слишком маленькая: %d (минимум 3 или 0 — авто)", c.Height)
	}
	if c.Snow < 0 {
		return fmt.Errorf("snow не может быть отрицательным: %d", c.Snow)
	}
	if c.Blink < 1 {
		return fmt.Errorf("blink должен быть не меньше 1 кадра: %d", c.Blink)
	}
	if c.Ornaments && c.OrnamentChars == "" {
		return fmt.Errorf("ornament-chars пуст, а игрушки включены")
	}
	return nil
}

// OrnamentRunes возвращает уникальные символы игрушек.
func (c Config) OrnamentRunes() []rune {
	seen := make(map[rune]bool)
	var out []rune
	for _, r := range c.OrnamentChars {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		out = []rune{'o'}
	}
	return out
}
