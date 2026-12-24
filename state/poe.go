package state

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/oper"
)

const showPowerInline = "show power inline"

var poeModule, poeRoot = module("poe", "Power over Ethernet of a Catalyst switch running IOS, as it reports it.",
	oper.Leaf("capacity", oper.Uint32, "The power the switch can supply, in milliwatts"),
	oper.Leaf("used", oper.Uint32, "The power allocated, in milliwatts"),
	oper.Leaf("free", oper.Uint32, "The power not allocated, in milliwatts"),
	oper.List(nodePort, leafName, "Ports that can supply power",
		oper.Leaf(leafName, oper.Str),
		oper.Leaf("admin-state", oper.Str, "auto, static or off"),
		oper.Leaf("oper-state", oper.Str, "on, off, faulty, power-deny and the like, as printed"),
		oper.Leaf("consumed", oper.Uint32, "Milliwatts allocated to the port"),
		oper.Leaf("maximum", oper.Uint32, "The most the port supplies, in milliwatts"),
		oper.Leaf("pd-type", oper.Str, "The powered device as the switch names it"),
		oper.Leaf("pd-class", oper.Str),
	))

func poe() oper.Area {
	return oper.Area{Name: "poe", Schema: poeModule, Every: time.Minute, Read: readPoE}
}

// poeBudget: "Available:240.0(w)  Used:15.4(w)  Remaining:224.6(w)".
var poeBudget = regexp.MustCompile(`^Available:([0-9.]+)\(w\)\s+Used:([0-9.]+)\(w\)\s+Remaining:([0-9.]+)\(w\)`)

// readPoE reads "show power inline"; a switch without PoE does not know
// the command.
//
//	Interface Admin  Oper       Power   Device              Class Max
//	                            (Watts)
//	--------- ------ ---------- ------- ------------------- ----- ----
//	Gi0/3     static off        15.4    n/a                 n/a   15.4
func readPoE(ctx context.Context, q oper.Shower, _ conf.Tree) (conf.Tree, []string, error) {
	text, err := Replies.Ask(ctx, q, showPowerInline)
	if err != nil {
		return nil, nil, err
	}
	var b builder
	s := poeRoot.Child(nodePort)
	tree := conf.Tree{}
	var ports []conf.Tree
	rule := ""
	for _, l := range oper.Lines(text) {
		if m := poeBudget.FindStringSubmatch(l); m != nil {
			for i, leaf := range []string{"capacity", "used", "free"} {
				if mw, ok := milli(m[i+1]); ok {
					b.Put(tree, poeRoot, leaf, mw)
				}
			}
			continue
		}
		if strings.HasPrefix(l, "---") {
			rule = l
			continue
		}
		if rule == "" || strings.TrimSpace(l) == "" {
			continue
		}
		c := columns(rule, l)
		if len(c) < 7 || c[0] == "" {
			b.Skip(showPowerInline + ": " + l)
			continue
		}
		e := conf.Tree{leafName: longName(c[0]), "admin-state": c[1], "oper-state": c[2]}
		if mw, ok := milli(c[3]); ok {
			b.Put(e, s, "consumed", mw)
		}
		if !oper.None(c[4]) {
			e["pd-type"] = c[4]
		}
		if !oper.None(c[5]) {
			e["pd-class"] = c[5]
		}
		if mw, ok := milli(c[6]); ok {
			b.Put(e, s, "maximum", mw)
		}
		ports = append(ports, e)
	}
	if len(ports) > 0 {
		tree[nodePort] = ports
	}
	return tree, b.Skipped, nil
}
