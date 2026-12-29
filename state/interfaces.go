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
	showInterfaces   = "show interfaces"
	showEtherchannel = "show etherchannel summary"
	showIfIndex      = "show snmp mib ifmib ifindex"
)

// Kinds of interfaces.
const (
	typeEthernet    = "ethernet"
	typePortChannel = "port-channel"
	typeVLAN        = "vlan"
	typeOther       = "other"
)

const (
	nodeCounters = "counters"
	nodeRates    = "rates"
	nodeLAG      = "lag"
)

var interfacesModule, interfacesRoot = module("interfaces",
	"Status and counters of the interfaces of a Catalyst switch running IOS, and its port channels, as it reports them.",
	oper.List(nodeInterface, leafName, "Ports (GigabitEthernet0/1), port channels (Port-channel1) and VLAN interfaces (Vlan10), named as the configuration names them",
		oper.Leaf(leafName, oper.Str),
		oper.Leaf("type", conf.Enum(typeEthernet, typePortChannel, typeVLAN, typeOther)),
		oper.Leaf(leafIfIndex, oper.Uint32, "The ifIndex of IF-MIB, which NetFlow and sFlow name the interface by"),
		oper.Leaf("admin-state", oper.Str, "down for an interface that is shut down, else up"),
		oper.Leaf("oper-state", oper.Str, "up or down: the line protocol"),
		oper.Leaf("link-state", oper.Str, "What the switch prints beside the line protocol: connected, notconnect, disabled, err-disabled and the like"),
		oper.Leaf("description", oper.Str),
		oper.Leaf("mac", oper.MAC),
		oper.Leaf("mtu", oper.Uint32),
		oper.Leaf("speed", oper.Str, "The speed of a link that is up, like 1G or 100M"),
		oper.Leaf("duplex", oper.Str, "full or half, of a link that is up"),
		oper.Leaf("media-type", oper.Str),
		oper.Container(nodeCounters, oper.Leaves(oper.Counter,
			"rx-bytes", "rx-packets", "rx-broadcast-packets", "rx-multicast-packets",
			"rx-errors", "rx-crc-errors", "rx-frame-errors", "rx-ignored", "rx-runts", "rx-giants", "rx-no-buffer",
			"tx-bytes", "tx-packets", "tx-errors", "tx-collisions", "tx-underruns")...),
		oper.Container(nodeRates, oper.Join(
			[]any{"Averages over the interval the switch prints them for, five minutes unless configured"},
			oper.Leaves(oper.Gauge64, "rx-bits-per-second", "rx-packets-per-second", "tx-bits-per-second", "tx-packets-per-second"))...),
	),
	oper.List(nodeLAG, leafName, "Port channels and their ports",
		oper.Leaf(leafName, oper.Str),
		oper.Leaf("protocol", oper.Str, "lacp, pagp, or none for a static one"),
		oper.Boolean("in-use"),
		oper.List(nodePort, leafName, "The ports of the channel group",
			oper.Leaf(leafName, oper.Str),
			oper.Boolean("bundled", "The port is in the port channel"),
			oper.Leaf("flags", oper.Str, "The flags as the switch prints them: P for bundled, D for down, s for suspended, I for stand-alone"),
		),
	),
)

func interfaces() oper.Area {
	return oper.Area{Name: "interfaces", Schema: interfacesModule, Every: 30 * time.Second, Read: readInterfaces}
}

func readInterfaces(ctx context.Context, q oper.Shower, _ conf.Tree) (conf.Tree, []string, error) {
	var b builder
	tree := conf.Tree{}
	err := b.parts(ctx, q,
		oper.Part{Command: showInterfaces, Read: func(text string) {
			if entries := b.interfaces(text); len(entries) > 0 {
				tree[nodeInterface] = entries
			}
		}},
		oper.Part{Command: showEtherchannel, Read: func(text string) {
			if entries := b.lags(text); len(entries) > 0 {
				tree[nodeLAG] = entries
			}
		}},
		oper.Part{Command: showIfIndex, Read: func(text string) {
			entries, _ := tree[nodeInterface].([]conf.Tree)
			b.ifIndexes(text, entries)
		}})
	if err != nil {
		return nil, nil, err
	}
	return tree, b.Skipped, nil
}

