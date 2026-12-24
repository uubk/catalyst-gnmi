package state

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/oper"
)

const showLLDPNeighbors = "show lldp neighbors detail"

// lldpOff is what a switch without "lldp run" answers.
const lldpOff = "LLDP is not enabled"

const (
	nodeNeighbor   = "neighbor"
	nodeCapability = "capability"
)

var lldpModule, _ = module("lldp", "LLDP neighbours of a Catalyst switch running IOS, as it reports them.",
	oper.List(nodeInterface, leafName, "Ports that have LLDP neighbours",
		oper.Leaf(leafName, oper.Str),
		oper.List(nodeNeighbor, leafName, "Neighbours, named by their system name; without one by their chassis id",
			oper.Leaf(leafName, oper.Str),
			oper.List(nodeCapability, "type", "System capabilities, named as lldpd names them where it knows them",
				oper.Leaf("type", oper.Str),
				oper.Boolean("enabled")),
			oper.Leaf("chassis-descr", oper.Str, "The system description"),
			oper.Leaf("chassis-id", oper.Str),
			oper.LeafList("mgmt-ip", oper.Str),
			oper.Leaf("port-descr", oper.Str),
			oper.Leaf("port-id", oper.Str),
		)))

func lldp() oper.Area {
	return oper.Area{Name: "lldp", Schema: lldpModule, Every: time.Minute, Read: readLLDP}
}

func readLLDP(ctx context.Context, q oper.Shower, _ conf.Tree) (conf.Tree, []string, error) {
	text, err := Replies.Ask(ctx, q, showLLDPNeighbors)
	var refused *oper.Refusal
	switch {
	case errors.As(err, &refused) && strings.Contains(refused.Text, lldpOff):
		return nil, nil, oper.ErrUnconfigured
	case err != nil:
		return nil, nil, err
	}
	var b builder
	tree := conf.Tree{}
	if entries := b.lldpNeighbors(text); len(entries) > 0 {
		tree[nodeInterface] = entries
	}
	return tree, b.Skipped, nil
}

var (
	lldpRule = regexp.MustCompile(`^-{20,}$`)
	lldpItem = regexp.MustCompile(`^([A-Z][A-Za-z ]+?) ?: ?(.*)$`)
	lldpIP   = regexp.MustCompile(`^\s+IP(?:v6)?: (\S+)$`)
)

// lldpCapabilities names the letters of the capabilities as lldpd names
// them: "(R) Router, (B) Bridge, (T) Telephone, (C) DOCSIS Cable Device,
// (W) WLAN Access Point, (P) Repeater, (S) Station, (O) Other".
var lldpCapabilities = map[string]string{
	"R": "Router", "B": "Bridge", "T": "Telephone", "C": "Docsis", "W": "Wlan", "P": "Repeater", "S": "Station", "O": "Other",
}

// lldpNeighbors reads "show lldp neighbors detail": a rule before each
// neighbour, and the system description on the lines below its heading.
//
//	------------------------------------------------
//	Local Intf: Gi0/10
//	Chassis id: 0000.5e00.5301
//	Port id: eth0
//	Port Description: uplink
//	System Name: core.example.test
//
//	System Description:
//	Test neighbour 1.0 on a laptop
//
//	Time remaining: 119 seconds
//	System Capabilities: B,R
//	Enabled Capabilities: R
//	Management Addresses:
//	    IP: 192.0.2.1
func (b *builder) lldpNeighbors(text string) []conf.Tree {
	var out []conf.Tree
	var n conf.Tree
	var local string
	var system, enabled []string
	var descr []string
	inDescr, known := false, false
	flush := func() {
		if n == nil {
			return
		}
		if len(descr) > 0 {
			n["chassis-descr"] = strings.Join(descr, "\n")
		}
		var caps []conf.Tree
		for _, c := range system {
			name, ok := lldpCapabilities[c]
			if !ok {
				name = c
			}
			caps = append(caps, conf.Tree{"type": name, "enabled": slices.Contains(enabled, c)})
		}
		if len(caps) > 0 {
			n[nodeCapability] = caps
		}
		if n[leafName] == nil {
			n[leafName] = n["chassis-id"]
		}
		if local == "" || n[leafName] == nil {
			b.Skip(showLLDPNeighbors + ": a neighbour without a port or a name")
		} else {
			port := oper.Entry(out, leafName, local)
			if port == nil {
				port = conf.Tree{leafName: local}
				out = append(out, port)
			}
			had, _ := port[nodeNeighbor].([]conf.Tree)
			port[nodeNeighbor] = append(had, n)
		}
		n, local, system, enabled, descr, inDescr = nil, "", nil, nil, nil, false
	}
	for _, l := range oper.Lines(text) {
		if lldpRule.MatchString(l) {
			flush()
			n, known = conf.Tree{}, true
			continue
		}
		if n == nil {
			continue
		}
		if m := lldpIP.FindStringSubmatch(l); m != nil {
			ips, _ := n["mgmt-ip"].([]string)
			n["mgmt-ip"] = append(ips, m[1])
			continue
		}
		m := lldpItem.FindStringSubmatch(l)
		if inDescr && (m == nil || !lldpKnown[m[1]]) {
			if l != "" {
				descr = append(descr, l)
			}
			continue
		}
		if m == nil {
			continue
		}
		inDescr = false
		switch v := m[2]; m[1] {
		case "Local Intf":
			local = longName(v)
		case "Chassis id":
			n["chassis-id"] = v
		case "Port id":
			n["port-id"] = v
		case "Port Description":
			if !notAdvertised(v) {
				n["port-descr"] = v
			}
		case "System Name":
			if !notAdvertised(v) {
				n[leafName] = v
			}
		case "System Description":
			inDescr = true
			if v != "" {
				descr = append(descr, v)
			}
		case "System Capabilities":
			system = capabilities(v)
		case "Enabled Capabilities":
			enabled = capabilities(v)
		}
	}
	flush()
	if !known && strings.TrimSpace(text) != "" && !strings.Contains(text, "Total entries displayed") {
		b.Skip(showLLDPNeighbors + ": no neighbour and no total")
	}
	return out
}

// lldpKnown are the headings that end a system description.
var lldpKnown = map[string]bool{"Time remaining": true, "System Capabilities": true, "Enabled Capabilities": true, "Management Addresses": true}

// notAdvertised reports whether v stands for a value the neighbour does not
// send: "- not advertised".
func notAdvertised(v string) bool { return strings.Contains(v, "not advertised") }

func capabilities(v string) []string {
	if notAdvertised(v) {
		return nil
	}
	var out []string
	for _, c := range strings.Split(v, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}
