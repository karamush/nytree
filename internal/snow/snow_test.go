package snow

import "testing"

// Включение снега после выключения должно создавать живые снежинки
// с ненулевой скоростью и позициями по всей ширине.
func TestResizeReenableCreatesLiveFlakes(t *testing.T) {
	s := New(80, 24, 80)
	s.Resize(80, 24, 0)
	if s.Count() != 0 {
		t.Fatalf("после выключения частиц %d, ожидалось 0", s.Count())
	}
	s.Resize(200, 50, 60)
	if s.Count() != 60 {
		t.Fatalf("после включения частиц %d, ожидалось 60", s.Count())
	}
	maxX := 0.0
	for i, p := range s.P {
		if p.Speed <= 0 {
			t.Fatalf("частица %d имеет нулевую скорость: %+v", i, p)
		}
		if p.X > maxX {
			maxX = p.X
		}
	}
	if maxX <= 80 {
		t.Errorf("частицы не растянулись на всю ширину: maxX=%.1f", maxX)
	}
}

// При расширении окна существующие частицы пропорционально занимают всю ширину.
func TestResizeScalesToFullWidth(t *testing.T) {
	s := New(80, 24, 100)
	s.Resize(240, 72, 100)
	maxX := 0.0
	for _, p := range s.P {
		if p.X > maxX {
			maxX = p.X
		}
	}
	if maxX <= 80 {
		t.Errorf("снег остался в старой ширине: maxX=%.1f", maxX)
	}
	for i, p := range s.P {
		if p.X < 0 || p.X >= 240 || p.Y < 0 || p.Y >= 72 {
			t.Errorf("частица %d вне экрана: %+v", i, p)
		}
	}
}
