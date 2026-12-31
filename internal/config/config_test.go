package config

import (
	"testing"
	"time"
)

func TestModeFlags(t *testing.T) {
	cfg, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.TUI || cfg.Web {
		t.Errorf("по умолчанию должен быть TUI: TUI=%v Web=%v", cfg.TUI, cfg.Web)
	}

	cfg, err = Parse([]string{"-tui"})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.TUI || cfg.Web {
		t.Errorf("-tui: TUI=%v Web=%v", cfg.TUI, cfg.Web)
	}

	cfg, err = Parse([]string{"-web"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TUI || !cfg.Web {
		t.Errorf("-web: TUI=%v Web=%v", cfg.TUI, cfg.Web)
	}

	if _, err := Parse([]string{"-tui", "-web"}); err == nil {
		t.Error("ожидалась ошибка при одновременных -tui и -web")
	}
}

func TestWebDefaultsAndFlags(t *testing.T) {
	cfg, err := Parse([]string{"-web", "-addr", "127.0.0.1:9000", "-history", "chat.jsonl", "-chat-rate", "5", "-mod-key", "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "127.0.0.1:9000" || cfg.HistoryFile != "chat.jsonl" || cfg.ChatRate != 5 || cfg.ModKey != "s3cret" {
		t.Errorf("не разобрались веб-флаги: %+v", cfg)
	}

	def := Default()
	if def.Addr != ":8080" || def.HistoryFile != "chat_history.jsonl" || def.ChatRate != 10 || def.ModKey != "" {
		t.Errorf("неожиданные значения по умолчанию: addr=%q history=%q rate=%d modKey=%q", def.Addr, def.HistoryFile, def.ChatRate, def.ModKey)
	}
	if def.Title != "Новогодняя ёлка" {
		t.Errorf("заголовок по умолчанию = %q", def.Title)
	}

	titled, err := Parse([]string{"-title", "Моя ёлка", "-text", "Привет"})
	if err != nil {
		t.Fatal(err)
	}
	if titled.Title != "Моя ёлка" || titled.Text != "Привет" {
		t.Errorf("флаги -title/-text не разобрались: %+v", titled)
	}
	emptyTitle, err := Parse([]string{"-title", ""})
	if err != nil {
		t.Fatal(err)
	}
	if emptyTitle.Title != "Новогодняя ёлка" {
		t.Errorf("пустой -title должен заменяться значением по умолчанию, получили %q", emptyTitle.Title)
	}

	if _, err := Parse([]string{"-web", "-chat-rate", "0"}); err == nil {
		t.Error("ожидалась ошибка при chat-rate=0")
	}
	if _, err := Parse([]string{"-speed", "1ms"}); err == nil {
		t.Error("ожидалась ошибка при слишком маленьком speed")
	}

	check := Default()
	if check.Speed != 100*time.Millisecond {
		t.Errorf("speed по умолчанию = %v", check.Speed)
	}
}
