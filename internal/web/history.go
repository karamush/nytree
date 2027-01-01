package web

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ReplyRef — цитата сообщения, на которое отвечают. Хранит ID оригинала,
// имя автора и сокращённый/выделенный фрагмент текста, чтобы цитата оставалась
// читаемой даже после удаления исходного сообщения.
type ReplyRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

// Message — одно сообщение чата.
type Message struct {
	ID   string    `json:"id"`
	TS   time.Time `json:"ts"`
	Name string    `json:"name"`
	Text string    `json:"text"`
	// Часовой пояс автора на момент отправки: смещение от UTC в минутах
	// (например, 180 для UTC+3) и IANA-название зоны, если браузер его сообщил.
	// У старых сообщений этих полей нет.
	TZOffset *int   `json:"tzOffset,omitempty"`
	TZ       string `json:"tz,omitempty"`
	// Голосовое сообщение (если есть): метаданные файла в voice-dir.
	Voice *Voice `json:"voice,omitempty"`
	// Ответ на другое сообщение (если есть).
	Reply *ReplyRef `json:"reply,omitempty"`
	// Служебные данные для файла истории: IP и User-Agent автора.
	// Клиентам чата не передаются (см. Public).
	IP string `json:"ip,omitempty"`
	UA string `json:"ua,omitempty"`
}

// Public возвращает копию сообщения без служебных данных (IP и User-Agent),
// которые сохраняются только в файле истории и не рассылаются зрителям.
func (m Message) Public() Message {
	m.IP = ""
	m.UA = ""
	return m
}

// Store хранит историю чата в памяти (последние maxMessages) и дописывает
// каждое сообщение в файл в формате JSONL, чтобы история пережила перезапуск.
type Store struct {
	path string

	mu       sync.Mutex
	file     *os.File
	messages []Message
}

// newMessageID генерирует короткий уникальный идентификатор сообщения.
func newMessageID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%x", time.Now().UnixNano())
}

// legacyMessageID детерминированно вычисляет ID для старых сообщений из файла,
// в которых поля id ещё не было.
func legacyMessageID(line []byte) string {
	sum := sha1.Sum(line)
	return "h" + hex.EncodeToString(sum[:6])
}

// OpenStore открывает (или создаёт) файл истории и загружает из него сообщения.
// Пустой path означает хранение только в памяти.
func OpenStore(path string) (*Store, error) {
	s := &Store{path: path}
	if path == "" {
		return s, nil
	}

	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}

	if data, err := os.ReadFile(path); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Bytes()
			if len(line) == 0 {
				continue
			}
			var m Message
			if err := json.Unmarshal(line, &m); err != nil {
				continue // битые строки пропускаем
			}
			if m.ID == "" {
				m.ID = legacyMessageID(line)
			}
			s.messages = append(s.messages, m)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	s.file = f
	return s, nil
}

// Append сохраняет сообщение в память и дописывает строку в файл.
func (s *Store) Append(m Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if m.ID == "" {
		m.ID = newMessageID()
	}
	s.messages = append(s.messages, m)
	if s.file == nil {
		return nil
	}
	line, err := json.Marshal(m)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	_, err = s.file.Write(line)
	return err
}

// Delete удаляет сообщение по ID из памяти и переписывает файл истории.
// Возвращает удалённое сообщение и признак того, что оно было найдено.
func (s *Store) Delete(id string) (Message, bool, error) {
	if id == "" {
		return Message{}, false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i := range s.messages {
		if s.messages[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Message{}, false, nil
	}
	removed := s.messages[idx]
	s.messages = append(s.messages[:idx], s.messages[idx+1:]...)

	if s.file == nil {
		return removed, true, nil
	}
	if err := s.rewriteLocked(); err != nil {
		// Возвращаем сообщение в память, чтобы состояние не разъехалось с файлом.
		s.messages = append(s.messages, Message{})
		copy(s.messages[idx+1:], s.messages[idx:])
		s.messages[idx] = removed
		return removed, false, err
	}
	return removed, true, nil
}

// rewriteLocked атомарно переписывает файл истории текущим содержимым памяти.
// Вызывать под s.mu.
func (s *Store) rewriteLocked() error {
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".chat-history-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	_ = tmp.Chmod(0o644)
	enc := json.NewEncoder(tmp)
	for _, m := range s.messages {
		if err := enc.Encode(m); err != nil {
			cleanup()
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if s.file != nil {
		_ = s.file.Close()
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		s.file = nil
		return err
	}
	s.file = f
	return nil
}

// Get возвращает сообщение по ID.
func (s *Store) Get(id string) (Message, bool) {
	if id == "" {
		return Message{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.messages) - 1; i >= 0; i-- {
		if s.messages[i].ID == id {
			return s.messages[i], true
		}
	}
	return Message{}, false
}

// Last возвращает последние n сообщений в хронологическом порядке.
func (s *Store) Last(n int) []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n <= 0 || len(s.messages) == 0 {
		return nil
	}
	if n > len(s.messages) {
		n = len(s.messages)
	}
	out := make([]Message, n)
	copy(out, s.messages[len(s.messages)-n:])
	return out
}

// Count возвращает общее число сообщений в истории.
func (s *Store) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.messages)
}

// Before возвращает до limit сообщений, предшествующих сообщению с ID before
// (или последние limit, если before пуст), в хронологическом порядке, а также
// признак наличия более ранних сообщений.
func (s *Store) Before(before string, limit int) ([]Message, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || len(s.messages) == 0 {
		return nil, false
	}
	end := len(s.messages)
	if before != "" {
		idx := -1
		for i := range s.messages {
			if s.messages[i].ID == before {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, false
		}
		end = idx
	}
	if end <= 0 {
		return nil, false
	}
	start := end - limit
	if start < 0 {
		start = 0
	}
	out := make([]Message, end-start)
	copy(out, s.messages[start:end])
	return out, start > 0
}

// Close закрывает файл истории.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}