var (
	// ifHead: "GigabitEthernet0/4 is administratively down, line protocol
	// is down (disabled)", "Vlan1 is up, line protocol is up".
	ifHead     = regexp.MustCompile(`^(\S+) is (administratively down|up|down)[^,]*, line protocol is (up|down)(?: \(([^)]+)\))?`)
	ifHardware = regexp.MustCompile(`^  Hardware is (.+?), address is ([0-9a-f.]+)`)
	ifMTU      = regexp.MustCompile(`^  MTU ([0-9]+) bytes`)
	// ifLink: "Full-duplex, 1000Mb/s, media type is 10/100/1000BaseTX",
	// "Auto-duplex, Auto-speed, link type is auto, media type is unknown".
	ifLink  = regexp.MustCompile(`^  (\S+)-duplex, ([^,]+),.*media type is (.+)$`)
	ifSpeed = regexp.MustCompile(`^([0-9]+)([MG])b/s$`)
	ifRate  = regexp.MustCompile(`^  [0-9]+ \S+ (input|output) rate ([0-9]+) bits/sec, ([0-9]+) packets/sec`)
	// ifCount is a count and what it counts: "19665 packets input", "0
	// CRC", "34 broadcasts".
	ifCount     = regexp.MustCompile(`([0-9]+) ([A-Za-z][A-Za-z ]*[A-Za-z])`)
	ifMulticast = regexp.MustCompile(`\(([0-9]+) (?:IP )?multicasts\)`)
)

// ifCounters names the leaf of each count of an interface. The bytes
// follow the packets of their direction on the same line.
var ifCounters = map[string]string{
	"packets input": "rx-packets", "no buffer": "rx-no-buffer", "broadcasts": "rx-broadcast-packets",
	"runts": "rx-runts", "giants": "rx-giants", "input errors": "rx-errors", "CRC": "rx-crc-errors", "frame": "rx-frame-errors", "ignored": "rx-ignored",
	"packets output": "tx-packets", "underruns": "tx-underruns", "output errors": "tx-errors", "collisions": "tx-collisions",
}

// interfaces reads "show interfaces": a line at the margin for each
// interface, and below it what the switch knows of it.
//
//	GigabitEthernet0/10 is up, line protocol is up (connected)
//	  Hardware is Gigabit Ethernet, address is 0000.5e00.530b (bia 0000.5e00.530b)
//	  Description: uplink
//	  MTU 1500 bytes, BW 1000000 Kbit/sec, DLY 10 usec,
//	  Full-duplex, 1000Mb/s, media type is 10/100/1000BaseTX
//	  5 minute input rate 2000 bits/sec, 4 packets/sec
//	     19665 packets input, 1416145 bytes, 0 no buffer
//	     Received 34 broadcasts (22 multicasts)
//	     0 input errors, 0 CRC, 0 frame, 0 overrun, 0 ignored
//	     20498 packets output, 2585923 bytes, 0 underruns
//	     0 output errors, 0 collisions, 1 interface resets
func (b *builder) interfaces(text string) []conf.Tree {
	s := interfacesRoot.Child(nodeInterface)
	var out []conf.Tree
	var e, counters, rates conf.Tree
	for _, l := range oper.Lines(text) {
		if m := ifHead.FindStringSubmatch(l); m != nil {
			e, counters, rates = conf.Tree{leafName: m[1], "admin-state": "up", "oper-state": m[3]}, conf.Tree{}, conf.Tree{}
			if m[2] == "administratively down" {
				e["admin-state"] = "down"
			}
			if m[4] != "" {
				e["link-state"] = m[4]
			}
			e[nodeCounters], e[nodeRates] = counters, rates
			out = append(out, e)
			continue
		}
		if e == nil || !strings.HasPrefix(l, "  ") {
			continue
		}
		if m := ifHardware.FindStringSubmatch(l); m != nil {
			e["type"] = ifType(m[1])
			b.Put(e, s, "mac", m[2])
			continue
		}
		if d, ok := strings.CutPrefix(l, "  Description: "); ok {
			e["description"] = d
			continue
		}
		if m := ifMTU.FindStringSubmatch(l); m != nil {
			b.Put(e, s, "mtu", m[1])
			continue
		}
		if m := ifLink.FindStringSubmatch(l); m != nil {
			if d := strings.ToLower(m[1]); d == "full" || d == "half" {
				e["duplex"] = d
			}
			if sp := ifSpeed.FindStringSubmatch(m[2]); sp != nil {
				e["speed"] = speed(sp[1], sp[2])
			}
			e["media-type"] = m[3]
			continue
		}
		if m := ifRate.FindStringSubmatch(l); m != nil {
			dir := "rx"
			if m[1] == "output" {
				dir = "tx"
			}
			b.Put(rates, s.Child(nodeRates), dir+"-bits-per-second", m[2])
			b.Put(rates, s.Child(nodeRates), dir+"-packets-per-second", m[3])
			continue
		}
		if !strings.HasPrefix(l, "     ") {
			continue
		}
		if m := ifMulticast.FindStringSubmatch(l); m != nil {
			b.Put(counters, s.Child(nodeCounters), "rx-multicast-packets", m[1])
		}
		dir := ""
		for _, m := range ifCount.FindAllStringSubmatch(l, -1) {
			switch {
			case m[2] == "bytes" && dir != "":
				b.Put(counters, s.Child(nodeCounters), dir+"-bytes", m[1])
			case ifCounters[m[2]] != "":
				leaf := ifCounters[m[2]]
				b.Put(counters, s.Child(nodeCounters), leaf, m[1])
				if strings.HasSuffix(leaf, "-packets") {
					dir = leaf[:2]
				}
			}
		}
	}
	return out
}

