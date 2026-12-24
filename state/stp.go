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

const showSpanningTree = "show spanning-tree"

// stpOff is what a switch that runs no spanning tree answers: "No spanning
// tree instance exists."
const stpOff = "No spanning tree instance exists"

var stpModule, stpRoot = module("stp",
	"The spanning trees of a Catalyst switch running IOS, as it reports them: an instance per VLAN, with its ports.",
	oper.List(nodeVLAN, leafID, "Spanning tree instances by their VLAN",
		oper.Join([]any{
			oper.Leaf(leafID, oper.VLAN),
			oper.Leaf("protocol", oper.Str, "ieee, rstp or mstp, as printed"),
			oper.Leaf("bridge-priority", oper.Uint32, "The priority of this bridge, the VLAN added"),
			oper.Leaf("bridge-address", oper.MAC),
			oper.Leaf("root-priority", oper.Uint32),
			oper.Leaf("root-address", oper.MAC),
			oper.Boolean("root", "This bridge is the root"),
			oper.Leaf("root-port", oper.Str, "The port towards the root; absent on the root"),
		},
			oper.Leaves(oper.Uint32, "root-cost", "max-age", "hello-time", "forward-delay"),
			[]any{oper.List(nodePort, leafName, "The ports of the instance",
				oper.Leaf(leafName, oper.Str),
				oper.Leaf("priority", oper.Uint32),
				oper.Leaf("path-cost", oper.Uint32),
				oper.Leaf("state", oper.Str, "forwarding, blocking, learning, listening, disabled or broken"),
				oper.Leaf("role", oper.Str, "root, designated, alternate, backup, master or disabled"),
				oper.Leaf("type", oper.Str, "The kind of link as printed, like P2p or P2p Edge"),
			)})...))

func stp() oper.Area {
	return oper.Area{Name: "stp", Schema: stpModule, Every: time.Minute, Read: func(ctx context.Context, q oper.Shower, _ conf.Tree) (conf.Tree, []string, error) {
		text, err := Replies.Ask(ctx, q, showSpanningTree)
		if err != nil {
			return nil, nil, err
		}
		if strings.Contains(text, stpOff) {
			return nil, nil, oper.ErrUnconfigured
		}
		var b builder
		tree := conf.Tree{}
		if entries := b.spanningTree(text); len(entries) > 0 {
			tree[nodeVLAN] = entries
		}
		return tree, b.Skipped, nil
	}}
}

var (
	stpInstance = regexp.MustCompile(`^VLAN0*([0-9]+)$`)
	stpProtocol = regexp.MustCompile(`^  Spanning tree enabled protocol (\S+)`)
	stpSection  = regexp.MustCompile(`^  (Root|Bridge) ID\s+Priority\s+([0-9]+)`)
	stpAddress  = regexp.MustCompile(`^\s+Address\s+([0-9a-f.]+)`)
	stpCost     = regexp.MustCompile(`^\s+Cost\s+([0-9]+)`)
	stpRootPort = regexp.MustCompile(`^\s+Port\s+[0-9]+ \((\S+)\)`)
	stpTimers   = regexp.MustCompile(`^\s+Hello Time\s+([0-9]+) sec\s+Max Age\s+([0-9]+) sec\s+Forward Delay\s+([0-9]+) sec`)
	// stpPort: "Gi0/10              Desg FWD 4         128.10   P2p".
	stpPort = regexp.MustCompile(`^(\S+)\s+(\S+)\s+(\S+)\s+([0-9]+)\s+([0-9]+)\.[0-9]+\s+(.*)$`)
)

// The words the switch abbreviates the role and the state of a port to.
var (
	stpRoles  = map[string]string{"Root": "root", "Desg": "designated", "Altn": "alternate", "Back": "backup", "Mstr": "master", "Shr": "shared", "Dis": "disabled"}
	stpStates = map[string]string{"FWD": "forwarding", "BLK": "blocking", "LRN": "learning", "LIS": "listening", "DIS": "disabled", "BKN": "broken"}
)

// spanningTree reads "show spanning-tree".
//
//	VLAN0001
//	  Spanning tree enabled protocol rstp
//	  Root ID    Priority    32769
//	             Address     0000.5e00.530f
//	             This bridge is the root
//	             Hello Time   2 sec  Max Age 20 sec  Forward Delay 15 sec
//
//	  Bridge ID  Priority    32769  (priority 32768 sys-id-ext 1)
//	             Address     0000.5e00.530f
//
//	Interface           Role Sts Cost      Prio.Nbr Type
//	------------------- ---- --- --------- -------- --------------------------------
//	Gi0/10              Desg FWD 4         128.10   P2p
func (b *builder) spanningTree(text string) []conf.Tree {
	s := stpRoot.Child(nodeVLAN)
	var out []conf.Tree
	var e conf.Tree
	section, table := "", false
	for _, l := range oper.Lines(text) {
		if m := stpInstance.FindStringSubmatch(l); m != nil {
			e = conf.Tree{"root": false}
			b.Put(e, s, leafID, m[1])
			if e[leafID] == nil {
				e = nil
				continue
			}
			out = append(out, e)
			section, table = "", false
			continue
		}
		if e == nil {
			continue
		}
		switch {
		case strings.HasPrefix(l, "-------"):
			table = true
		case table:
			m := stpPort.FindStringSubmatch(l)
			if m == nil {
				if strings.TrimSpace(l) != "" {
					b.Skip(showSpanningTree + ": " + l)
				}
				continue
			}
			p := conf.Tree{leafName: longName(m[1]), "role": word(stpRoles, m[2]), "state": word(stpStates, m[3])}
			b.Put(p, s.Child(nodePort), "path-cost", m[4])
			b.Put(p, s.Child(nodePort), "priority", m[5])
			if t := strings.TrimSpace(m[6]); t != "" {
				p["type"] = t
			}
			ports, _ := e[nodePort].([]conf.Tree)
			e[nodePort] = append(ports, p)
		default:
			if m := stpProtocol.FindStringSubmatch(l); m != nil {
				e["protocol"] = m[1]
			} else if m := stpSection.FindStringSubmatch(l); m != nil {
				section = strings.ToLower(m[1])
				b.Put(e, s, section+"-priority", m[2])
			} else if m := stpAddress.FindStringSubmatch(l); m != nil && section != "" {
				b.Put(e, s, section+"-address", m[1])
			} else if section != "root" {
				continue
			} else if strings.Contains(l, "This bridge is the root") {
				e["root"] = true
			} else if m := stpCost.FindStringSubmatch(l); m != nil {
				b.Put(e, s, "root-cost", m[1])
			} else if m := stpRootPort.FindStringSubmatch(l); m != nil {
				e["root-port"] = longName(m[1])
			} else if m := stpTimers.FindStringSubmatch(l); m != nil {
				b.Put(e, s, "hello-time", m[1])
				b.Put(e, s, "max-age", m[2])
				b.Put(e, s, "forward-delay", m[3])
			}
		}
	}
	for _, e := range out {
		if e["root"] == true && e["root-cost"] == nil {
			e["root-cost"] = strconv.Itoa(0)
		}
	}
	return out
}

// word is what the switch abbreviates to short, or short in lower case
// where words does not know it.
func word(words map[string]string, short string) string {
	if w, ok := words[short]; ok {
		return w
	}
	return strings.ToLower(short)
}
