package web

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/karamush/nytree/internal/config"
)

func discardLogger() *log.Logger { return log.New(io.Discard, "", 0) }

func testConfig(t *testing.T, rate int) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.TUI, cfg.Web = false, true
	cfg.Text = "Тест ёлки"
	cfg.HistoryFile = filepath.Join(t.TempDir(), "chat.jsonl")
	cfg.ChatRate = rate
	return cfg
}

func readUntil(t *testing.T, c *websocket.Conn, typ string, pred func(serverMsg) bool) serverMsg {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, data, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("чтение сообщения %q: %v", typ, err)
		}
		var m serverMsg
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("плохой JSON от сервера: %v", err)
		}
		if m.Type == typ && (pred == nil || pred(m)) {
			return m
		}
	}
}

func TestHTTPStatic(t *testing.T) {
	s, err := New(testConfig(t, 10), discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	cases := []struct {
		path   string
		status int
		want   string
	}{
		{"/", http.StatusOK, `id="scene"`},
		{"/", http.StatusOK, `id="chat"`},
		{"/static/app.js", http.StatusOK, "WebSocket"},
		{"/static/style.css", http.StatusOK, ".chat"},
		{"/nope", http.StatusNotFound, ""},
	}
	for _, tc := range cases {
		resp, err := http.Get(ts.URL + tc.path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Errorf("%s: статус %d, ожидался %d", tc.path, resp.StatusCode, tc.status)
		}
		if tc.want != "" && !strings.Contains(string(body), tc.want) {
			t.Errorf("%s: в ответе нет %q", tc.path, tc.want)
		}
	}
}

func TestWSChatPresenceRateLimitAndHistory(t *testing.T) {
	s, err := New(testConfig(t, 2), discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	dial := func() *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	c1 := dial()
	defer c1.Close()

	init1 := readUntil(t, c1, "init", nil)
	if init1.Name == "" {
		t.Fatal("сервер не выдал имя по умолчанию")
	}
	if init1.Online != 1 {
		t.Errorf("online=%d, ожидалось 1", init1.Online)
	}
	if init1.Config == nil || init1.Config.Text != "Тест ёлки" {
		t.Errorf("в init нет конфига ёлки: %+v", init1.Config)
	}
	if init1.Limit != 2 || init1.Window != 60 {
		t.Errorf("лимит в init: %d/%d", init1.Limit, init1.Window)
	}

	// Выбор имени: пробелы нормализуются.
	if err := c1.WriteJSON(map[string]string{"type": "name", "name": "  Дед   Мороз  "}); err != nil {
		t.Fatal(err)
	}
	ack := readUntil(t, c1, "name", nil)
	if ack.Name != "Дед Мороз" {
		t.Errorf("имя после смены = %q, ожидалось %q", ack.Name, "Дед Мороз")
	}

	// Сообщение: должно прийти с именем, часовым поясом автора и сохраниться.
	if err := c1.WriteJSON(map[string]any{
		"type": "chat", "text": "Привет!", "offset": 240, "zone": "Europe/Moscow",
	}); err != nil {
		t.Fatal(err)
	}
	chat := readUntil(t, c1, "chat", nil)
	if chat.Message == nil || chat.Message.Name != "Дед Мороз" || chat.Message.Text != "Привет!" || chat.Message.TS.IsZero() {
		t.Errorf("неожиданное сообщение: %+v", chat.Message)
	}
	if chat.Message.TZOffset == nil || *chat.Message.TZOffset != 240 || chat.Message.TZ != "Europe/Moscow" {
		t.Errorf("часовой пояс автора не сохранился в сообщении: %+v", chat.Message)
	}

	// Второй клиент: видит онлайн 2 и историю.
	c2 := dial()
	init2 := readUntil(t, c2, "init", nil)
	if init2.Online != 2 {
		t.Errorf("второй клиент: online=%d, ожидалось 2", init2.Online)
	}
	if init2.Name == init1.Name {
		t.Errorf("имена подключений совпали: %q", init2.Name)
	}
	if len(init2.History) != 1 || init2.History[0].Text != "Привет!" {
		t.Errorf("история второму клиенту: %+v", init2.History)
	}
	readUntil(t, c2, "presence", func(m serverMsg) bool { return m.Online == 2 })
	readUntil(t, c1, "presence", func(m serverMsg) bool { return m.Online == 2 })

	// Второе сообщение проходит, третье — блокируется лимитом 2/мин.
	if err := c1.WriteJSON(map[string]string{"type": "chat", "text": "второе"}); err != nil {
		t.Fatal(err)
	}
	broadcast := readUntil(t, c2, "chat", nil)
	if broadcast.Message == nil || broadcast.Message.Text != "второе" {
		t.Errorf("второй клиент не получил сообщение: %+v", broadcast.Message)
	}

	if err := c1.WriteJSON(map[string]string{"type": "chat", "text": "третье"}); err != nil {
		t.Fatal(err)
	}
	rateErr := readUntil(t, c1, "error", nil)
	if rateErr.Code != "rate_limit" || rateErr.RetryAfter < 1 || rateErr.Error == "" {
		t.Errorf("неожиданная ошибка лимита: %+v", rateErr)
	}
	if got := s.store.Last(10); len(got) != 2 {
		t.Fatalf("после лимита в истории %d сообщений, ожидалось 2", len(got))
	}

	// Отключение второго клиента уменьшает онлайн у первого.
	c2.Close()
	readUntil(t, c1, "presence", func(m serverMsg) bool { return m.Online == 1 })

	// История дописана в файл в формате JSONL.
	data, err := os.ReadFile(s.cfg.HistoryFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("в файле истории %d строк, ожидалось 2:\n%s", len(lines), data)
	}
	if !strings.Contains(string(data), "Дед Мороз") || !strings.Contains(string(data), "второе") {
		t.Errorf("в файле истории нет ожидаемых сообщений:\n%s", data)
	}
	if !strings.Contains(string(data), `"tzOffset":240`) || !strings.Contains(string(data), `"tz":"Europe/Moscow"`) {
		t.Errorf("в файле истории нет часового пояса автора:\n%s", data)
	}
}

func TestModerationDeleteSyncsAndPersists(t *testing.T) {
	cfg := testConfig(t, 10)
	cfg.ModKey = "s3cret"
	s, err := New(cfg, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"

	// Обычный клиент — без прав.
	nm, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer nm.Close()
	initNM := readUntil(t, nm, "init", nil)
	if initNM.Moderator {
		t.Fatal("обычный клиент не должен быть модератором")
	}

	// Клиент с ключом в URL (?mod=...) — модератор.
	mod, _, err := websocket.DefaultDialer.Dial(wsURL+"?mod=s3cret", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close()
	initMod := readUntil(t, mod, "init", nil)
	if !initMod.Moderator {
		t.Fatal("клиент с правильным ключом должен быть модератором")
	}

	// Неверный ключ (и через псевдоним ?key=) — не модератор.
	wrong, _, err := websocket.DefaultDialer.Dial(wsURL+"?key=wrong", nil)
	if err != nil {
		t.Fatal(err)
	}
	initWrong := readUntil(t, wrong, "init", nil)
	if initWrong.Moderator {
		t.Fatal("клиент с неверным ключом не должен быть модератором")
	}
	wrong.Close()

	// Обычный клиент пишет сообщение.
	if err := nm.WriteJSON(map[string]any{"type": "chat", "text": "удаляемое"}); err != nil {
		t.Fatal(err)
	}
	chatNM := readUntil(t, nm, "chat", nil)
	chatMod := readUntil(t, mod, "chat", nil)
	if chatNM.Message == nil || chatNM.Message.ID == "" {
		t.Fatal("у сообщения нет ID")
	}
	id := chatNM.Message.ID
	if chatMod.Message == nil || chatMod.Message.ID != id {
		t.Fatalf("модератор получил другое сообщение: %+v", chatMod.Message)
	}

	// Обычный клиент пытается удалить — сервер отказывает.
	if err := nm.WriteJSON(map[string]any{"type": "delete", "id": id}); err != nil {
		t.Fatal(err)
	}
	forbidden := readUntil(t, nm, "error", nil)
	if forbidden.Code != "forbidden" {
		t.Errorf("ожидалась ошибка forbidden, получили %+v", forbidden)
	}
	if len(s.store.Last(10)) != 1 {
		t.Fatal("сообщение удалилось без прав модератора")
	}

	// Модератор удаляет — событие приходит всем, история и файл очищаются.
	if err := mod.WriteJSON(map[string]any{"type": "delete", "id": id}); err != nil {
		t.Fatal(err)
	}
	delNM := readUntil(t, nm, "delete", nil)
	delMod := readUntil(t, mod, "delete", nil)
	if delNM.ID != id || delMod.ID != id {
		t.Errorf("удаление не синхронизировано: %q и %q", delNM.ID, delMod.ID)
	}
	if len(s.store.Last(10)) != 0 {
		t.Errorf("после удаления в истории %d сообщений", len(s.store.Last(10)))
	}
	data, err := os.ReadFile(s.cfg.HistoryFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "удаляемое") {
		t.Errorf("удалённое сообщение осталось в файле истории:\n%s", data)
	}

	// Повторное удаление того же ID — not_found.
	if err := mod.WriteJSON(map[string]any{"type": "delete", "id": id}); err != nil {
		t.Fatal(err)
	}
	notFound := readUntil(t, mod, "error", nil)
	if notFound.Code != "not_found" {
		t.Errorf("ожидалась ошибка not_found, получили %+v", notFound)
	}
}

func TestModeratorLiveSettings(t *testing.T) {
	cfg := testConfig(t, 10)
	cfg.ModKey = "s3cret"
	cfg.Title = "Старый заголовок"
	cfg.Text = "Старый текст"
	cfg.Fireworks = false
	cfg.Countdown = false
	s, err := New(cfg, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"

	nm, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer nm.Close()
	initNM := readUntil(t, nm, "init", nil)
	if initNM.Config == nil || initNM.Config.Title != "Старый заголовок" || initNM.Config.Text != "Старый текст" {
		t.Fatalf("начальный конфиг: %+v", initNM.Config)
	}

	mod, _, err := websocket.DefaultDialer.Dial(wsURL+"?mod=s3cret", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close()
	readUntil(t, mod, "init", nil)

	// Обычный клиент не может менять настройки.
	if err := nm.WriteJSON(map[string]any{"type": "settings", "settings": map[string]any{"fireworks": true}}); err != nil {
		t.Fatal(err)
	}
	forbidden := readUntil(t, nm, "error", nil)
	if forbidden.Code != "forbidden" {
		t.Errorf("ожидалась ошибка forbidden, получили %+v", forbidden)
	}
	if s.hub.clientConfig().Fireworks {
		t.Error("настройки изменились без прав модератора")
	}

	// Модератор меняет заголовок, текст, салюты и отсчёт — всем приходит обновление.
	if err := mod.WriteJSON(map[string]any{
		"type": "settings",
		"settings": map[string]any{
			"title":     "  Новый   заголовок  ",
			"text":      "С Новым годом, друзья!",
			"fireworks": true,
			"countdown": true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	gotNM := readUntil(t, nm, "settings", nil)
	gotMod := readUntil(t, mod, "settings", nil)
	for _, got := range []serverMsg{gotNM, gotMod} {
		if got.Config == nil {
			t.Fatal("в settings нет конфига")
		}
		if got.Config.Title != "Новый заголовок" || got.Config.Text != "С Новым годом, друзья!" {
			t.Errorf("текст/заголовок не обновились: %+v", got.Config)
		}
		if !got.Config.Fireworks || !got.Config.Countdown {
			t.Errorf("салюты/отсчёт не включились: %+v", got.Config)
		}
		if got.Config.SpeedMs != 100 || !got.Config.Lights || !got.Config.Star {
			t.Errorf("остальные настройки потерялись: %+v", got.Config)
		}
	}

	// Новый клиент получает актуальные настройки в init.
	nm2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer nm2.Close()
	init2 := readUntil(t, nm2, "init", nil)
	if init2.Config == nil || init2.Config.Title != "Новый заголовок" || !init2.Config.Fireworks || !init2.Config.Countdown {
		t.Errorf("новый клиент получил старые настройки: %+v", init2.Config)
	}

	// Пустой заголовок возвращается к значению по умолчанию, пустой текст разрешён.
	nm2.Close()
	mod2, _, err := websocket.DefaultDialer.Dial(wsURL+"?mod=s3cret", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer mod2.Close()
	readUntil(t, mod2, "init", nil)
	if err := mod2.WriteJSON(map[string]any{
		"type":     "settings",
		"settings": map[string]any{"title": "", "text": ""},
	}); err != nil {
		t.Fatal(err)
	}
	cleared := readUntil(t, nm, "settings", nil)
	if cleared.Config == nil || cleared.Config.Title != "Новогодняя ёлка" || cleared.Config.Text != "" {
		t.Errorf("сброс заголовка/текста: %+v", cleared.Config)
	}
}

func TestWakeLockConfig(t *testing.T) {
	s, err := New(testConfig(t, 10), discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	if cfg := s.hub.clientConfig(); cfg == nil || !cfg.WakeLock {
		t.Errorf("по умолчанию WakeLock должен быть включён: %+v", cfg)
	}

	cfgOff := testConfig(t, 10)
	cfgOff.NoSleepLock = true
	s2, err := New(cfgOff, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer s2.store.Close()
	if s2.hub.clientConfig().WakeLock {
		t.Error("при -no-sleep-lock WakeLock в браузере должен быть выключен")
	}
}

func TestModerationDisabledWithoutServerKey(t *testing.T) {
	s, err := New(testConfig(t, 10), discardLogger()) // ModKey пуст
	if err != nil {
		t.Fatal(err)
	}
	defer s.store.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	c, _, err := websocket.DefaultDialer.Dial(wsURL+"?mod=anything", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	init := readUntil(t, c, "init", nil)
	if init.Moderator {
		t.Error("при пустом -mod-key модерация должна быть выключена")
	}
}

func TestCleanZone(t *testing.T) {
	cases := map[string]string{
		"Europe/Moscow":                  "Europe/Moscow",
		"America/Argentina/Buenos_Aires": "America/Argentina/Buenos_Aires",
		"Etc/GMT+3":                      "Etc/GMT+3",
		"  Asia/Kolkata  ":               "Asia/Kolkata",
		"<script>alert(1)</script>":      "",
		"":                               "",
		strings.Repeat("A", 100):         "",
	}
	for in, want := range cases {
		if got := cleanZone(in); got != want {
			t.Errorf("cleanZone(%q) = %q, ожидалось %q", in, got, want)
		}
	}
}

// Некорректное смещение от клиента игнорируется, сообщение всё равно доходит.
func TestInvalidTZOffsetIgnored(t *testing.T) {
	s, err := New(testConfig(t, 10), discardLogger())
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
	if err := c.WriteJSON(map[string]any{"type": "chat", "text": "без зоны", "offset": 99999, "zone": "Europe/Moscow"}); err != nil {
		t.Fatal(err)
	}
	m := readUntil(t, c, "chat", nil)
	if m.Message == nil || m.Message.Text != "без зоны" {
		t.Fatalf("сообщение не дошло: %+v", m)
	}
	if m.Message.TZOffset != nil || m.Message.TZ != "" {
		t.Errorf("некорректный пояс не должен сохраняться: %+v", m.Message)
	}
}
