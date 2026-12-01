package importer

import (
	"fmt"
	"strconv"
	"strings"
)

// MaxServiceSeconds is the latest service-day time accepted (48:00:00).
const MaxServiceSeconds = 48 * 3600

// ParseTime parses a GTFS time ("H:MM:SS" or "HH:MM:SS") into seconds after
// the start of the service day. GTFS lets hours run past 23, so a bus that
// leaves at midnight keeps 24:00:00 and stays ordered after a 23:59:30 train.
func ParseTime(s string) (int, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 3 || !digits(parts[0], 1, 2) || !digits(parts[1], 2, 2) || !digits(parts[2], 2, 2) {
		return 0, fmt.Errorf("time %q is not in H:MM:SS form", s)
	}
	h, _ := strconv.Atoi(parts[0])
	m, _ := strconv.Atoi(parts[1])
	sec, _ := strconv.Atoi(parts[2])
	if m > 59 || sec > 59 {
		return 0, fmt.Errorf("time %q has minutes or seconds above 59", s)
	}
	total := h*3600 + m*60 + sec
	if total > MaxServiceSeconds {
		return 0, fmt.Errorf("time %q is later than 48:00:00", s)
	}
	return total, nil
}

// FormatTime renders seconds after the start of the service day as GTFS
// HH:MM:SS, keeping hours past 23 (86400 is "24:00:00").
func FormatTime(secs int) string {
	return fmt.Sprintf("%02d:%02d:%02d", secs/3600, secs%3600/60, secs%60)
}

func digits(s string, lo, hi int) bool {
	if len(s) < lo || len(s) > hi {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
