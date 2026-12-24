package state

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/oper"
)

const (
	showNTP   = "show ntp associations"
	showUsers = "show users"
)

const (
	nodeNTP     = "ntp"
	nodeSession = "session"
	leafLine    = "line"
)

var systemModule, systemRoot = module("system",
	"The time sources of a Catalyst switch running IOS and who is logged in to it, as the switch reports them.",
	oper.List(nodeNTP, leafAddress, "The NTP servers and peers the switch knows",
		oper.Leaf(leafAddress, oper.Str),
		oper.Leaf("status", oper.Str, "synced, selected, candidate, outlier or falseticker; absent for none of them"),
		oper.Boolean("configured"),
		oper.Leaf("reference-clock", oper.Str),
		oper.Leaf("stratum", oper.Uint32),
		oper.Leaf("poll", oper.Uint32, "Seconds between two polls"),
		oper.Leaf("reach", oper.Str, "The last eight polls, a bit each, in octal"),
		oper.Leaf("delay", conf.Decimal(3), "Milliseconds"),
		oper.Leaf("offset", conf.Decimal(3), "Milliseconds"),
	),
	oper.List(nodeSession, leafLine, "The sessions that are established, the one that reads this among them",
		oper.Leaf(leafLine, oper.Str, "The kind and number of the line, like vty-0"),
		oper.Leaf("type", oper.Str, "con or vty"),
		oper.Leaf(leafID, oper.Uint32, "The number of the line among all lines"),
		oper.Leaf("user", oper.Str),
		oper.Leaf(leafAddress, oper.Str, "The address of the client"),
		oper.Leaf("idle", oper.Str, "How long the session has been idle, as printed"),
		oper.Boolean("own", "The session that reads the state"),
	))

func system() oper.Area {
	return oper.Area{Name: "system", Schema: systemModule, Every: time.Minute, Read: func(ctx context.Context, q oper.Shower, _ conf.Tree) (conf.Tree, []string, error) {
		var b builder
		tree := conf.Tree{}
		err := b.parts(ctx, q,
			oper.Part{Command: showNTP, Read: func(text string) {
				if entries := b.ntp(text); len(entries) > 0 {
					tree[nodeNTP] = entries
				}
			}},
			oper.Part{Command: showUsers, Read: func(text string) {
				if entries := b.sessions(text); len(entries) > 0 {
					tree[nodeSession] = entries
				}
			}})
		if err != nil {
			return nil, nil, err
		}
		return tree, b.Skipped, nil
	}}
}

// ntpRow: " ~192.0.2.1   .INIT.          16      -     64     0  0.000
// 0.000 15937.", the marks before the address: "* sys.peer, # selected, +
// candidate, - outlyer, x falseticker, ~ configured".
var ntpRow = regexp.MustCompile(`^\s*([*#+x~-]*)\s*([0-9a-fA-F.:]+)\s+(\S+)\s+([0-9]+)\s+\S+\s+([0-9]+)\s+([0-7]+)\s+(-?[0-9.]+)\s+(-?[0-9.]+)`)

var ntpStatuses = map[byte]string{'*': "synced", '#': "selected", '+': "candidate", '-': "outlier", 'x': "falseticker"}

func (b *builder) ntp(text string) []conf.Tree {
	s := systemRoot.Child(nodeNTP)
	var out []conf.Tree
	for _, l := range oper.Lines(text) {
		m := ntpRow.FindStringSubmatch(l)
		if m == nil || !strings.ContainsAny(m[2], ".:") {
			continue
		}
		e := conf.Tree{leafAddress: m[2], "configured": strings.Contains(m[1], "~"), "reference-clock": m[3], "reach": m[6]}
		for i := range len(m[1]) {
			if st, ok := ntpStatuses[m[1][i]]; ok {
				e["status"] = st
			}
		}
		b.Put(e, s, "stratum", m[4])
		b.Put(e, s, "poll", m[5])
		b.Put(e, s, "delay", m[7])
		b.Put(e, s, "offset", m[8])
		out = append(out, e)
	}
	return out
}

// userRow: "*  2 vty 1     infra      idle                 00:00:00
// 192.0.2.1", the star before the session that asks; a console nobody
// logged in on has no user.
var userRow = regexp.MustCompile(`^(\*?)\s*([0-9]+) (con|vty|aux) ([0-9]+)\s+(.*)$`)

func (b *builder) sessions(text string) []conf.Tree {
	s := systemRoot.Child(nodeSession)
	var out []conf.Tree
	for _, l := range oper.Lines(text) {
		m := userRow.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		e := conf.Tree{leafLine: m[3] + "-" + m[4], "type": m[3], "own": m[1] == "*"}
		b.Put(e, s, leafID, m[2])
		// User, host, idle time and location; the user is missing on a
		// console without a login.
		switch f := strings.Fields(m[5]); len(f) {
		case 4:
			e["user"], e["idle"], e[leafAddress] = f[0], f[2], f[3]
		case 3:
			if strings.Contains(f[1], ":") {
				e["idle"], e[leafAddress] = f[1], f[2]
			} else {
				e["user"], e["idle"] = f[0], f[2]
			}
		case 2:
			e["idle"] = f[1]
		default:
			b.Skip(showUsers + ": " + l)
		}
		out = append(out, e)
	}
	return out
}
