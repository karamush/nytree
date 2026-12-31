package web

import (
	"net"
	"net/http"
	"strings"
)

// parseClientIP нормализует IP из RemoteAddr или заголовка прокси: убирает
// порт, квадратные скобки у IPv6, кавычки и пробелы. Возвращает "" для
// невалидного значения.
func parseClientIP(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"`)
	if s == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if ip := net.ParseIP(s); ip != nil {
		return ip.String()
	}
	return ""
}

// remoteIP возвращает IP из адреса соединения (без порта).
func remoteIP(addr string) string {
	if ip := parseClientIP(addr); ip != "" {
		return ip
	}
	return addr
}

// isTrustedProxy сообщает, пришёл ли запрос от локального/приватного прокси,
// которому можно доверять заголовки X-Forwarded-For / Forwarded / X-Real-IP.
func isTrustedProxy(addr string) bool {
	ip := net.ParseIP(parseClientIP(addr))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

// forwardedIP разбирает заголовок Forwarded (RFC 7239) и возвращает IP
// первого (исходного) клиента из параметра for=.
func forwardedIP(header string) string {
	for _, elem := range strings.Split(header, ",") {
		for _, param := range strings.Split(elem, ";") {
			kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
			if len(kv) != 2 || !strings.EqualFold(strings.TrimSpace(kv[0]), "for") {
				continue
			}
			if ip := parseClientIP(kv[1]); ip != "" {
				return ip
			}
		}
	}
	return ""
}

// forwardedForIP возвращает IP первого валидного клиента из X-Forwarded-For.
func forwardedForIP(values []string) string {
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if ip := parseClientIP(part); ip != "" {
				return ip
			}
		}
	}
	return ""
}

// clientIP возвращает реальный IP клиента. Если запрос пришёл через локальный
// reverse proxy (Caddy/nginx), берётся адрес из Forwarded, X-Forwarded-For
// или X-Real-IP; иначе — адрес непосредственного соединения.
func clientIP(r *http.Request) string {
	direct := remoteIP(r.RemoteAddr)
	if !isTrustedProxy(r.RemoteAddr) {
		return direct
	}
	if ip := forwardedIP(r.Header.Get("Forwarded")); ip != "" {
		return ip
	}
	if ip := forwardedForIP(r.Header.Values("X-Forwarded-For")); ip != "" {
		return ip
	}
	if ip := parseClientIP(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	return direct
}
