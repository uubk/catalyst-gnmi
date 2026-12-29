// Package ios is the grammar of the configuration language of IOS 15.2(7)E
// on a Catalyst 3560-CX, and the dialect of its CLI. The order of the nodes
// is the order the switch prints them in.
//
// A node is Captured where a configuration in testdata shows its line. The
// facts in the comments were measured on a WS-C3560CX-8PC-S running
// 15.2(7)E9.
package ios

import (
	"errors"
	"sync"

	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

// Organization is the organization of the YANG modules of this module.
const Organization = "uubk"

// YANGModule names the YANG module of the grammar.
func YANGModule() Module {
	return Module{
		Name:         "catalyst-ios",
		Namespace:    "urn:uubk:catalyst-ios",
		Prefix:       "ios",
		Organization: Organization,
		Description:  "Configuration of Cisco Catalyst switches running IOS 15.2(7)E, shaped like its CLI.",
		Revision:     "2026-12-23",
	}
}

var (
	typed = Evidenced(Typed)
	// printed marks a line known from Cisco's manuals alone: no probe was
	// allowed to type it on a switch in service.
	printed = Evidenced(Printed)
	// hostname is one word without the characters that end it in a prompt,
	// by which the session reads the mode, and without "?", which asks for
	// help.
	hostname   = Pattern("hostname", `[^#>()?\s]+`)
	uint16Type = Uint(1, 0xffff)
	// vlans is how the switch prints the VLANs of a line: "20,30,50-52",
	// two neighbours as "70,71". vlanRuns is how it prints VLANs without a
	// name, two neighbours as "60-61".
	vlans    = CommaRanges{Min: 1, Max: 4094, Run: 3}
	vlanRuns = CommaRanges{Min: 1, Max: 4094}
)

// Grammar returns the compiled grammar, one tree shared by every caller.
func Grammar() *Node { return compiled() }

var compiled = sync.OnceValue(func() *Node {
	root, err := Compile(grammar())
	if err != nil {
		panic(err)
	}
	return root
})

// The switch takes a new value over the old for every line that holds one,
// and takes "no" and the line as it prints it for its removal: its own
// rollback types them so.
func grammar() *Node {
	return Container("ios", "",
		// The trust point and the certificate of the web interface are the
		// switch's own: it prints the certificate in the running
		// configuration and the file that holds it in the saved one.
		Owns("crypto pki "),
		Leaf("version", "version {}", String, ReadOnly()),
		Container("service", "",
			Bool("pad", "service pad", true),
			Container("timestamps", "",
				timestamps("debug"),
				timestamps("log"),
			),
			Flag("password-encryption", "service password-encryption", Unset("no service password-encryption")),
			// Beside the configuration (Beside).
			Bool(nodePasswordRecovery, linePasswordRecovery, true),
		),
		// Keys in type 6, under a master key typed on the console, which
		// the switch never prints.
		Container(nodePassword, "",
			Container(nodeEncryption, "",
				Flag(nodeAES, "password encryption aes", ReadOnly()),
			),
		),
		// Without a name the switch calls itself "Switch", and prints that.
		Leaf("hostname", "hostname {}", hostname, Overwrites(), Host(), AdmitsRemoval(always("a switch has a host name"))),
		// The markers stand around the "boot" lines, of which this switch
		// prints none: it keeps the image to boot outside the configuration.
		Container("boot", "",
			Flag("start-marker", "boot-start-marker", ReadOnly()),
			Flag("end-marker", "boot-end-marker", ReadOnly()),
		),
		logging(),
		Container("enable", "",
			Leaf("secret", "enable secret {}", secret, Secret(secretMask), Overwrites(), Remove("no enable secret")),
		),
		username(),
		aaa(),
		clock(),
		Container(nodeSystem, "", join(systemMTU(), []any{
			// Printed always; another value takes a reload.
			Leaf("mtu-routing", "system mtu routing {}", Uint(1500, 9198), ReadOnly()),
		})...),
		raGuard(),
		vtp(),
		// A device that shows up at another port signs in there, and its
		// session at the first port ends; without the line the switch
		// takes that for a violation.
		Container("authentication", "", Flag("mac-move-permit", "authentication mac-move permit")),
		mab(),
		mkaPolicy(),
		keyChain(),
		archive(),
		Container("dot1x", "", Flag("system-auth-control", "dot1x system-auth-control")),
		spanningTree(),
		errdisable(),
		vlan(),
		// A switch runs CDP unless told not to; "cdp run" stands between
		// the VLANs and "lldp run" where the switch prints its defaults.
		Container("cdp", "", Bool("run", "cdp run", true, printed)),
		Container("lldp", "", Flag("run", "lldp run")),
		flow(),
		sampler(),
		template(),
		interfaces(),
		ip(),
		snmpServer(),
		radius(),
		monitorSessions(),
		banner(),
		lines(),
		ntp(),
	)
}

// always refuses a removal, for a line the switch prints whatever is typed.
func always(why string) func(Tree) error {
	return func(Tree) error { return errors.New(why) }
}

// timestamps is how the lines of a log are stamped: "datetime msec" on a
// switch without configuration.
func timestamps(kind string) *Node {
	return Leaf(kind, "service timestamps "+kind+" {}", Statement("datetime", "uptime"), Overwrites())
}

// logging is printed in two places: the buffer and the console before the
// passwords, the servers after the "ip" lines.
func logging() *Node {
	levels := Enum("emergencies", "alerts", "critical", "errors", "warnings", "notifications", "informational", "debugging")
	return Container("logging", "",
		// "no" before one of these lines turns the buffer, the console or
		// the servers off, and prints so; "default" returns to no line.
		Leaf("buffered", "logging buffered {}", Uint(4096, 2147483647), Overwrites(), Remove("default logging buffered")),
		Leaf("console", "logging console {}", levels, Overwrites(), Remove("default logging console")),
		Leaf("trap", "logging trap {}", levels, Overwrites(), Remove("default logging trap"), PrintedAfter("ip")),
		// The interface whose address the messages come from.
		Leaf("source-interface", "logging source-interface {}", VlanName, Overwrites(), PrintedAfter("ip")),
		LeafList("host", "logging host {}", IPv4, PerLine(), Sorted(), Repeats(RepeatTaken), PrintedAfter("ip")),
	)
}

// mab is how the switch writes the address of a device as the user name
// (attribute 1) of a request by MAB: the hex digits in groups, a separator
// between them. It prints the case of the digits, "lowercase" where none
// was typed.
func mab() *Node {
	return Container("mab", "",
		Container("request-format-attribute-1", "mab request format attribute 1 groupsize {groupsize} separator {separator} [{case}]",
			Overwrites(), Fills(mabCase),
			Leaf("groupsize", "", Enum("1", "2", "4", "12")),
			Leaf("separator", "", Enum("-", ":", ".")),
			Leaf("case", "", Enum(lowerCase, "uppercase")),
		),
	)
}

const lowerCase = "lowercase"

func mabCase(_, format Tree) {
	if _, ok := format["case"]; !ok {
		format["case"] = lowerCase
	}
}

// clock is the time zone, "clock timezone CET 1 0", and the summer time,
// "clock summer-time CEST recurring last Sun Mar 2:00 last Sun Oct 3:00".
func clock() *Node {
	return Container("clock", "",
		Leaf("timezone", "clock timezone {}", Text, Overwrites()),
		Leaf("summer-time", "clock summer-time {}", Text, Overwrites()),
	)
}

// vtp: a switch in VTP server mode, which prints no line, keeps its VLANs
// outside the configuration, where no rollback reaches them. The gateway
// reads the mode and does not set it.
func vtp() *Node {
	return Container("vtp", "",
		Leaf("mode", "vtp mode {}", Enum("transparent", "off", "client"), ReadOnly()),
	)
}

// archive is where the switch keeps the configurations a rollback returns
// to: "configure terminal revert timer" saves one at Path.
func archive() *Node {
	return Container("archive", "archive", Prompt("config-archive"),
		Leaf("path", "path {}", String, Overwrites()),
		Leaf("maximum", "maximum {}", Uint(1, 14), Overwrites(), typed),
	)
}

// ntp prints its servers sorted by address.
func ntp() *Node {
	return Container("ntp", "",
		List("server", "ntp server {address} [prefer {prefer}]", "address", Sorted(), Overwrites(),
			Leaf("address", "", IPv4),
			Flag("prefer", ""),
		),
	)
}
