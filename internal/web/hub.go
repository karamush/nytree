package web

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/karamush/nytree/internal/config"
)

const (
	chatWindow        = time.Minute
	maxChatRunes      = 300
	maxQuoteRunes     = 120
	maxNameRunes      = 24
	maxTitleRunes     = 80
	maxTextRunes      = 200
	historySendLimit  = 100
	defaultTitle      = "Новогодняя ёлка"
	maxUserAgentRunes = 300
)

// clientConfig — визуальные настройки, которые сервер передаёт браузеру.
// Сама анимация (ёлка, снег, салюты) у каждого браузера своя и по WS не
// синхронизируется; синхронизируются только эти настройки.
type clientConfig struct {
	Title         string `json:"title"`
	Text          string `json:"text"`
	Countdown     bool   `json:"countdown"`
	Fireworks     bool   `json:"fireworks"`
	Snow          int    `json:"snow"`
	Lights        bool   `json:"lights"`
	Ornaments     bool   `json:"ornaments"`
	OrnamentChars string `json:"ornamentChars"`
	Star          bool   `json:"star"`
	Blink         int    `json:"blink"`
	SpeedMs       int    `json:"speedMs"`
	Height        int    `json:"height"`
	WakeLock      bool   `json:"wakeLock"` // запрашивать Screen Wake Lock в браузере
}

// settingsUpdate — частичное обновление визуальных настроек от модератора.
type settingsUpdate struct {
	Title     *string `json:"title"`
	Text      *string `json:"text"`
	Fireworks *bool   `json:"fireworks"`
	Countdown *bool   `json:"countdown"`
}

type serverMsg struct {
	Type       string        `json:"type"`
	Name       string        `json:"name,omitempty"`
	Online     int           `json:"online,omitempty"`
	History    []Message     `json:"history,omitempty"`
	Config     *clientConfig `json:"config,omitempty"`
	Message    *Message      `json:"message,omitempty"`
	ID         string        `json:"id,omitempty"`
	Moderator  bool          `json:"moderator,omitempty"`
	Error      string        `json:"error,omitempty"`
	Code       string        `json:"code,omitempty"`
	RetryAfter int           `json:"retryAfter,omitempty"`
	Limit      int           `json:"limit,omitempty"`
	Window     int           `json:"window,omitempty"`
	Version    string        `json:"version,omitempty"`
	ClientID   string        `json:"clientId,omitempty"`
	Messages   []Message     `json:"messages,omitempty"`
	Total      int           `json:"total,omitempty"`
	HasMore    bool          `json:"hasMore,omitempty"`
}

// clientReply — ссылка на сообщение, на которое отвечают. Text — выделенный
// пользователем фрагмент; если он пуст, сервер сам берёт сокращённое начало
// исходного сообщения.
type clientReply struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type clientMsg struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Name     string          `json:"name"`
	ID       string          `json:"id"`
	Before   string          `json:"before"`
	VoiceID  string          `json:"voiceId"`
	Settings *settingsUpdate `json:"settings"`
	Reply    *clientReply    `json:"reply"`
	// Часовой пояс автора сообщения (присылает браузер).
	Offset *int   `json:"offset"`
	Zone   string `json:"zone"`
}

// Hub — WebSocket-хаб чата: клиенты, присутствие, лимиты и история.
type Hub struct {
	cfg     config.Config
	store   *Store
	voices  *VoiceStore
	logger  *log.Logger
	version string

	mu      sync.Mutex
	clients map[*Client]struct{}
	rng     *rand.Rand

	// Текущие визуальные настройки (меняются модератором на лету).
	cfgMu  sync.RWMutex
	visual clientConfig

	upgrader websocket.Upgrader
}

func makeVisualConfig(cfg config.Config) clientConfig {
	ms := int(cfg.Speed / time.Millisecond)
	if ms <= 0 {
		ms = 100
	}
	title := cfg.Title
	if title == "" {
		title = defaultTitle
	}
	blink := cfg.Blink
	if blink < 1 {
		blink = 2
	}
	return clientConfig{
		Title:         title,
		Text:          cfg.Text,
		Countdown:     cfg.Countdown,
		Fireworks:     cfg.Fireworks,
		Snow:          cfg.Snow,
		Lights:        cfg.Lights,
		Ornaments:     cfg.Ornaments,
		OrnamentChars: cfg.OrnamentChars,
		Star:          cfg.Star,
		Blink:         blink,
		SpeedMs:       ms,
		Height:        cfg.Height,
		WakeLock:      !cfg.NoSleepLock,
	}
}

