package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/karamush/nytree/internal/config"
)

//go:embed assets/*
var assetsFS embed.FS

// assetsVersion вычисляет короткий хеш встроенных файлов клиента. Он
// используется, чтобы открытые вкладки замечали обновление версии сайта
// (в том числе в dev-сборках, где версия бинарника одна и та же).
func assetsVersion() string {
	entries, err := fs.ReadDir(assetsFS, "assets")
	if err != nil {
		return "dev"
	}
	h := sha256.New()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := assetsFS.ReadFile("assets/" + e.Name())
		if err != nil {
			continue
		}
		_, _ = h.Write([]byte(e.Name()))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// Server — HTTP-сервер ёлки: статика браузерного клиента, конфиг и WebSocket.
type Server struct {
	cfg     config.Config
	store   *Store
	voices  *VoiceStore
	hub     *Hub
	logger  *log.Logger
	mux     *http.ServeMux
	version string
}

// New создаёт сервер и открывает файл истории чата.
func New(cfg config.Config, logger *log.Logger) (*Server, error) {
	if logger == nil {
		logger = log.Default()
	}
	store, err := OpenStore(cfg.HistoryFile)
	if err != nil {
		return nil, err
	}
	voiceDir := cfg.VoiceDir
	if voiceDir == "" {
		if cfg.HistoryFile != "" {
			voiceDir = filepath.Join(filepath.Dir(cfg.HistoryFile), "voice")
		} else {
			voiceDir = "voice"
		}
	}
	voices, err := OpenVoiceStore(voiceDir)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	version := assetsVersion()
	s := &Server{
		cfg:     cfg,
		store:   store,
		voices:  voices,
		hub:     newHub(cfg, store, voices, logger, version),
		logger:  logger,
		mux:     http.NewServeMux(),
		version: version,
	}
	s.mux.HandleFunc("/api/voice", s.handleVoiceUpload)
	s.mux.HandleFunc("/api/voice/", s.handleVoiceGet)
	s.mux.HandleFunc("/ws", s.hub.handleWS)
	s.mux.HandleFunc("/static/", s.serveStatic)
	s.mux.HandleFunc("/", s.serveIndex)
	return s, nil
}

// Handler возвращает HTTP-обработчик (удобно для тестов через httptest).
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	s.serveAsset(w, r, "index.html", "text/html; charset=utf-8")
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/static/")
	if name == "" || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	var ctype string
	switch path.Ext(name) {
	case ".js":
		ctype = "text/javascript; charset=utf-8"
	case ".css":
		ctype = "text/css; charset=utf-8"
	case ".svg":
		ctype = "image/svg+xml"
	case ".ico":
		ctype = "image/x-icon"
	default:
		ctype = "application/octet-stream"
	}
	s.serveAsset(w, r, name, ctype)
}

func (s *Server) serveAsset(w http.ResponseWriter, r *http.Request, name, ctype string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	data, err := assetsFS.ReadFile("assets/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if name == "index.html" {
		data = bytes.ReplaceAll(data, []byte("{{VERSION}}"), []byte(s.version))
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Nytree-Version", s.version)
	_, _ = w.Write(data)
}

// handleVoiceUpload принимает запись голосового сообщения (сырые байты
// аудио в теле запроса). Длительность передаётся в заголовке X-Duration.
func (s *Server) handleVoiceUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxVoiceBytes+1)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			http.Error(w, "голосовое слишком большое", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "не удалось прочитать данные", http.StatusBadRequest)
		return
	}
	if len(data) > maxVoiceBytes {
		http.Error(w, "голосовое слишком большое", http.StatusRequestEntityTooLarge)
		return
	}
	duration := 0.0
	if raw := strings.TrimSpace(r.Header.Get("X-Duration")); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			duration = v
		}
	}
	v, err := s.voices.Save(data, duration)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "слишком большое") {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, err.Error(), status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

// handleVoiceGet отдаёт сохранённое голосовое по ID.
func (s *Server) handleVoiceGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/voice/")
	if id == "" || strings.Contains(id, "/") || !s.voices.Serve(w, r, id) {
		http.NotFound(w, r)
	}
}

// Run запускает HTTP-сервер и работает до отмены ctx или ошибки.
func (s *Server) Run(ctx context.Context) error {
	defer s.store.Close()

	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           s.mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()

	history := s.cfg.HistoryFile
	if history == "" {
		history = "не сохраняется"
	}
	s.logger.Printf("веб-режим: ёлка доступна на http://%s (история чата: %s)", ln.Addr().String(), history)

	select {
	case <-ctx.Done():
		shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
		s.logger.Printf("веб-сервер остановлен")
		return <-errCh
	case err := <-errCh:
		return err
	}
}
