package ios

import (
	"regexp"

	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

// querierNote is what the querier prints where a VLAN has no address to
// ask from: "IGMP Querier function cannot be operationally enabled on some
// VLANs because the required conditions have not been met."
var querierNote = Note{
	Lines: []*regexp.Regexp{regexp.MustCompile(`^IGMP Querier function cannot be operationally enabled on some VLANs because the required conditions have not been met\.$`)},
	Print: func(string, Tree) string { return "" },
}

// igmp is IGMP snooping of all VLANs: how long the switch waits for
// another member after a leave, in milliseconds, and the querier, which
// asks for the members where no router does. The switch prints the lines
// after the names of "ip", the querier itself last, and no line for 1000
// ms, version 2, a query every 60 s, 10 s to answer and 120 s without
// another querier. It prints the address with blanks up to 15 characters.
// Snooping is on in every VLAN unless a line turns it off for one.
func igmp() *Node {
	return Container("igmp", "", PrintedAfter("system"),
		Container("snooping", "",
			LeafList("off-vlan", "no ip igmp snooping vlan {}", VlanID, PerLine(), Sorted(), Remove("ip igmp snooping vlan {}"), Evidenced(Typed)),
			Leaf("last-member-query-interval", "ip igmp snooping last-member-query-interval {}", Uint(100, 32767), Overwrites(),
				Unprinted("1000"), Remove("no ip igmp snooping last-member-query-interval")),
			Container("querier", "",
				Leaf("version", "ip igmp snooping querier version {}", Enum("1", "2"), Overwrites(), Unprinted("2"),
					Remove("no ip igmp snooping querier version")),
				Leaf("address", "ip igmp snooping querier address {}", IPv4, Overwrites(),
					Remove("no ip igmp snooping querier address")),
				Leaf("query-interval", "ip igmp snooping querier query-interval {}", Uint(1, 18000), Overwrites(), Unprinted("60"),
					Remove("no ip igmp snooping querier query-interval")),
				Leaf("max-response-time", "ip igmp snooping querier max-response-time {}", Uint(1, 25), Overwrites(), Unprinted("10"),
					Remove("no ip igmp snooping querier max-response-time")),
				Leaf("timer-expiry", "ip igmp snooping querier timer expiry {}", Uint(60, 300), Overwrites(), Unprinted("120"),
					Remove("no ip igmp snooping querier timer expiry")),
				Flag("enable", "ip igmp snooping querier", Notes(querierNote)),
			),
		),
	)
}