func newHub(cfg config.Config, store *Store, voices *VoiceStore, logger *log.Logger, version string) *Hub {
	return &Hub{
		cfg:     cfg,
		store:   store,
		voices:  voices,
		logger:  logger,
		version: version,
		clients: make(map[*Client]struct{}),
		rng:     rand.New(rand.NewSource(time.Now().UnixNano())),
		visual:  makeVisualConfig(cfg),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 4096,
			// Ёлка публичная, подключаться можно с любого origin.
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
}

// Client — одно WebSocket-подключение.
type Client struct {
	hub       *Hub
	conn      *websocket.Conn
	id        string // случайный ID подключения (для определения своих сообщений)
	remote    string // реальный IP клиента (с учётом прокси)
	userAgent string
	send      chan []byte
	name      string
	limiter   *Limiter
	moderator bool
}

// checkModKey проверяет секретный ключ модератора из URL (параметр ?mod=
// или его псевдоним ?key=). Модерация выключена, если ключ на сервере пуст.
func (h *Hub) checkModKey(r *http.Request) bool {
	if h.cfg.ModKey == "" {
		return false
	}
	key := r.URL.Query().Get("mod")
	if key == "" {
		key = r.URL.Query().Get("key")
	}
	if key == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(key), []byte(h.cfg.ModKey)) == 1
}

func (h *Hub) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Printf("[web] ошибка websocket: %v", err)
		return
	}
	c := &Client{
		hub:       h,
		conn:      conn,
		id:        newMessageID(),
		remote:    clientIP(r),
		userAgent: cleanText(r.UserAgent(), maxUserAgentRunes),
		send:      make(chan []byte, 64),
		limiter:   NewLimiter(h.cfg.ChatRate, chatWindow),
		moderator: h.checkModKey(r),
	}
	go c.writePump()
	name, online := h.add(c)
	h.logger.Printf("[web] подключился %s как «%s» (в сети: %d)", c.remote, name, online)
	c.readPump()
	h.remove(c)
	h.logger.Printf("[web] отключился %s «%s» (в сети: %d)", c.remote, c.name, h.onlineCount())
}

// uniqueNameLocked генерирует случайное новогоднее имя, не занятое среди
// подключённых. Вызывать под h.mu.
func (h *Hub) uniqueNameLocked() string {
	used := make(map[string]bool, len(h.clients))
	for c := range h.clients {
		used[c.name] = true
	}
	for i := 0; i < 30; i++ {
		if name := GenerateName(h.rng); !used[name] {
			return name
		}
	}
	base := GenerateName(h.rng)
	for i := 2; ; i++ {
		name := fmt.Sprintf("%s %d", base, i)
		if !used[name] {
			return name
		}
	}
}

func (h *Hub) clientConfig() *clientConfig {
	h.cfgMu.RLock()
	defer h.cfgMu.RUnlock()
	c := h.visual
	return &c
}

func (h *Hub) add(c *Client) (string, int) {
	h.mu.Lock()
	defer h.mu.Unlock()

	c.name = h.uniqueNameLocked()
	h.clients[c] = struct{}{}
	online := len(h.clients)

	history := h.store.Last(historySendLimit)
	total := h.store.Count()
	for i := range history {
		history[i] = history[i].Public()
	}
	c.enqueue(serverMsg{
		Type:      "init",
		ClientID:  c.id,
		Name:      c.name,
		Online:    online,
		History:   history,
		Total:     total,
		HasMore:   total > len(history),
		Config:    h.clientConfig(),
		Limit:     h.cfg.ChatRate,
		Window:    int(chatWindow / time.Second),
		Moderator: c.moderator,
		Version:   h.version,
	})
	h.broadcastLocked(serverMsg{Type: "presence", Online: online})
	return c.name, online
}

func (h *Hub) remove(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; !ok {
		return
	}
	delete(h.clients, c)
	close(c.send)
	if online := len(h.clients); online > 0 {
		h.broadcastLocked(serverMsg{Type: "presence", Online: online})
	}
}

func (h *Hub) onlineCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

func (h *Hub) broadcast(msg serverMsg) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.send <- data:
		default:
		}
	}
}

// broadcastLocked — то же, что broadcast, но под уже взятым h.mu.
func (h *Hub) broadcastLocked(msg serverMsg) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	for c := range h.clients {
		select {
		case c.send <- data:
		default:
		}
	}
}

func (c *Client) enqueue(msg serverMsg) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	select {
	case c.send <- data:
	default:
	}
}

