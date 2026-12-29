package ios

import (
	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

// The lines of NetFlow and of SPAN stand as Cisco's Consolidated Platform
// Configuration Guide for 15.2(7)Ex types them: no capture shows them.

// flow is NetFlow Lite: records of the fields of a flow, exporters that
// send NetFlow v9 over UDP, and monitors that join a record to exporters
// and that a port takes for the packets it receives.
func flow() *Node {
	return Container("flow", "",
		List("record", "flow record {name}", "name", Prompt("config-flow-record"), typed,
			Leaf("name", "", String),
			description(),
			// "ipv4 source address", "transport destination-port"; the keys
			// of a flow.
			LeafList("match", "match {}", Text, PerLine()),
			// "counter bytes long", "interface input"; the fields a flow
			// counts or holds beside its keys.
			LeafList("collect", "collect {}", Text, PerLine()),
		),
		// An exporter sends to one destination, NetFlow v9 alone.
		List("exporter", "flow exporter {name}", "name", Prompt("config-flow-exporter"), typed,
			Leaf("name", "", String),
			description(),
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
		// The switch takes no change of a monitor that a port holds.
		List("monitor", "flow monitor {name}", "name", Prompt("config-flow-monitor"), typed,
			Leaf("name", "", String),
			description(),
			LeafList("exporter", "exporter {}", String, PerLine()),
			Container("cache", "",
				Leaf("timeout-active", "cache timeout active {}", Uint(1, 604800), Overwrites()),
				Leaf("timeout-inactive", "cache timeout inactive {}", Uint(1, 604800), Overwrites()),
			),
			Leaf("record", "record {}", String, Overwrites()),
		),
	)
}

// sampler is a sampler of the packets a monitor takes: one of 32 to 1022.
// The switch has four in hardware; a random one serves every port that
// names it, a deterministic one takes one of the four per port.
func sampler() *Node {
	return List("sampler", "sampler {name}", "name", Prompt("config-sampler"), typed,
		Leaf("name", "", String),
		description(),
		Container("mode", "mode {kind} 1 out-of {window}", Overwrites(),
			Leaf("kind", "", Enum("deterministic", "random")),
			Leaf("window", "", Uint(32, 1022)),
		),
	)
}

// portFlowMonitor is the monitor of the packets a port receives, with its
// sampler: one monitor a port, and NetFlow Lite samples every one.
func portFlowMonitor() *Node {
	return Container("flow-monitor-input", "ip flow monitor {monitor} sampler {sampler} input", typed,
		Leaf("monitor", "", String),
		Leaf("sampler", "", String),
	)
}

// monitorSessions are SPAN sessions that send what ports carry to a
// remote SPAN VLAN, which trunks carry to the port of an analyser on
// another switch. The switch prints a session's ports shortened and as
// runs, "Gi0/1 - 8", followed by "rx" or "tx" where the session takes one
// direction alone; the source is those words.
func monitorSessions() *Node {
	session := Uint(1, 66)
	return Container("monitor", "",
		List("session-source", "monitor session {session} source interface {interfaces*}", "session", typed,
			Leaf("session", "", session),
			LeafList("interfaces", "", String),
		),
		List("session-destination", "monitor session {session} destination remote vlan {vlan}", "session", Overwrites(), typed,
			Leaf("session", "", session),
			Leaf("vlan", "", VlanID),
		),
	)
}
