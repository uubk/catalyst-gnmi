package state

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/oper"
)

const showMACTable = "show mac address-table"

var macModule, macRoot = module("mac", "The MAC address table of a Catalyst switch running IOS, as it reports it.",
	oper.Leaf("total-entries", oper.Uint32, "The entries the switch counts, those of its own processor among them"),
	oper.Boolean("truncated", "The table holds more entries than are served"),
	oper.List("entry", "vlan mac", "Addresses per VLAN; those the switch keeps for its own processor in every VLAN are left out",
		oper.Leaf("vlan", oper.VLAN),
		oper.Leaf("mac", oper.MAC),
		oper.LeafList(nodePort, oper.Str, "The ports the address is on"),
		oper.Leaf("type", oper.Str, "dynamic or static, as printed in lower case"),
	))

func macTable(o Options) oper.Area {
	return oper.Area{Name: "mac", Schema: macModule, Every: time.Minute, Read: func(ctx context.Context, q oper.Shower, _ conf.Tree) (conf.Tree, []string, error) {
		text, err := Replies.Ask(ctx, q, showMACTable)
		if err != nil {
			return nil, nil, err
		}
		var b builder
		return b.macTable(text, o.MaxMACs), b.Skipped, nil
	}}
}

var (
	// macRow: "   1    0000.5e00.530e    DYNAMIC     Gi0/10", and " All
	// 0100.0ccc.cccc    STATIC      CPU" for an address of the switch.
	macRow   = regexp.MustCompile(`^\s*(\S+)\s+([0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4})\s+(\S+)\s+(.+)$`)
	macTotal = regexp.MustCompile(`^Total Mac Addresses for this criterion: ([0-9]+)`)
)

func (b *builder) macTable(text string, limit int) conf.Tree {
	s := macRoot.Child("entry")
	tree := conf.Tree{}
	var entries []conf.Tree
	truncated := false
	for _, l := range oper.Lines(text) {
		if m := macTotal.FindStringSubmatch(l); m != nil {
			b.Put(tree, macRoot, "total-entries", m[1])
			continue
		}
		m := macRow.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if _, err := strconv.Atoi(m[1]); err != nil {
			// "All": the processor of the switch.
			continue
		}
		if len(entries) >= limit {
			truncated = true
			continue
		}
		e := conf.Tree{"type": strings.ToLower(m[3])}
		b.Put(e, s, "vlan", m[1])
		b.Put(e, s, "mac", m[2])
		var ports []string
		for _, p := range strings.Fields(strings.ReplaceAll(m[4], ",", " ")) {
			ports = append(ports, longName(p))
		}
		e[nodePort] = ports
		if e["vlan"] == nil || e["mac"] == nil {
			continue
		}
		entries = append(entries, e)
	}
	tree["truncated"] = truncated
	if len(entries) > 0 {
		tree["entry"] = entries
	}
	return tree
}
