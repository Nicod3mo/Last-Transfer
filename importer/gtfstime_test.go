package importer

import "testing"

func TestParseTimeKeepsServiceDayHours(t *testing.T) {
	good := map[string]int{
		"00:00:00": 0,
		"7:05:09":  25509,
		"23:59:30": 86370,
		"24:00:00": 86400,
		"25:10:05": 90605,
		"48:00:00": 172800,
	}
	for in, want := range good {
		if got, err := ParseTime(in); err != nil || got != want {
			t.Errorf("ParseTime(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "24:00", "24:60:00", "23:59:60", "ab:cd:ef", "-1:00:00", "48:00:01", "123:00:00", "1:2:3"} {
		if _, err := ParseTime(in); err == nil {
			t.Errorf("ParseTime(%q) should fail", in)
		}
	}
}

func TestFormatTimeKeepsHoursPastMidnight(t *testing.T) {
	for secs, want := range map[int]string{0: "00:00:00", 86370: "23:59:30", 86400: "24:00:00", 86460: "24:01:00", 90605: "25:10:05"} {
		if got := FormatTime(secs); got != want {
			t.Errorf("FormatTime(%d) = %q; want %q", secs, got, want)
		}
	}
}
