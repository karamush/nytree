// newyear-tree — анимированная новогодняя ёлка в терминале и в браузере.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/karamush/nytree/internal/config"
	"github.com/karamush/nytree/internal/sleeplock"
	"github.com/karamush/nytree/internal/ui"
	"github.com/karamush/nytree/internal/web"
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

	if cfg.Web {
		if err := runWeb(cfg); err != nil {
			fmt.Fprintln(os.Stderr, "ошибка:", err)
			os.Exit(1)
		}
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

// runWeb запускает веб-режим: HTTP-сервер, WebSocket-чат и лог в stdout.
func runWeb(cfg config.Config) error {
	logger := log.New(os.Stdout, "", log.LstdFlags)
	srv, err := web.New(cfg, logger)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return srv.Run(ctx)
}