func (c *Client) readPump() {
	defer c.conn.Close()
	c.conn.SetReadLimit(4096)
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var m clientMsg
		if err := json.Unmarshal(data, &m); err != nil {
			continue
		}
		switch m.Type {
		case "name":
			c.handleName(m.Name)
		case "chat":
			c.handleChat(m.Text, m.Offset, m.Zone, m.VoiceID, m.Reply)
		case "history":
			c.handleHistory(m.Before)
		case "delete":
			c.handleDelete(m.ID)
		case "settings":
			c.handleSettings(m.Settings)
		}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	defer c.conn.Close()
	for {
		select {
		case data, ok := <-c.send:
			if !ok {
				_ = c.conn.WriteControl(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
					time.Now().Add(time.Second))
				return
			}
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (c *Client) handleName(raw string) {
	name := cleanText(raw, maxNameRunes)
	if name == "" {
		c.hub.mu.Lock()
		name = c.hub.uniqueNameLocked()
		c.hub.mu.Unlock()
	}
	c.name = name
	c.enqueue(serverMsg{Type: "name", Name: name})
	c.hub.logger.Printf("[web] %s выбрал имя «%s»", c.remote, name)
}

// handleHistory отправляет клиенту порцию более ранних сообщений.
func (c *Client) handleHistory(before string) {
	before = strings.TrimSpace(before)
	msgs, hasMore := c.hub.store.Before(before, historySendLimit)
	for i := range msgs {
		msgs[i] = msgs[i].Public()
	}
	c.enqueue(serverMsg{
		Type:     "history",
		Messages: msgs,
		Total:    c.hub.store.Count(),
		HasMore:  hasMore,
	})
}

func (c *Client) handleChat(raw string, offset *int, zone, voiceID string, reply *clientReply) {
	text := cleanText(raw, maxChatRunes)
	voiceID = strings.TrimSpace(voiceID)
	if text == "" && voiceID == "" {
		return
	}
	if ok, retry := c.limiter.Allow(); !ok {
		wait := int(math.Ceil(retry.Seconds()))
		if wait < 1 {
			wait = 1
		}
		c.enqueue(serverMsg{
			Type:       "error",
			Code:       "rate_limit",
			Error:      fmt.Sprintf("Слишком часто! Не больше %d сообщений в минуту. Повторите через %d с.", c.hub.cfg.ChatRate, wait),
			RetryAfter: wait,
		})
		c.hub.logger.Printf("[chat] %s — превышен лимит сообщений", c.name)
		return
	}

	var voice *Voice
	if voiceID != "" {
		v, ok := c.hub.voices.Claim(voiceID)
		if !ok {
			c.enqueue(serverMsg{
				Type:  "error",
				Code:  "voice_not_found",
				Error: "Голосовое сообщение не найдено, запишите заново.",
			})
			return
		}
		voice = &v
	}

	var tzOffset *int
	var tz string
	if offset != nil && *offset >= -14*60 && *offset <= 14*60 {
		v := *offset
		tzOffset = &v
		tz = cleanZone(zone)
	}
	msg := Message{
		ID: newMessageID(), TS: time.Now(), Name: c.name, Text: text,
		Voice: voice, TZOffset: tzOffset, TZ: tz,
		Reply: makeReplyRef(c.hub.store, reply),
		IP:    c.remote, UA: c.userAgent,
	}
	if err := c.hub.store.Append(msg); err != nil {
		c.hub.logger.Printf("[chat] ошибка записи истории: %v", err)
	}
	pub := msg.Public()
	c.hub.broadcast(serverMsg{
		Type:     "chat",
		Message:  &pub,
		ClientID: c.id,
		Total:    c.hub.store.Count(),
	})
	if voice != nil && text == "" {
		c.hub.logger.Printf("[chat] %s (%s): [голосовое, %.1f с]", c.name, c.remote, voice.Duration)
	} else if voice != nil {
		c.hub.logger.Printf("[chat] %s (%s): %s [голосовое, %.1f с]", c.name, c.remote, text, voice.Duration)
	} else {
		c.hub.logger.Printf("[chat] %s (%s): %s", c.name, c.remote, text)
	}
}

// handleDelete удаляет сообщение по ID. Доступно только модератору
// (клиенту, подключившемуся с правильным ключом из URL). Удаление
// транслируется всем клиентам и сохраняется в файле истории.
func (c *Client) handleDelete(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	if !c.moderator {
		c.enqueue(serverMsg{
			Type:  "error",
			Code:  "forbidden",
			Error: "Удалять сообщения может только модератор.",
		})
		c.hub.logger.Printf("[chat] %s попытался удалить сообщение без прав модератора", c.name)
		return
	}

	removed, found, err := c.hub.store.Delete(id)
	if err != nil {
		c.hub.logger.Printf("[chat] ошибка удаления сообщения: %v", err)
		c.enqueue(serverMsg{Type: "error", Error: "Не удалось удалить сообщение."})
		return
	}
	if !found {
		c.enqueue(serverMsg{Type: "error", Code: "not_found", Error: "Сообщение уже удалено."})
		return
	}
	if removed.Voice != nil {
		c.hub.voices.Remove(removed.Voice.ID)
	}
	c.hub.broadcast(serverMsg{Type: "delete", ID: id, Total: c.hub.store.Count()})
	c.hub.logger.Printf("[chat] %s удалил сообщение «%s» (автор: %s, ip: %s)", c.name, removed.Text, removed.Name, removed.IP)
}

// handleSettings меняет визуальные настройки на лету (только модератор) и
// рассылает обновлённый конфиг всем клиентам.
func (c *Client) handleSettings(u *settingsUpdate) {
	if u == nil {
		return
	}
	if !c.moderator {
		c.enqueue(serverMsg{
			Type:  "error",
			Code:  "forbidden",
			Error: "Менять настройки может только модератор.",
		})
		c.hub.logger.Printf("[web] %s попытался изменить настройки без прав модератора", c.name)
		return
	}

	var changed []string
	c.hub.cfgMu.Lock()
	if u.Title != nil {
		title := cleanText(*u.Title, maxTitleRunes)
		if title == "" {
			title = defaultTitle
		}
		if c.hub.visual.Title != title {
			c.hub.visual.Title = title
			changed = append(changed, fmt.Sprintf("заголовок «%s»", title))
		}
	}
	if u.Text != nil {
		text := cleanText(*u.Text, maxTextRunes)
		if c.hub.visual.Text != text {
			c.hub.visual.Text = text
			changed = append(changed, fmt.Sprintf("текст «%s»", text))
		}
	}
	if u.Fireworks != nil && c.hub.visual.Fireworks != *u.Fireworks {
		c.hub.visual.Fireworks = *u.Fireworks
		changed = append(changed, "салюты "+onOff(*u.Fireworks))
	}
	if u.Countdown != nil && c.hub.visual.Countdown != *u.Countdown {
		c.hub.visual.Countdown = *u.Countdown
		changed = append(changed, "отсчёт "+onOff(*u.Countdown))
	}
	cfg := c.hub.visual
	c.hub.cfgMu.Unlock()

	if len(changed) == 0 {
		return
	}
	c.hub.broadcast(serverMsg{Type: "settings", Config: &cfg})
	c.hub.logger.Printf("[web] %s изменил настройки: %s", c.name, strings.Join(changed, ", "))
}

func onOff(v bool) string {
	if v {
		return "вкл"
	}
	return "выкл"
}

// cleanZone проверяет IANA-название часового пояса: допускаются только
// буквы, цифры и символы '/', '_', '-', '+', длина — до 64 символов.
// Некорректное название отбрасывается целиком.
func cleanZone(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 64 {
		return ""
	}
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '/' || r == '_' || r == '-' || r == '+'
		if !ok {
			return ""
		}
	}
	return s
}

// makeReplyRef проверяет ссылку на исходное сообщение и формирует цитату:
// выделенный фрагмент, если он передан, иначе сокращённое начало сообщения.
func makeReplyRef(store *Store, r *clientReply) *ReplyRef {
	if r == nil {
		return nil
	}
	id := strings.TrimSpace(r.ID)
	if id == "" {
		return nil
	}
	orig, ok := store.Get(id)
	if !ok {
		return nil
	}
	quote := cleanText(r.Text, maxQuoteRunes+1)
	if quote != "" {
		quote = truncateRunes(quote, maxQuoteRunes)
	} else if orig.Text != "" {
		quote = truncateRunes(orig.Text, maxQuoteRunes)
	} else if orig.Voice != nil {
		quote = "🎤 Голосовое сообщение"
	}
	return &ReplyRef{ID: orig.ID, Name: orig.Name, Text: quote}
}

// truncateRunes обрезает строку до max рун, добавляя многоточие.
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if max <= 0 {
		return ""
	}
	if len(r) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return string(r[:max-1]) + "…"
}

// cleanText схлопывает пробелы/переводы строк, убирает управляющие символы и
// ограничивает длину в рунах.
func cleanText(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		out = append(out, r)
	}
	if len(out) > maxRunes {
		out = out[:maxRunes]
	}
	return strings.TrimSpace(string(out))
}
