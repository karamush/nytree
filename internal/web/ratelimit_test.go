package web

import (
	"testing"
	"time"
)

func TestLimiterSlidingWindow(t *testing.T) {
	l := NewLimiter(2, time.Minute)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	if ok, _ := l.Allow(); !ok {
		t.Fatal("первое сообщение должно проходить")
	}
	now = now.Add(10 * time.Second)
	if ok, _ := l.Allow(); !ok {
		t.Fatal("второе сообщение должно проходить")
	}

	ok, retry := l.Allow()
	if ok {
		t.Fatal("третье сообщение в минуту должно блокироваться")
	}
	if retry != 50*time.Second {
		t.Errorf("ожидалось ждать 50s, получили %v", retry)
	}

	now = now.Add(30 * time.Second)
	if ok, retry := l.Allow(); ok || retry != 20*time.Second {
		t.Errorf("через 40s всё ещё блок: ok=%v retry=%v", ok, retry)
	}

	// Первое сообщение вышло из окна (прошло 61s с него) — снова можно.
	now = now.Add(21 * time.Second)
	if ok, _ := l.Allow(); !ok {
		t.Error("после выхода первого сообщения из окна должно быть можно писать")
	}
}
