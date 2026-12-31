package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStorePersistsHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat.jsonl")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	off := 180
	if err := s.Append(Message{TS: t1, Name: "Снежный Кот", Text: "Привет!", TZOffset: &off, TZ: "Europe/Moscow"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(Message{TS: t1.Add(time.Second), Name: "Морозный Кот", Text: "С Новым годом!"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Перезапуск: история должна подгрузиться из файла.
	s2, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	got := s2.Last(10)
	if len(got) != 2 {
		t.Fatalf("загружено %d сообщений, ожидалось 2", len(got))
	}
	if got[0].Name != "Снежный Кот" || got[0].Text != "Привет!" || got[1].Name != "Морозный Кот" {
		t.Errorf("история не совпадает: %+v", got)
	}
	if got[0].TZOffset == nil || *got[0].TZOffset != 180 || got[0].TZ != "Europe/Moscow" {
		t.Errorf("часовой пояс не пережил перезапуск: %+v", got[0])
	}
	if got[1].TZOffset != nil {
		t.Errorf("у сообщения без пояса появился tzOffset: %+v", got[1])
	}
	if last := s2.Last(1); len(last) != 1 || last[0].Text != "С Новым годом!" {
		t.Errorf("Last(1) вернул %+v", last)
	}
}

func TestStoreSkipsBrokenLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.jsonl")
	content := "не json\n" +
		`{"ts":"2027-01-01T00:00:00Z","name":"Яркий Ёж","text":"строка 1"}` + "\n" +
		"\n" +
		`{"ts":"2027-01-01T00:00:01Z","name":"Яркий Ёж","text":"строка 2"}` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.Last(10); len(got) != 2 {
		t.Errorf("загружено %d сообщений, ожидалось 2", len(got))
	}
}

func TestStoreEmptyPathMemoryOnly(t *testing.T) {
	s, err := OpenStore("")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Append(Message{TS: time.Now(), Name: "Кот", Text: "мяу"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Last(10); len(got) != 1 {
		t.Fatalf("в памяти %d сообщений", len(got))
	}
}

func TestDeletePersistsAndRewritesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat.jsonl")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, id := range []string{"a", "b", "c"} {
		if err := s.Append(Message{ID: id, TS: now, Name: "Кот", Text: "сообщение " + id}); err != nil {
			t.Fatal(err)
		}
	}
	removed, found, err := s.Delete("b")
	if err != nil || !found || removed.Text != "сообщение b" {
		t.Fatalf("Delete(b): found=%v err=%v removed=%+v", found, err, removed)
	}
	if _, found, err := s.Delete("b"); err != nil || found {
		t.Errorf("повторное удаление: found=%v err=%v", found, err)
	}
	if got := s.Last(10); len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" {
		t.Errorf("после удаления в памяти: %+v", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// После перезапуска удалённого сообщения быть не должно, а новые дописываются.
	s2, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if got := s2.Last(10); len(got) != 2 || got[0].Text != "сообщение a" || got[1].Text != "сообщение c" {
		t.Fatalf("после перезапуска: %+v", got)
	}
	if err := s2.Append(Message{ID: "d", TS: now, Name: "Кот", Text: "новое"}); err != nil {
		t.Fatal(err)
	}
	if got := s2.Last(10); len(got) != 3 || got[2].ID != "d" {
		t.Errorf("дозапись после удаления не сработала: %+v", got)
	}
}

func TestLegacyMessageGetsIDAndCanBeDeleted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.jsonl")
	line := `{"ts":"2027-01-01T00:00:00Z","name":"Кот","text":"старое сообщение"}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	msgs := s.Last(1)
	if len(msgs) != 1 || msgs[0].ID == "" {
		t.Fatalf("старому сообщению не выдан ID: %+v", msgs)
	}
	id := msgs[0].ID
	if _, found, err := s.Delete(id); err != nil || !found {
		t.Fatalf("не удалось удалить старое сообщение: found=%v err=%v", found, err)
	}
	s.Close()

	s2, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if got := s2.Last(10); len(got) != 0 {
		t.Errorf("старое сообщение осталось в файле: %+v", got)
	}
}

func TestStoreFileIsJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat.jsonl")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < 3; i++ {
		if err := s.Append(Message{TS: time.Now(), Name: "Кот", Text: "сообщение"}); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Errorf("в файле %d строк, ожидалось 3", len(lines))
	}
}
