// Package sleeplock не даёт экрану засыпать, пока ёлка запущена.
//
// Основной способ — дочерний процесс `systemd-inhibit`, который держит
// блокировку idle/sleep, пока жив наш процесс (tail --pid следит за нами).
// Если systemd-inhibit недоступен, пробуем X11-фолбэк через `xset`.
package sleeplock

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
)

// Acquire включает блокировку засыпания, если enabled. Возвращает функцию
// освобождения (безопасно вызывать несколько раз).
func Acquire(enabled bool) func() {
	noop := func() {}
	if !enabled {
		return noop
	}

	if release, ok := acquireSystemd(); ok {
		return release
	}
	if release, ok := acquireXset(); ok {
		return release
	}
	return noop
}

func acquireSystemd() (func(), bool) {
	path, err := exec.LookPath("systemd-inhibit")
	if err != nil {
		return nil, false
	}
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" && os.Getenv("XDG_RUNTIME_DIR") == "" {
		// Нет сессии logind — вряд ли сработает.
		return nil, false
	}

	waiter := []string{"sleep", "infinity"}
	if _, err := exec.LookPath("tail"); err == nil {
		waiter = []string{"tail", "--pid", fmt.Sprint(os.Getpid()), "-f", "/dev/null"}
	}

	args := append([]string{
		"--what=idle:sleep",
		"--who=newyear-tree",
		"--why=Новогодняя ёлка на экране",
		"--mode=block",
	}, waiter...)

	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	// Отдельная группа процессов, чтобы при выходе прибить и обёртку, и tail.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, false
	}

	var once sync.Once
	release := func() {
		once.Do(func() {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			_ = cmd.Wait()
		})
	}
	return release, true
}

func acquireXset() (func(), bool) {
	if os.Getenv("DISPLAY") == "" {
		return nil, false
	}
	path, err := exec.LookPath("xset")
	if err != nil {
		return nil, false
	}
	run := func(args ...string) error {
		c := exec.Command(path, args...)
		c.Stdin, c.Stdout, c.Stderr = nil, nil, nil
		return c.Run()
	}
	if err := run("s", "off"); err != nil {
		return nil, false
	}
	_ = run("-dpms")

	var once sync.Once
	release := func() {
		once.Do(func() {
			_ = run("s", "on")
			_ = run("+dpms")
		})
	}
	return release, true
}
