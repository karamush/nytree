package web

import (
	"context"
	"embed"
	"errors"
	"log"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/karamush/nytree/internal/config"
)

//go:embed assets/*
var assetsFS embed.FS

// Server — HTTP-сервер ёлки: статика браузерного клиента, конфиг и WebSocket.
type Server struct {
	cfg    config.Config
	store  *Store
	hub    *Hub
	logger *log.Logger
	mux    *http.ServeMux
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
	s := &Server{
		cfg:    cfg,
		store:  store,
		hub:    newHub(cfg, store, logger),
		logger: logger,
		mux:    http.NewServeMux(),
	}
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
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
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
