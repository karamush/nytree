// newyear-tree — анимированная новогодняя ёлка в терминале.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"newyear-tree/internal/config"
	"newyear-tree/internal/sleeplock"
	"newyear-tree/internal/ui"
)

func main() {
	cfg, err := config.Parse(os.Args[1:])
	if err == flag.ErrHelp {
		os.Exit(0)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(2)
	}

	// Держим экран бодрым, пока ёлка запущена.
	release := sleeplock.Acquire(!cfg.NoSleepLock)
	defer release()

	p := tea.NewProgram(ui.New(cfg), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		release()
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}
