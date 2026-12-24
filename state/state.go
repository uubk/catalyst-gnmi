// Package state reads the operational state of a Catalyst switch running
// IOS: areas, each a module of read-only data with a function that turns
// what the switch prints for show commands into a tree of it.
//
// An area is added by writing its schema and its Read in a file of its own
// and naming it in Areas. What the comments quote, a WS-C3560CX-8PC-S on
// 15.2(7)E9 printed.
package state

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/oper"
	"github.com/uubk/gnxi-kit/v2/schema"

	"github.com/uubk/catalyst-gnmi/ios"
)

// Options are what the areas are told.
type Options struct {
	// MaxMACs is the most entries of the MAC table that are served.
	MaxMACs int
}

// DefaultMaxMACs is the default of Options.MaxMACs.
const DefaultMaxMACs = 4096

// Areas returns the areas, in the order their models are served.
func Areas(o Options) []oper.Area {
	return []oper.Area{interfaces(), lldp(), macTable(o), poe(), hardware(), vlans(), stp(), system()}
}

// Replies tells the answers of IOS to a show command apart: "% LLDP is not
// enabled", "%SNMP agent not enabled", and for a command it does not know
// the command again, a caret under what it refuses, and "% Invalid input
// detected at '^' marker."
var Replies = oper.Replies{
	Error:   func(line string) bool { return strings.HasPrefix(line, "%") },
	Unknown: func(line string) bool { return strings.HasPrefix(line, "% Invalid input") },
	Reprint: func(command, line string) bool { return line == command || line == "^" },
}

// builder collects what was left out of an area's tree.
type builder struct {
	oper.Builder
}

func (b *builder) parts(ctx context.Context, q oper.Shower, all ...oper.Part) error {
	return Replies.Parts(ctx, &b.Builder, q, all...)
}

// revision is the revision of the state modules.
const revision = "2026-12-23"

// prefix starts the names of the state modules.
const prefix = "catalyst"

// Names of nodes that several areas have.
const (
	nodeInterface = "interface"
	nodePort      = "port"
	nodeVLAN      = "vlan"
	leafName      = "name"
	leafID        = "id"
	leafAddress   = "address"
)

// module returns the module catalyst-<area>-oper and its top container
// <area>-oper, which holds children.
func module(area, description string, children ...any) (*schema.Schema, *schema.Node) {
	return oper.Module(prefix, ios.Organization, revision, area, description, children...)
}

// shortNames are the starts of the names of interfaces as the tables of
// the switch print them, and what the configuration calls them.
var shortNames = []struct{ short, long string }{
	{"Gi", "GigabitEthernet"}, {"Fa", "FastEthernet"}, {"Te", "TenGigabitEthernet"}, {"Po", "Port-channel"}, {"Vl", "Vlan"},
}

var shortRE = regexp.MustCompile(`^([A-Za-z]+)([0-9][0-9/]*)$`)

// longName is the name of an interface as the configuration has it, of one
// a table prints short: "Gi0/1" is "GigabitEthernet0/1".
func longName(short string) string {
	m := shortRE.FindStringSubmatch(short)
	if m == nil {
		return short
	}
	for _, n := range shortNames {
		if m[1] == n.short {
			return n.long + m[2]
		}
	}
	return short
}

// milli is a number with a decimal fraction, as "15.4", in thousandths.
func milli(s string) (string, bool) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return "", false
	}
	return strconv.FormatInt(int64(f*1000+0.5), 10), true
}

// columns cuts a line of a table at the starts of the columns of its rule,
// a line of dashes and blanks: a cell may hold blanks, and may be empty.
func columns(rule, line string) []string {
	var out []string
	for i := 0; i < len(rule); {
		for i < len(rule) && rule[i] == ' ' {
			i++
		}
		start := i
		for i < len(rule) && rule[i] != ' ' {
			i++
		}
		if start == i {
			break
		}
		// A cell reaches to the start of the next column, the last to the
		// end of the line.
		end := i
		for end < len(rule) && rule[end] == ' ' {
			end++
		}
		if end >= len(rule) {
			end = max(len(line), start)
		}
		cell := ""
		if start < len(line) {
			cell = strings.TrimSpace(line[start:min(end, len(line))])
		}
		out = append(out, cell)
	}
	return out
}

// seconds is how long the switch says something lasts, as "1 week, 2 days,
// 3 hours, 4 minutes".
func seconds(text string) (time.Duration, bool) {
	var d time.Duration
	found := false
	for _, m := range durationRE.FindAllStringSubmatch(text, -1) {
		n, _ := strconv.Atoi(m[1])
		d += time.Duration(n) * durationUnits[m[2]]
		found = true
	}
	return d, found
}

var (
	durationRE    = regexp.MustCompile(`([0-9]+) (year|week|day|hour|minute|second)s?`)
	durationUnits = map[string]time.Duration{"year": 365 * 24 * time.Hour, "week": 7 * 24 * time.Hour, "day": 24 * time.Hour,
		"hour": time.Hour, "minute": time.Minute, "second": time.Second}
)
