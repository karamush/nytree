// Package sleeplock не даёт экрану засыпать, пока ёлка запущена.
//
// Основной способ — дочерний процесс `systemd-inhibit`, который держит
// блокировку idle/sleep, пока жив наш процесс (tail --pid следит за нами).
// Если systemd-inhibit недоступен, пробуем X11-фолбэк через `xset`.
// На Windows блокировка не поддерживается — Acquire просто ничего не делает.
package sleeplock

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
