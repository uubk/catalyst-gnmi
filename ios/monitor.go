package ios

import (
	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

// A WS-C3560CX-8PC-S on 15.2(7)E9 took and printed the lines of NetFlow
// and of SPAN below; those marked typed stand as Cisco's guide for
// 15.2(7)Ex types them.

// flow is NetFlow Lite: records of the fields of a flow, exporters that
// send NetFlow v9 over UDP, and monitors that join a record to exporters
// and that a port takes for the packets it receives.
func flow() *Node {
	return Container("flow", "",
		List("record", "flow record {name}", "name", Prompt("config-flow-record"),
			Leaf("name", "", String),
			typedDescription(),
			// "ipv4 source address", "transport destination-port"; the keys
			// of a flow. The switch prints them in an order of its own, the
			// protocol before the addresses, and takes no interface as one.
			LeafList("match", "match {}", Text, PerLine()),
			// "counter bytes long", "interface input"; the fields a flow
			// counts or holds beside its keys.
			LeafList("collect", "collect {}", Text, PerLine()),
		),
		// An exporter sends to one destination, NetFlow v9 alone.
		List("exporter", "flow exporter {name}", "name", Prompt("config-flow-exporter"),
			Leaf("name", "", String),
			typedDescription(),
			Leaf("destination", "destination {}", IPv4, Overwrites()),
			// The interface whose address the datagrams come from.
			Leaf("source", "source {}", VlanName, Overwrites()),
			Leaf("transport-udp", "transport udp {}", uint16Type, Overwrites()),
			Leaf("template-data-timeout", "template data timeout {}", Uint(1, 86400), Overwrites()),
			// The table of the samplers, which tells a collector how many
			// packets one sampled stands for.
			Container("option", "",
				Container("sampler-table", "option sampler-table [timeout {timeout}]", Overwrites(),
					Leaf("timeout", "", Uint(1, 86400)),
				),
			),
		),
		// The switch takes no change of a record a monitor holds, nor of a
		// monitor a port holds: "Flow Record is in use. Remove from all
		// clients before editing."
		List("monitor", "flow monitor {name}", "name", Prompt("config-flow-monitor"),
			Leaf("name", "", String),
			typedDescription(),
			LeafList("exporter", "exporter {}", String, PerLine()),
			Container("cache", "",
				Leaf("timeout-active", "cache timeout active {}", Uint(1, 604800), Overwrites()),
				Leaf("timeout-inactive", "cache timeout inactive {}", Uint(1, 604800), Overwrites(), typed),
			),
			Leaf("record", "record {}", String, Overwrites()),
		),
	)
}

// sampler is a sampler of the packets a monitor takes: one of 32 to 1022.
// The switch has four in hardware; a random one serves every port that
// names it, a deterministic one takes one of the four per port.
func sampler() *Node {
	return List("sampler", "sampler {name}", "name", Prompt("config-sampler"),
		Leaf("name", "", String),
		typedDescription(),
		Container("mode", "mode {kind} 1 out-of {window}", Overwrites(),
			Leaf("kind", "", Enum("deterministic", "random")),
			Leaf("window", "", Uint(32, 1022)),
		),
	)
}

// portFlowMonitor is the monitor of the packets a port receives, with its
// sampler: one monitor a port, and NetFlow Lite samples every one.
func portFlowMonitor() *Node {
	return Container("flow-monitor-input", "ip flow monitor {monitor} sampler {sampler} input",
		Leaf("monitor", "", String),
		Leaf("sampler", "", String),
	)
}

// monitorSessions are SPAN sessions that send what ports carry to a
// remote SPAN VLAN, which trunks carry to the port of an analyser on
// another switch. The switch prints them after the lines of the terminals,
// a session's ports shortened as typed, "Gi0/11", and its destination
// with a blank after it. A range of ports, "Gi0/1 - 8", and "rx" or "tx"
// for one direction alone stand as Cisco types them; the source is those
// words.
func monitorSessions() *Node {
	session := Uint(1, 66)
	return Container("monitor", "",
		List("session-source", "monitor session {session} source interface {interfaces*}", "session",
			Leaf("session", "", session),
			LeafList("interfaces", "", String),
		),
		List("session-destination", "monitor session {session} destination remote vlan {vlan}", "session", Overwrites(),
			Leaf("session", "", session),
			Leaf("vlan", "", VlanID),
		),
	)
}

// typedDescription is the description of a block of NetFlow, which no
// capture shows.
func typedDescription() *Node {
	return Leaf("description", "description {}", Text, Overwrites(), typed)
}
