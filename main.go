// newyear-tree — анимированная новогодняя ёлка в терминале.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/karamush/nytree/internal/config"
	"github.com/karamush/nytree/internal/sleeplock"
	"github.com/karamush/nytree/internal/ui"
)

// Заполняются при сборке через -ldflags "-X main.version=...".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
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
	if cfg.ShowVersion {
		fmt.Printf("newyear-tree %s (commit %s, built %s)\n", version, commit, date)
		return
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
