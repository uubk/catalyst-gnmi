package ios

import (
	"errors"
	"regexp"
	"strings"

	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

var (
	// EthernetName names a port of the switch as its configuration prints
	// it: "GigabitEthernet0/1".
	EthernetName = Pattern("ethernet-name", `(Fast|Gigabit|TenGigabit)Ethernet[0-9]+(/[0-9]+){1,2}`).OrderedBy(byNumbers)
	// PortChannelName names a bundle of ports: "Port-channel1".
	PortChannelName = Pattern("port-channel-name", `Port-channel[0-9]+`).OrderedBy(byNumbers)
	// VlanName names the interface of the switch in a VLAN: "Vlan30".
	VlanName = Pattern("vlan-interface-name", `Vlan[0-9]+`).OrderedBy(byNumbers)
	// templateName is one word; "?" asks for help.
	templateName = Pattern("template-name", `[^?\s]+`)
)

var numbersRE = regexp.MustCompile(`[0-9]+`)

// byNumbers orders two interfaces of one kind by the numbers in their
// names.
func byNumbers(x, y string) (int, bool) {
	a, b := numbersRE.FindAllString(x, -1), numbersRE.FindAllString(y, -1)
	for i := 0; i < len(a) && i < len(b); i++ {
		if len(a[i]) != len(b[i]) {
			return len(a[i]) - len(b[i]), true
		}
		if c := strings.Compare(a[i], b[i]); c != 0 {
			return c, true
		}
	}
	return len(a) - len(b), len(a) > 0 && len(b) > 0
}

const promptIf = "config-if"

// channelNotes is what the first port of a bundle prints: "Creating a
// port-channel interface Port-channel 2".
var channelNotes = Note{
	Lines: []*regexp.Regexp{regexp.MustCompile(`^Creating a port-channel interface Port-channel ?[0-9]+$`)},
	Print: func(string, Tree) string { return "" },
}

// interfaces print bundles first, then the ports, then the interfaces in
// VLANs. The ports are always there, and so is Vlan1.
func interfaces() *Node {
	return Container("interface", "",
		List("port-channel", "interface {name}", "name", join(
			[]any{Sorted(), Prompt(promptIf), Leaf("name", "", PortChannelName), description()},
			switchport(),
		)...),
		List("ethernet", "interface {name}", "name", join(
			[]any{Fixed(), Sorted(), Prompt(promptIf), Leaf("name", "", EthernetName), description()},
			switchport(),
			[]any{
				Flag("shutdown", "shutdown"),
				powerInline(),
				Leaf("speed", "speed {}", Enum("10", "100", "1000", "auto"), Overwrites(), Unprinted("auto")),
				Leaf("duplex", "duplex {}", Enum("full", "half", "auto"), Overwrites(), Unprinted("auto")),
				// A port sends CDP unless told not to, and the switch
				// prints the line for the one that does not, after the
				// lines of its VLANs and before those of MACsec.
				Container("cdp", "", Flag("disable", "no cdp enable", Remove("cdp enable"))),
				portRAGuard(),
				portMACsec(),
				authentication(),
				Flag("mab", "mab"),
				portMKA(),
				Container("dot1x", "",
					Leaf("pae", "dot1x pae {}", Enum("authenticator", "supplicant", "both"), Overwrites()),
					Leaf("timeout-tx-period", "dot1x timeout tx-period {}", uint16Type, Overwrites(), Unprinted("30")),
				),
				stormControl(),
				// The first port of a bundle makes its interface, which
				// stays when the last port leaves.
				Container("channel-group", "channel-group {id} mode {mode}", Overwrites(), Notes(channelNotes),
					Leaf("id", "", Uint(1, 48)),
					Leaf("mode", "", Enum("active", "passive", "on", "auto", "desirable")),
				),
				portSpanningTree(),
				Container("dhcp-snooping", "", Flag("trust", "ip dhcp snooping trust")),
			},
		)...),
		List("vlan", "interface {name}", "name", FixedWhen(isVlan1), Sorted(), Prompt(promptIf),
			Leaf("name", "", VlanName),
			description(),
			Container("ip", "",
				// Printed as "no ip address" where the interface has none.
				Leaf("address", "ip address {}", IPv4Interface, Overwrites(), Unset("no ip address")),
			),
			Flag("shutdown", "shutdown"),
		),
	)
}

// join is the items of a node from several lists.
func join(items ...[]any) []any {
	var out []any
	for _, i := range items {
		out = append(out, i...)
	}
	return out
}

func isVlan1(entry Tree) bool { return entry["name"] == "Vlan1" }

func description() *Node {
	return Leaf("description", "description {}", Text, Overwrites())
}

// switchport is the lines of a port or a bundle as a port of VLANs. The
// switch prints no line for VLAN 1 as the access or native VLAN, nor for
// the mode "dynamic auto". It prints a list of allowed VLANs of more than
// 79 characters a line on lines that go on with "add".
func switchport() []any {
	return []any{Container("switchport", "", join(
		[]any{Leaf("access-vlan", "switchport access vlan {}", VlanID, Overwrites(), Unprinted(defaultVLAN), Admits(knownVLAN))},
		trunkVLANs(),
		[]any{
			Leaf("mode", "switchport mode {}", Enum("access", modeTrunk, "dynamic auto", "dynamic desirable"), Overwrites(),
				Unprinted("dynamic auto")),
			Flag("nonegotiate", "switchport nonegotiate"),
			Leaf("voice-vlan", "switchport voice vlan {}", Union(VlanID, Enum("dot1p", "none", "untagged")), Overwrites(),
				Admits(knownVLAN)),
			// The switch prints no line for one address, the most a port
			// learns by default.
			Container("port-security", "",
				Leaf("maximum", "switchport port-security maximum {}", Uint(1, 5120), Overwrites(), Unprinted("1")),
				Flag("enable", "switchport port-security"),
			),
		},
	)...)}
}

// modeTrunk is the mode of a port that carries VLANs with their tags.
const modeTrunk = "trunk"

// trunkVLANs is the VLANs of a trunk, which a port and an interface
// template print alike.
func trunkVLANs() []any {
	return []any{
		LeafList("trunk-allowed-vlan", "switchport trunk allowed vlan {*}", VlanID, Ranged(vlans), Overwrites(),
			Remove("no switchport trunk allowed vlan"), Wrapped(trunkWidth, "switchport trunk allowed vlan add {*}")),
		Leaf("trunk-native-vlan", "switchport trunk native vlan {}", VlanID, Overwrites(), Unprinted(defaultVLAN)),
	}
}

// template is the interface templates by name: lines of a port under a
// name, which a port takes on where a RADIUS server names the template for
// the device on it ("Cisco-AVPair = interface-template-name=<name>"). The
// switch prints a template after "lldp run" and before the interfaces, its
// lines as a port prints them, and keeps one without lines. The templates
// it is built with stand in no configuration. Unlike a port, a template
// prints its spanning tree line before those of its VLANs, and warns of
// nothing where it sets portfast.
func template() *Node {
	return List("template", "template {name}", "name", Sorted(), Prompt("config-template"),
		Leaf("name", "", templateName),
		Container("spanning-tree", "",
			Leaf("portfast", "spanning-tree portfast {}", portfast, Overwrites(), Remove("no spanning-tree portfast")),
		),
		Container("switchport", "", join(trunkVLANs(), []any{
			Leaf("mode", "switchport mode {}", Enum("access", modeTrunk), Overwrites()),
		})...),
	)
}

// trunkWidth is the longest line of allowed VLANs the switch prints, the
// blank before it counted.
const trunkWidth = 79

// errPoEAuto refuses the mode the switch has by itself, without a limit:
// it prints no line for it.
var errPoEAuto = errors.New(`"auto" without a limit is how a port is without the line: leave it out`)

// powerInline is PoE of a port: off, on with what the device asks for up
// to max milliwatts, or with max set aside. Only the ports with PoE take
// it ("% Invalid input" on GigabitEthernet0/9 of a WS-C3560CX-8PC-S), and
// "no power inline" alone is "% Incomplete command.".
func powerInline() *Node {
	return Container("power-inline", "power inline {mode} [max {max}]", Overwrites(),
		Admits(func(_ *Node, _, _ Tree, value any) error {
			line := value.(Tree)
			if _, limited := line["max"]; line["mode"] == "auto" && !limited {
				return errPoEAuto
			}
			return nil
		}),
		Leaf("mode", "", Enum("auto", "never", "static")),
		Leaf("max", "", Uint(4000, 30000)),
	)
}

// authentication is the access control of a port, by 802.1X or by the
// address of the device. The switch prints no line for the host mode
// "single-host" nor for a reauthentication after 3600 seconds.
func authentication() *Node {
	methods := Enum("dot1x", "mab", "webauth")
	return Container("authentication", "",
		Leaf("event-fail-action", "authentication event fail action {}", Text, Overwrites()),
		// While no RADIUS server answers, a port lets devices into a VLAN
		// and phones into the voice VLAN; once one answers again, it has
		// them sign in anew. The switch prints a blank after the last.
		Leaf("event-server-dead-vlan", "authentication event server dead action authorize vlan {}", VlanID, Overwrites()),
		Flag("event-server-dead-voice", "authentication event server dead action authorize voice"),
		Flag("event-server-alive-reinitialize", "authentication event server alive action reinitialize"),
		Leaf("host-mode", "authentication host-mode {}", Enum("single-host", "multi-auth", "multi-domain", "multi-host"),
			Overwrites(), Unprinted("single-host")),
		// A port that is open forwards before a device has signed in.
		Flag("open", "authentication open"),
		LeafList("order", "authentication order {*}", methods, Overwrites(), Remove("no authentication order")),
		LeafList("priority", "authentication priority {*}", methods, Overwrites(), Remove("no authentication priority")),
		Leaf("port-control", "authentication port-control {}", Enum("auto", "force-authorized", "force-unauthorized"), Overwrites()),
		Flag("periodic", "authentication periodic"),
		Leaf("timer-reauthenticate", "authentication timer reauthenticate {}", Union(Uint(1, 65535), Enum("server")), Overwrites(),
			Unprinted("3600")),
		Leaf("violation", "authentication violation {}", Enum("protect", "replace", "restrict", "shutdown"), Overwrites(),
			Unprinted("shutdown")),
	)
}

// stormControl is the share of the traffic of a kind a port lets through,
// in percent, printed with two digits after the point.
func stormControl() *Node {
	return Container("storm-control", "",
		List("level", "storm-control {traffic} level {level}", "traffic", Sorted(), Overwrites(), Remove("no storm-control {traffic} level"),
			Leaf("traffic", "", Enum("broadcast", "multicast", "unicast")),
			Leaf("level", "", Decimal(2)),
		),
		Leaf("action", "storm-control action {}", Enum("shutdown", "trap"), Overwrites()),
	)
}

// portfast is how a port or a template takes part in the spanning tree from
// the moment its link comes up.
var portfast = Enum("edge", "edge trunk", "disable", "network")

// portSpanningTree: the switch prints "portfast" typed alone as "portfast
// edge", and answers it with a warning of several lines.
func portSpanningTree() *Node {
	return Container("spanning-tree", "",
		Leaf("portfast", "spanning-tree portfast {}", portfast, Overwrites(),
			Remove("no spanning-tree portfast"), Notes(portfastNotes)),
		// A port that filters sends no BPDU and drops the ones it gets:
		// it takes no part in the spanning tree.
		Leaf("bpdufilter", "spanning-tree bpdufilter {}", Enum("enable", "disable"), Overwrites()),
		Leaf("bpduguard", "spanning-tree bpduguard {}", Enum("enable", "disable"), Overwrites()),
		Leaf("guard", "spanning-tree guard {}", Enum("root", "loop", "none"), Overwrites()),
	)
}
