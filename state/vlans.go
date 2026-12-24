package state

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/oper"
)

const showVLANs = "show vlan brief"

var vlansModule, vlansRoot = module("vlans",
	"The VLANs of a Catalyst switch running IOS and the access ports in them, as the switch reports them.",
	oper.List(nodeVLAN, leafID, "VLANs",
		oper.Leaf(leafID, oper.VLAN),
		oper.Leaf(leafName, oper.Str),
		oper.Leaf("status", oper.Str, "active, suspended or act/unsup, as printed"),
		oper.LeafList(nodePort, oper.Str, "The ports that carry the VLAN without a tag: no trunk is among them"),
	))

func vlans() oper.Area {
	return oper.Area{Name: "vlans", Schema: vlansModule, Every: 5 * time.Minute, Read: func(ctx context.Context, q oper.Shower, _ conf.Tree) (conf.Tree, []string, error) {
		text, err := Replies.Ask(ctx, q, showVLANs)
		if err != nil {
			return nil, nil, err
		}
		var b builder
		tree := conf.Tree{}
		if entries := b.vlans(text); len(entries) > 0 {
			tree[nodeVLAN] = entries
		}
		return tree, b.Skipped, nil
	}}
}

var vlanRow = regexp.MustCompile(`^[0-9]+ `)

// vlans reads "show vlan brief"; the ports of a VLAN with many go on in
// lines of their own, below the column of the ports.
//
//	VLAN Name                             Status    Ports
//	---- -------------------------------- --------- -------------------------------
//	1    default                          active    Gi0/3, Gi0/4, Gi0/5
//	10   users                            active    Gi0/1
func (b *builder) vlans(text string) []conf.Tree {
	s := vlansRoot.Child(nodeVLAN)
	var out []conf.Tree
	var e conf.Tree
	rule := ""
	ports := func(cell string) {
		had, _ := e[nodePort].([]string)
		for _, p := range strings.Split(cell, ",") {
			if p = strings.TrimSpace(p); p != "" {
				had = append(had, longName(p))
			}
		}
		if len(had) > 0 {
			e[nodePort] = had
		}
	}
	for _, l := range oper.Lines(text) {
		switch {
		case strings.HasPrefix(l, "---- "):
			rule = l
		case rule == "" || strings.TrimSpace(l) == "":
		case vlanRow.MatchString(l):
			c := columns(rule, l)
			if len(c) < 4 {
				b.Skip(showVLANs + ": " + l)
				continue
			}
			e = conf.Tree{leafName: c[1], "status": c[2]}
			b.Put(e, s, leafID, c[0])
			if e[leafID] == nil {
				e = nil
				continue
			}
			out = append(out, e)
			ports(c[3])
		case e != nil && strings.HasPrefix(l, " "):
			ports(l)
		}
	}
	return out
}
