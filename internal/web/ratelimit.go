package web

import "time"

// Limiter — скользящее окно: не больше limit действий за window.
type Limiter struct {
	limit  int
	window time.Duration
	now    func() time.Time
	times  []time.Time
}

// NewLimiter создаёт лимитер на limit действий за window.
func NewLimiter(limit int, window time.Duration) *Limiter {
	return &Limiter{limit: limit, window: window, now: time.Now}
}

// Allow проверяет, можно ли выполнить действие сейчас. Если нельзя —
// возвращает false и сколько ждать до освобождения окна.
func (l *Limiter) Allow() (bool, time.Duration) {
	now := l.now()
	cutoff := now.Add(-l.window)
	i := 0
	for i < len(l.times) && !l.times[i].After(cutoff) {
		i++
	}
	l.times = l.times[i:]

	if len(l.times) >= l.limit {
		retry := l.times[0].Add(l.window).Sub(now)
		if retry < 0 {
			retry = 0
		}
		return false, retry
	}
	l.times = append(l.times, now)
	return true, 0
}
