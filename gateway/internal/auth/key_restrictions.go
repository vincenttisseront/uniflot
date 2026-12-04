package auth

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

type KeyRestrictionResult struct {
	Status int
	Kind   string
	Err    string
}

func EvaluateKeyRestrictions(r *http.Request, info *ClientKeyInfo, now time.Time) *KeyRestrictionResult {
	if info == nil {
		return nil
	}
	if len(info.AllowedCIDRs) > 0 {
		ip, ok := clientIP(r)
		if !ok || !ipAllowed(ip, info.AllowedCIDRs) {
			return &KeyRestrictionResult{
				Status: http.StatusForbidden,
				Kind:   "ip_forbidden",
				Err:    "clé non autorisée depuis cette IP",
			}
		}
	}
	if len(info.AllowedWindows) > 0 && !windowAllowed(now.UTC(), info.AllowedWindows) {
		return &KeyRestrictionResult{
			Status: http.StatusForbidden,
			Kind:   "schedule_forbidden",
			Err:    "clé hors fenêtre horaire autorisée",
		}
	}
	return nil
}

func clientIP(r *http.Request) (net.IP, bool) {
	if r == nil {
		return nil, false
	}
	if fwd := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); fwd != "" {
		if ip := net.ParseIP(fwd); ip != nil {
			return ip, true
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		if ip := net.ParseIP(host); ip != nil {
			return ip, true
		}
	}
	if ip := net.ParseIP(strings.TrimSpace(r.RemoteAddr)); ip != nil {
		return ip, true
	}
	return nil, false
}

func ipAllowed(ip net.IP, allowed []string) bool {
	for _, raw := range allowed {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if strings.Contains(raw, "/") {
			if _, netw, err := net.ParseCIDR(raw); err == nil && netw.Contains(ip) {
				return true
			}
			continue
		}
		if candidate := net.ParseIP(raw); candidate != nil && candidate.Equal(ip) {
			return true
		}
	}
	return false
}

func windowAllowed(now time.Time, windows []string) bool {
	weekday := now.Weekday()
	minute := now.Hour()*60 + now.Minute()
	for _, raw := range windows {
		daysPart, rangePart, ok := strings.Cut(strings.ToLower(strings.TrimSpace(raw)), "@")
		if !ok {
			continue
		}
		start, end, ok := parseWindowRange(rangePart)
		if !ok || !dayAllowed(weekday, daysPart) {
			continue
		}
		if start <= end {
			if minute >= start && minute <= end {
				return true
			}
			continue
		}
		if minute >= start || minute <= end {
			return true
		}
	}
	return false
}

func parseWindowRange(v string) (int, int, bool) {
	startRaw, endRaw, ok := strings.Cut(strings.TrimSpace(v), "-")
	if !ok {
		return 0, 0, false
	}
	start, ok := parseHHMM(startRaw)
	if !ok {
		return 0, 0, false
	}
	end, ok := parseHHMM(endRaw)
	if !ok {
		return 0, 0, false
	}
	return start, end, true
}

func parseHHMM(v string) (int, bool) {
	var hour, minute int
	if _, err := fmt.Sscanf(strings.TrimSpace(v), "%d:%d", &hour, &minute); err != nil {
		return 0, false
	}
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, false
	}
	return hour*60 + minute, true
}

func dayAllowed(day time.Weekday, expr string) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" || expr == "*" {
		return true
	}
	for _, token := range strings.Split(expr, ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if left, right, ok := strings.Cut(token, "-"); ok {
			start, ok1 := parseDay(left)
			end, ok2 := parseDay(right)
			if ok1 && ok2 && weekdayInRange(day, start, end) {
				return true
			}
			continue
		}
		if single, ok := parseDay(token); ok && single == day {
			return true
		}
	}
	return false
}

func parseDay(v string) (time.Weekday, bool) {
	switch strings.TrimSpace(strings.ToLower(v)) {
	case "sun", "dim":
		return time.Sunday, true
	case "mon", "lun":
		return time.Monday, true
	case "tue", "mar":
		return time.Tuesday, true
	case "wed", "mer":
		return time.Wednesday, true
	case "thu", "jeu":
		return time.Thursday, true
	case "fri", "ven":
		return time.Friday, true
	case "sat", "sam":
		return time.Saturday, true
	default:
		return time.Sunday, false
	}
}

func weekdayInRange(day, start, end time.Weekday) bool {
	if start <= end {
		return day >= start && day <= end
	}
	return day >= start || day <= end
}
