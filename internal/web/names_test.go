package web

import (
	"math/rand"
	"strings"
	"testing"
)

func TestGenerateName(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	seen := make(map[string]bool)
	for i := 0; i < 200; i++ {
		name := GenerateName(rng)
		parts := strings.Split(name, " ")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			t.Fatalf("имя не по шаблону «прилагательное существительное»: %q", name)
		}
		seen[name] = true
	}
	if len(seen) < 5 {
		t.Errorf("слишком мало разнообразных имён: %d", len(seen))
	}
}
