package ios

import (
	"testing"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
)

// The switch prints the name of a zone and not how far it is ahead; the
// configuration tells.
func TestParseClock(t *testing.T) {
	cet := conf.Tree{"clock": conf.Tree{"timezone": "CET 1 0", "summer-time": "CEST recurring last Sun Mar 2:00 last Sun Oct 3:00"}}
	for _, c := range []struct {
		name, text string
		running    conf.Tree
		want       string
	}{
		{name: "UTC", text: "19:15:17.640 UTC Wed Dec 23 2026\n", want: "2026-12-23T19:15:17.64Z"},
		{name: "never set", text: "*00:04:11.123 UTC Mon Mar 1 1993\n", want: "1993-03-01T00:04:11.123Z"},
		{name: "not synchronised", text: ".19:15:17.640 UTC Wed Dec 23 2026", want: "2026-12-23T19:15:17.64Z"},
		{name: "a zone", text: "20:15:17.640 CET Wed Dec 23 2026", running: cet, want: "2026-12-23T19:15:17.64Z"},
		{name: "its summer time", text: "21:15:17.640 CEST Tue Jun 23 2026", running: cet, want: "2026-06-23T19:15:17.64Z"},
		{name: "a zone behind, with minutes", text: "15:45:17.000 NST Wed Dec 23 2026", running: conf.Tree{"clock": conf.Tree{"timezone": "NST -3 30"}}, want: "2026-12-23T19:15:17Z"},
		{name: "a summer time of half an hour", text: "06:00:00.000 LHDT Wed Dec 23 2026",
			running: conf.Tree{"clock": conf.Tree{"timezone": "LHST 10 30", "summer-time": "LHDT recurring 1 Sun Oct 2:00 1 Sun Apr 2:00 30"}}, want: "2026-12-22T19:00:00Z"},
		{name: "a zone the configuration does not name", text: "20:15:17.640 CET Wed Dec 23 2026"},
		{name: "no time", text: "% Invalid input detected at '^' marker."},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := ParseClock(c.text, Zones(c.running))
			if ok != (c.want != "") {
				t.Fatalf("ParseClock = %v, %v", got, ok)
			}
			if ok && got.UTC().Format(time.RFC3339Nano) != c.want {
				t.Errorf("ParseClock = %s; want %s", got.UTC().Format(time.RFC3339Nano), c.want)
			}
		})
	}
}
