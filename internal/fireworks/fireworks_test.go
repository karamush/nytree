package fireworks

import "testing"

// Ракета должна взлететь, взорваться частицами и со временем всё должно погаснуть.
func TestRocketsExplodeAndFade(t *testing.T) {
	s := New(80, 24)
	s.spawn()

	exploded := false
	for i := 0; i < 200; i++ {
		s.Update(0.02)
		if s.Particles() > 0 {
			exploded = true
			break
		}
	}
	if !exploded {
		t.Fatal("ракета не взорвалась")
	}

	// Больше не запускаем ракеты и ждём, пока залпы догорят.
	s.spawnIn = 1e9
	for i := 0; i < 600 && s.Count() > 0; i++ {
		s.Update(0.05)
	}
	if s.Count() != 0 {
		t.Fatalf("салют не погас: осталось %d объектов", s.Count())
	}
}

// Draw не должен отдавать координаты за пределами экрана.
func TestDrawInBounds(t *testing.T) {
	const w, h = 60, 20
	s := New(w, h)
	s.spawn()
	drawn := 0
	for i := 0; i < 120; i++ {
		s.Update(0.03)
		s.Draw(func(x, y int, r rune, sgr string) {
			drawn++
			if x < 0 || x >= w || y < 0 || y >= h {
				t.Errorf("координаты вне экрана: (%d, %d)", x, y)
			}
		})
	}
	if drawn == 0 {
		t.Error("салют ничего не нарисовал")
	}
}

// Ракеты должны стартовать только слева или справа от ёлки, не на ней.
func TestSpawnAvoidsTree(t *testing.T) {
	s := New(80, 24)
	s.SetTreeBounds(21, 59)
	for i := 0; i < 100; i++ {
		s.spawn()
	}
	if len(s.rockets) < 50 {
		t.Fatalf("слишком мало ракет запустилось: %d", len(s.rockets))
	}
	for _, r := range s.rockets {
		if r.x >= 21 && r.x <= 59 {
			t.Errorf("ракета стартует на ёлке: x=%.1f", r.x)
		}
		if r.x < 0 || r.x >= 80 {
			t.Errorf("ракета стартует за экраном: x=%.1f", r.x)
		}
	}
}

// Если ёлка занимает всю ширину, салюты не запускаются.
func TestNoRoomAroundTree(t *testing.T) {
	s := New(40, 20)
	s.SetTreeBounds(0, 39)
	for i := 0; i < 50; i++ {
		s.Update(0.05)
	}
	if s.Count() != 0 {
		t.Errorf("без места по бокам ёлки салюты не должны запускаться: %d объектов", s.Count())
	}
}

// На очень маленьком экране салюты не должны паниковать.
func TestSmallScreen(t *testing.T) {
	s := New(4, 4)
	for i := 0; i < 50; i++ {
		s.Update(0.05)
		s.Draw(func(int, int, rune, string) {})
	}
	if s.Count() != 0 {
		t.Errorf("на маленьком экране что-то запустилось: %d объектов", s.Count())
	}
}
