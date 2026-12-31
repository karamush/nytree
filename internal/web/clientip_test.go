package web

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestParseClientIP(t *testing.T) {
	cases := map[string]string{
		"192.0.2.1":                 "192.0.2.1",
		"192.0.2.1:12345":           "192.0.2.1",
		" 203.0.113.7 ":             "203.0.113.7",
		"[2001:db8::1]:4321":        "2001:db8::1",
		"2001:db8::1":               "2001:db8::1",
		`"[2001:db8::1]:4321"`:      "2001:db8::1",
		"unknown":                   "",
		"":                          "",
		"<script>alert(1)</script>": "",
	}
	for in, want := range cases {
		if got := parseClientIP(in); got != want {
			t.Errorf("parseClientIP(%q) = %q, ожидалось %q", in, got, want)
		}
	}
}

func TestClientIPProxyHeaders(t *testing.T) {
	newReq := func(remote string, headers map[string]string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/ws", nil)
		r.RemoteAddr = remote
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		return r
	}

	if got := clientIP(newReq("127.0.0.1:5555", nil)); got != "127.0.0.1" {
		t.Errorf("без заголовков: %q", got)
	}
	if got := clientIP(newReq("127.0.0.1:5555", map[string]string{
		"X-Forwarded-For": "203.0.113.7, 10.0.0.2",
	})); got != "203.0.113.7" {
		t.Errorf("X-Forwarded-For: %q", got)
	}
	if got := clientIP(newReq("127.0.0.1:5555", map[string]string{
		"X-Real-IP": "198.51.100.9",
	})); got != "198.51.100.9" {
		t.Errorf("X-Real-IP: %q", got)
	}
	if got := clientIP(newReq("127.0.0.1:5555", map[string]string{
		"Forwarded": `for=198.51.100.10;proto=https, for=10.0.0.2`,
	})); got != "198.51.100.10" {
		t.Errorf("Forwarded: %q", got)
	}
	if got := clientIP(newReq("127.0.0.1:5555", map[string]string{
		"Forwarded": `for="[2001:db8::5]:443"`,
	})); got != "2001:db8::5" {
		t.Errorf("Forwarded IPv6: %q", got)
	}
	// Некорректный заголовок игнорируется, берётся адрес соединения.
	if got := clientIP(newReq("127.0.0.1:5555", map[string]string{
		"X-Forwarded-For": "not-an-ip",
		"X-Real-IP":       "also bad",
	})); got != "127.0.0.1" {
		t.Errorf("мусор в заголовках: %q", got)
	}
	// Заголовкам от публичного (не прокси) адреса не доверяем.
	if got := clientIP(newReq("203.0.113.50:5555", map[string]string{
		"X-Forwarded-For": "198.51.100.1",
	})); got != "203.0.113.50" {
		t.Errorf("подмена заголовка с публичного адреса: %q", got)
	}
}

func TestChatHistoryStoresIPAndUserAgent(t *testing.T) {
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	cfg := testConfig(t, 10)
	s, err := New(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"

	header := http.Header{
		"X-Forwarded-For": {"203.0.113.7, 10.0.0.2"},
		"User-Agent":      {"TestBrowser/1.0 (Linux)"},
	}
	c1, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	readUntil(t, c1, "init", nil)

	if !strings.Contains(logs.String(), "подключился 203.0.113.7") {
		t.Errorf("в логе подключения нет реального IP:\n%s", logs.String())
	}

	if err := c1.WriteJSON(map[string]string{"type": "chat", "text": "откуда я?"}); err != nil {
		t.Fatal(err)
	}
	chat := readUntil(t, c1, "chat", nil)
	if chat.Message == nil {
		t.Fatal("нет сообщения")
	}
	// Служебные поля не должны уходить зрителям.
	if chat.Message.IP != "" || chat.Message.UA != "" {
		t.Errorf("IP/User-Agent утекли клиенту: %+v", chat.Message)
	}

	data, err := os.ReadFile(cfg.HistoryFile)
	if err != nil {
		t.Fatal(err)
	}
	var stored Message
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("в истории %d строк:\n%s", len(lines), data)
	}
	if err := json.Unmarshal([]byte(lines[0]), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.IP != "203.0.113.7" || stored.UA != "TestBrowser/1.0 (Linux)" {
		t.Errorf("в JSONL не сохранились IP/UA: %+v", stored)
	}
	if !strings.Contains(string(data), `"ip":"203.0.113.7"`) || !strings.Contains(string(data), `"ua":"TestBrowser/1.0 (Linux)"`) {
		t.Errorf("неожиданный JSONL:\n%s", data)
	}
	if !strings.Contains(logs.String(), "203.0.113.7") {
		t.Errorf("в логе чата нет IP:\n%s", logs.String())
	}

	// Второй клиент получает историю без служебных полей.
	c2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	init2 := readUntil(t, c2, "init", nil)
	if len(init2.History) != 1 {
		t.Fatalf("история второму клиенту: %+v", init2.History)
	}
	if init2.History[0].IP != "" || init2.History[0].UA != "" {
		t.Errorf("в истории клиенту утекли IP/UA: %+v", init2.History[0])
	}
}
