package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestHistoryPaginationAndTotal(t *testing.T) {
	cfg := testConfig(t, 100)
	s, err := New(cfg, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	now := time.Now()
	for i := 0; i < 250; i++ {
		if err := s.store.Append(Message{TS: now.Add(time.Duration(i) * time.Second), Name: "Кот", Text: fmt.Sprintf("m%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	all := s.store.Last(250)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	init := readUntil(t, c, "init", nil)
	if len(init.History) != 100 {
		t.Fatalf("в init %d сообщений, ожидалось 100", len(init.History))
	}
	if init.Total != 250 || !init.HasMore {
		t.Errorf("init total=%d hasMore=%v", init.Total, init.HasMore)
	}
	if init.History[0].ID != all[150].ID || init.History[99].ID != all[249].ID {
		t.Errorf("init отдал не последние 100 сообщений")
	}

	// Запрашиваем более ранние порции по курсору before.
	if err := c.WriteJSON(map[string]any{"type": "history", "before": init.History[0].ID}); err != nil {
		t.Fatal(err)
	}
	page := readUntil(t, c, "history", func(m serverMsg) bool { return len(m.Messages) > 0 })
	if len(page.Messages) != 100 || page.Messages[0].ID != all[50].ID || !page.HasMore || page.Total != 250 {
		t.Errorf("первая порция: len=%d first=%v hasMore=%v total=%d", len(page.Messages), page.Messages[0].ID, page.HasMore, page.Total)
	}
	if err := c.WriteJSON(map[string]any{"type": "history", "before": page.Messages[0].ID}); err != nil {
		t.Fatal(err)
	}
	page2 := readUntil(t, c, "history", nil)
	if len(page2.Messages) != 50 || page2.Messages[0].ID != all[0].ID || page2.HasMore {
		t.Errorf("вторая порция: len=%d hasMore=%v", len(page2.Messages), page2.HasMore)
	}

	// Новое сообщение увеличивает общий счётчик.
	if err := c.WriteJSON(map[string]any{"type": "chat", "text": "новое"}); err != nil {
		t.Fatal(err)
	}
	chat := readUntil(t, c, "chat", nil)
	if chat.Total != 251 {
		t.Errorf("total после нового сообщения = %d, ожидалось 251", chat.Total)
	}
}

func TestReplyQuoteAndStoreGet(t *testing.T) {
	cfg := testConfig(t, 100)
	s, err := New(cfg, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	readUntil(t, c, "init", nil)

	longText := strings.Repeat("абвгд", 40)
	if err := c.WriteJSON(map[string]any{"type": "chat", "text": longText}); err != nil {
		t.Fatal(err)
	}
	first := readUntil(t, c, "chat", nil)
	if first.Message == nil || first.Message.ID == "" {
		t.Fatalf("исходное сообщение не получено: %+v", first.Message)
	}
	id := first.Message.ID

	// Ответ с выделенным фрагментом.
	if err := c.WriteJSON(map[string]any{
		"type":  "chat",
		"text":  "ответ",
		"reply": map[string]any{"id": id, "text": "  выделенный   фрагмент "},
	}); err != nil {
		t.Fatal(err)
	}
	ans := readUntil(t, c, "chat", nil)
	if ans.Message == nil || ans.Message.Reply == nil {
		t.Fatalf("ответ без цитаты: %+v", ans.Message)
	}
	if ans.Message.Reply.ID != id || ans.Message.Reply.Name != first.Message.Name ||
		ans.Message.Reply.Text != "выделенный фрагмент" {
		t.Errorf("цитата выделенного фрагмента: %+v", ans.Message.Reply)
	}

	// Ответ без выделения — сокращённое начало исходного сообщения.
	if err := c.WriteJSON(map[string]any{
		"type":  "chat",
		"text":  "ответ целиком",
		"reply": map[string]any{"id": id},
	}); err != nil {
		t.Fatal(err)
	}
	ans2 := readUntil(t, c, "chat", nil)
	if ans2.Message == nil || ans2.Message.Reply == nil {
		t.Fatalf("ответ без выбора фрагмента: %+v", ans2.Message)
	}
	q := ans2.Message.Reply.Text
	if n := len([]rune(q)); n > maxQuoteRunes || !strings.HasSuffix(q, "…") {
		t.Errorf("длинная цитата не обрезана: %d рун, %q", n, q)
	}

	// Ссылка на несуществующее сообщение игнорируется.
	if err := c.WriteJSON(map[string]any{
		"type":  "chat",
		"text":  "в пустоту",
		"reply": map[string]any{"id": "nope", "text": "x"},
	}); err != nil {
		t.Fatal(err)
	}
	ans3 := readUntil(t, c, "chat", nil)
	if ans3.Message == nil || ans3.Message.Reply != nil {
		t.Errorf("цитата на несуществующее сообщение: %+v", ans3.Message)
	}

	if m, ok := s.store.Get(id); !ok || m.ID != id {
		t.Errorf("Store.Get(%q) = %+v, %v", id, m, ok)
	}
	if _, ok := s.store.Get("nope"); ok {
		t.Error("Store.Get(nope) нашёл сообщение")
	}
	data, err := os.ReadFile(cfg.HistoryFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"reply":{"id":"`+id+`"`) {
		t.Errorf("в JSONL нет цитаты ответа:\n%s", data)
	}
}

func TestHistoryBeforeUnknownID(t *testing.T) {
	s, err := OpenStore("")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < 3; i++ {
		if err := s.Append(Message{ID: fmt.Sprintf("id%d", i), Name: "Кот", Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if s.Count() != 3 {
		t.Errorf("Count = %d", s.Count())
	}
	if msgs, more := s.Before("nope", 10); len(msgs) != 0 || more {
		t.Errorf("Before(unknown) = %v, %v", msgs, more)
	}
	if msgs, more := s.Before("id1", 10); len(msgs) != 1 || msgs[0].ID != "id0" || more {
		t.Errorf("Before(id1) = %v, %v", msgs, more)
	}
	if msgs, more := s.Before("", 2); len(msgs) != 2 || msgs[0].ID != "id1" || !more {
		t.Errorf("Before(empty,2) = %v, %v", msgs, more)
	}
}

func TestVoiceUploadServeChatAndDelete(t *testing.T) {
	cfg := testConfig(t, 10)
	cfg.ModKey = "s3cret"
	s, err := New(cfg, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	payload := append([]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'M', '4', 'A', ' '}, []byte("fake audio data for test")...)

	upload := func(body []byte) (*http.Response, Voice) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/voice", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "audio/mp4")
		req.Header.Set("X-Duration", "12.5")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var v Voice
		if resp.StatusCode == http.StatusOK {
			if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
				t.Fatal(err)
			}
		}
		return resp, v
	}

	resp, v := upload(payload)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("загрузка голосового: HTTP %d", resp.StatusCode)
	}
	if !validVoiceID(v.ID) || v.Duration != 12.5 || v.Mime != "audio/mp4" || v.Size != int64(len(payload)) {
		t.Errorf("метаданные голосового: %+v", v)
	}
	path := filepath.Join(s.voices.dir, v.ID+".m4a")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("файл голосового не создан: %v", err)
	}

	// Отдача файла и поддержка Range для перемотки.
	getResp, err := http.Get(ts.URL + "/api/voice/" + v.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK || !bytes.Equal(got, payload) {
		t.Errorf("GET голосового: status=%d len=%d", getResp.StatusCode, len(got))
	}
	if ct := getResp.Header.Get("Content-Type"); ct != "audio/mp4" {
		t.Errorf("Content-Type = %q", ct)
	}
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/voice/"+v.ID, nil)
	req.Header.Set("Range", "bytes=4-7")
	rangeResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	part, _ := io.ReadAll(rangeResp.Body)
	rangeResp.Body.Close()
	if rangeResp.StatusCode != http.StatusPartialContent || string(part) != "ftyp" {
		t.Errorf("Range: status=%d body=%q", rangeResp.StatusCode, part)
	}

	// Некорректные загрузки отклоняются.
	badResp, _ := upload([]byte("not an audio file"))
	if badResp.StatusCode == http.StatusOK {
		t.Error("файл без аудио-сигнатуры принят")
	}

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	readUntil(t, c, "init", nil)

	if err := c.WriteJSON(map[string]any{"type": "chat", "voiceId": v.ID}); err != nil {
		t.Fatal(err)
	}
	chat := readUntil(t, c, "chat", nil)
	if chat.Message == nil || chat.Message.Voice == nil || chat.Message.Voice.ID != v.ID || chat.Message.Voice.Duration != 12.5 {
		t.Fatalf("голосовое сообщение не дошло: %+v", chat.Message)
	}
	if chat.Message.Text != "" || chat.Message.IP != "" || chat.Message.UA != "" {
		t.Errorf("неожиданное текстовое сообщение: %+v", chat.Message)
	}

	// Повторно использовать уже привязанный voiceId нельзя.
	if err := c.WriteJSON(map[string]any{"type": "chat", "voiceId": v.ID}); err != nil {
		t.Fatal(err)
	}
	reuse := readUntil(t, c, "error", nil)
	if reuse.Code != "voice_not_found" {
		t.Errorf("повторный voiceId: %+v", reuse)
	}

	data, err := os.ReadFile(cfg.HistoryFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"voice":{"id":"`+v.ID+`"`) {
		t.Errorf("в JSONL нет метаданных голосового:\n%s", data)
	}

	// Модератор удаляет сообщение — файл голосового тоже удаляется.
	mod, _, err := websocket.DefaultDialer.Dial(wsURL+"?mod=s3cret", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close()
	readUntil(t, mod, "init", nil)
	if err := mod.WriteJSON(map[string]any{"type": "delete", "id": chat.Message.ID}); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "delete", nil)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("файл голосового не удалён после удаления сообщения: %v", err)
	}
	notFoundResp, err := http.Get(ts.URL + "/api/voice/" + v.ID)
	if err != nil {
		t.Fatal(err)
	}
	notFoundResp.Body.Close()
	if notFoundResp.StatusCode != http.StatusNotFound {
		t.Errorf("после удаления GET вернул %d", notFoundResp.StatusCode)
	}
}

func TestVersionInHTMLAndInit(t *testing.T) {
	s, err := New(testConfig(t, 10), discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if len(s.version) != 12 {
		t.Errorf("версия ассетов = %q", s.version)
	}
	if !strings.Contains(string(body), `name="app-version" content="`+s.version+`"`) {
		t.Errorf("в HTML не подставлена версия %q", s.version)
	}
	if strings.Contains(string(body), "{{VERSION}}") {
		t.Error("в HTML остался плейсхолдер версии")
	}
	if got := resp.Header.Get("X-Nytree-Version"); got != s.version {
		t.Errorf("X-Nytree-Version = %q", got)
	}

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	init := readUntil(t, c, "init", nil)
	if init.Version != s.version {
		t.Errorf("init.version = %q, ожидалось %q", init.Version, s.version)
	}
	if init.ClientID == "" {
		t.Error("в init нет clientId")
	}
}

func TestCleanTextKeepsLiteralNewlines(t *testing.T) {
	if got := cleanText(`  привет\nмир  `, maxChatRunes); got != `привет\nмир` {
		t.Errorf("cleanText(\\n) = %q", got)
	}
	if got := cleanText(`a\\nb`, maxChatRunes); got != `a\\nb` {
		t.Errorf("cleanText(\\\\n) = %q", got)
	}
}
