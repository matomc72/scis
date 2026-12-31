package store

import (
	"testing"
	"time"
)

func TestLocationZone(t *testing.T) {
	utc := time.Date(2026, 12, 31, 2, 23, 0, 0, time.UTC)
	got := Location{TimeZone: "America/New_York"}.Zone()
	if s := utc.In(got).Format("01/02/2006 15:04"); s != "12/30/2026 21:23" {
		t.Fatalf("Eastern: %s", s)
	}
	chi := Location{TimeZone: "America/Chicago"}.Zone()
	if s := utc.In(chi).Format("15:04"); s != "20:23" {
		t.Fatalf("Central: %s", s)
	}
	// empty or bad names fall back to Eastern, never the server clock
	for _, bad := range []string{"", "Mars/Olympus"} {
		if s := utc.In(Location{TimeZone: bad}.Zone()).Format("15:04"); s != "21:23" {
			t.Fatalf("fallback for %q: %s", bad, s)
		}
	}
}