// ifType is the kind of an interface from its hardware: "Gigabit
// Ethernet", "EtherSVI", "EtherChannel".
func ifType(hardware string) string {
	switch {
	case hardware == "EtherSVI":
		return typeVLAN
	case hardware == "EtherChannel":
		return typePortChannel
	case strings.HasSuffix(hardware, "Ethernet"):
		return typeEthernet
	}
	return typeOther
}

// speed is a speed as the model has it: 1000 Mb/s is 1G.
func speed(n, unit string) string {
	if unit == "M" && len(n) > 3 && strings.HasSuffix(n, "000") {
		return n[:len(n)-3] + "G"
	}
	return n + unit
}

const leafIfIndex = "if-index"

// ifIndexRow: "GigabitEthernet0/1: Ifindex = 10101", one for each
// interface, in no order.
var ifIndexRow = regexp.MustCompile(`^(\S+): Ifindex = ([0-9]+)$`)

// ifIndexes reads "show snmp mib ifmib ifindex" into the entries of
// "show interfaces" of the same name; a name without an entry, such as
// Null0, is left out.
func (b *builder) ifIndexes(text string, entries []conf.Tree) {
	s := interfacesRoot.Child(nodeInterface)
	byName := make(map[string]conf.Tree, len(entries))
	for _, e := range entries {
		if name, ok := e[leafName].(string); ok {
			byName[name] = e
		}
	}
	for _, l := range oper.Lines(text) {
		if strings.TrimSpace(l) == "" {
			continue
		}
		m := ifIndexRow.FindStringSubmatch(l)
		if m == nil {
			b.Skip(showIfIndex + ": " + l)
			continue
		}
		if e := byName[m[1]]; e != nil {
			b.Put(e, s, leafIfIndex, m[2])
		}
	}
}

var (
	// lagRow: "1      Po1(SD)         LACP      Gi0/5(D)    Gi0/6(D)", and
	// "-" for the protocol of a static channel.
	lagRow  = regexp.MustCompile(`^([0-9]+)\s+(Po[0-9]+)\(([A-Za-z]+)\)\s+(\S+)\s*(.*)$`)
	lagPort = regexp.MustCompile(`^(\S+?)\(([A-Za-z]+)\)$`)
)

// lags reads "show etherchannel summary"; the ports of a group with many
// go on in lines of their own.
func (b *builder) lags(text string) []conf.Tree {
	var out []conf.Tree
	var ports []conf.Tree
	var e conf.Tree
	flush := func() {
		if e != nil && len(ports) > 0 {
			e[nodePort] = ports
		}
		ports = nil
	}
	members := func(l string) {
		for _, f := range strings.Fields(l) {
			m := lagPort.FindStringSubmatch(f)
			if m == nil {
				b.Skip(showEtherchannel + ": " + f)
				continue
			}
			ports = append(ports, conf.Tree{leafName: longName(m[1]), "bundled": strings.Contains(m[2], "P"), "flags": m[2]})
		}
	}
	table := false
	for _, l := range oper.Lines(text) {
		switch m := lagRow.FindStringSubmatch(l); {
		case strings.HasPrefix(l, "------+"):
			table = true
		case !table:
		case m != nil:
			flush()
			protocol := strings.ToLower(m[4])
			if protocol == "-" {
				protocol = "none"
			}
			e = conf.Tree{leafName: longName(m[2]), "protocol": protocol, "in-use": strings.Contains(m[3], "U")}
			out = append(out, e)
			members(m[5])
		case e != nil && strings.TrimSpace(l) != "":
			members(l)
		}
	}
	flush()
	return out
}
