package ios

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
)

// zoneUTC is the zone of a switch without "clock timezone".
const zoneUTC = "UTC"

// summerOffset is how far the summer time is ahead unless the line says
// otherwise.
const summerOffset = time.Hour

// summerWords is how many words stand between the name of a summer time
// and its offset: "recurring" or "date", and two times of four words.
const summerWords = 9

// clockRE reads the time as a 3560-CX on 15.2(7)E9 prints it: "19:15:17.640
// UTC Wed Dec 23 2026", after "*" while the clock was never set and "."
// while it is not synchronised.
var clockRE = regexp.MustCompile(`^[*.]?([0-9]{1,2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,9})?) (\S+) [A-Za-z]{3} ([A-Za-z]{3}) ([0-9]{1,2}) ([0-9]{4})$`)

// Zones are the names of the zones the switch prints times in, and how far
// each is ahead of UTC: "clock timezone CET 1 0" names the zone and its
// hours and minutes, "clock summer-time CEST recurring last Sun Mar 2:00
// last Sun Oct 3:00 60" the summer time and the minutes it adds, an hour
// where it names none.
func Zones(running conf.Tree) map[string]time.Duration {
	zones := map[string]time.Duration{zoneUTC: 0}
	clock, _ := running["clock"].(conf.Tree)
	var base time.Duration
	if f := strings.Fields(text(clock["timezone"])); len(f) >= 2 {
		hours, err := strconv.Atoi(f[1])
		if err != nil {
			return zones
		}
		base = time.Duration(hours) * time.Hour
		if len(f) > 2 {
			if minutes, err := strconv.Atoi(f[2]); err == nil && hours < 0 {
				base -= time.Duration(minutes) * time.Minute
			} else if err == nil {
				base += time.Duration(minutes) * time.Minute
			}
		}
		zones[f[0]] = base
	}
	if f := strings.Fields(text(clock["summer-time"])); len(f) >= 2 {
		offset := summerOffset
		if len(f) > summerWords+1 {
			minutes, err := strconv.Atoi(f[summerWords+1])
			if err != nil {
				return zones
			}
			offset = time.Duration(minutes) * time.Minute
		}
		zones[f[0]] = base + offset
	}
	return zones
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

// ParseClock reads the time "show clock" prints in one of zones; false for
// a text that is none, or in a zone they do not name.
func ParseClock(showClock string, zones map[string]time.Duration) (time.Time, bool) {
	m := clockRE.FindStringSubmatch(strings.TrimSpace(showClock))
	if m == nil {
		return time.Time{}, false
	}
	ahead, ok := zones[m[2]]
	if !ok {
		return time.Time{}, false
	}
	// Parse takes a fraction after the seconds without the layout naming one.
	t, err := time.Parse("15:04:05 Jan 2 2006", m[1]+" "+m[3]+" "+m[4]+" "+m[5])
	return t.Add(-ahead), err == nil
}
