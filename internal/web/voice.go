package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	maxVoiceDuration = 120.0
	maxVoiceBytes    = 4 << 20 // 4 МиБ: с запасом на 2 минуты 128 кбит/с MP4/AAC или WebM/Opus
	voiceIDLen       = 16
)

// Voice — метаданные голосового сообщения. Сам файл лежит в VoiceStore.
type Voice struct {
	ID       string  `json:"id"`
	Duration float64 `json:"duration"` // длительность в секундах (не больше 120)
	Size     int64   `json:"size,omitempty"`
	Mime     string  `json:"mime,omitempty"`
}

type pendingVoice struct {
	voice Voice
	at    time.Time
}

// VoiceStore хранит загруженные голосовые файлы на диске. Загрузка создаёт
// файл и кладёт его в pending; сообщение чата «забирает» голосовое по ID,
// после чего оно уже привязано к сообщению. Невостребованные загрузки
// удаляются через час.
type VoiceStore struct {
	dir string

	mu      sync.Mutex
	pending map[string]pendingVoice
}

// OpenVoiceStore создаёт каталог для голосовых (если нужно).
func OpenVoiceStore(dir string) (*VoiceStore, error) {
	if dir == "" {
		dir = "voice"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &VoiceStore{dir: dir, pending: make(map[string]pendingVoice)}, nil
}

var voiceExts = []string{".m4a", ".webm", ".ogg"}

func voiceMimeForExt(ext string) string {
	switch ext {
	case ".m4a":
		return "audio/mp4"
	case ".webm":
		return "audio/webm"
	case ".ogg":
		return "audio/ogg"
	default:
		return "application/octet-stream"
	}
}

func voiceExtForMime(mime string) string {
	switch {
	case strings.HasPrefix(mime, "audio/mp4"), strings.HasPrefix(mime, "audio/aac"):
		return ".m4a"
	case strings.HasPrefix(mime, "audio/webm"):
		return ".webm"
	case strings.HasPrefix(mime, "audio/ogg"):
		return ".ogg"
	default:
		return ""
	}
}

// validVoiceID проверяет формат ID (16 строчных hex-символов), чтобы
// исключить любые пути в именах файлов.
func validVoiceID(id string) bool {
	if len(id) != voiceIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// detectVoiceMime определяет формат по сигнатуре файла, а не по заголовку
// Content-Type от клиента.
func detectVoiceMime(data []byte) (mime, ext string, ok bool) {
	switch {
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		return "audio/mp4", ".m4a", true
	case len(data) >= 4 && data[0] == 0x1a && data[1] == 0x45 && data[2] == 0xdf && data[3] == 0xa3:
		return "audio/webm", ".webm", true
	case len(data) >= 4 && string(data[:4]) == "OggS":
		return "audio/ogg", ".ogg", true
	default:
		return "", "", false
	}
}

func newVoiceID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// Save проверяет и сохраняет загруженное аудио, возвращая его метаданные.
func (vs *VoiceStore) Save(data []byte, duration float64) (Voice, error) {
	if len(data) == 0 {
		return Voice{}, errors.New("пустое голосовое сообщение")
	}
	if len(data) > maxVoiceBytes {
		return Voice{}, fmt.Errorf("голосовое слишком большое: %d байт (максимум %d)", len(data), maxVoiceBytes)
	}
	mime, ext, ok := detectVoiceMime(data)
	if !ok {
		return Voice{}, errors.New("неподдерживаемый формат аудио")
	}
	if duration < 0 {
		duration = 0
	}
	if duration > maxVoiceDuration {
		duration = maxVoiceDuration
	}
	duration = math.Round(duration*100) / 100

	id, err := newVoiceID()
	if err != nil {
		return Voice{}, err
	}
	if err := os.WriteFile(filepath.Join(vs.dir, id+ext), data, 0o644); err != nil {
		return Voice{}, err
	}
	v := Voice{ID: id, Duration: duration, Size: int64(len(data)), Mime: mime}
	vs.mu.Lock()
	vs.pruneLocked()
	vs.pending[id] = pendingVoice{voice: v, at: time.Now()}
	vs.mu.Unlock()
	return v, nil
}

// pruneLocked удаляет невостребованные загрузки старше часа. Вызывать под vs.mu.
func (vs *VoiceStore) pruneLocked() {
	now := time.Now()
	for id, p := range vs.pending {
		if now.Sub(p.at) <= time.Hour {
			continue
		}
		delete(vs.pending, id)
		if ext := voiceExtForMime(p.voice.Mime); ext != "" {
			_ = os.Remove(filepath.Join(vs.dir, id+ext))
		}
	}
}

// Claim забирает загруженное голосовое для привязки к сообщению.
func (vs *VoiceStore) Claim(id string) (Voice, bool) {
	if !validVoiceID(id) {
		return Voice{}, false
	}
	vs.mu.Lock()
	defer vs.mu.Unlock()
	p, ok := vs.pending[id]
	if !ok {
		return Voice{}, false
	}
	delete(vs.pending, id)
	return p.voice, true
}

// Remove удаляет файл голосового (например, при удалении сообщения модератором).
func (vs *VoiceStore) Remove(id string) {
	if !validVoiceID(id) {
		return
	}
	vs.mu.Lock()
	delete(vs.pending, id)
	vs.mu.Unlock()
	for _, ext := range voiceExts {
		_ = os.Remove(filepath.Join(vs.dir, id+ext))
	}
}

// Serve отдаёт файл голосового с поддержкой Range (перемотка в аудиоплеере).
func (vs *VoiceStore) Serve(w http.ResponseWriter, r *http.Request, id string) bool {
	if !validVoiceID(id) {
		return false
	}
	for _, ext := range voiceExts {
		path := filepath.Join(vs.dir, id+ext)
		st, err := os.Stat(path)
		if err != nil || st.IsDir() {
			continue
		}
		w.Header().Set("Content-Type", voiceMimeForExt(ext))
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeFile(w, r, path)
		return true
	}
	return false
}
