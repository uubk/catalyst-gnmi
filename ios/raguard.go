package ios

import (
	"fmt"

	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

// The RA guard drops the router advertisements of IPv6 that a port must
// not send. A policy tells what the device at a port is and what its
// advertisements may say; a port without a policy lets them all pass.

// raGuard is the policies of the RA guard by name, which the switch prints
// in the order of their names, after the "ip" lines before the VTP mode.
// It prints no line for the role "host", and a blank after a hop limit.
func raGuard() *Node {
	flag := Enum("on", "off")
	return Container("ipv6", "",
		Container("nd", "",
			Container("raguard", "",
				List("policy", "ipv6 nd raguard policy {name}", "name", Sorted(), Prompt("config-nd-raguard"),
					Leaf("name", "", String),
					Flag("trusted-port", "trusted-port"),
					Leaf("device-role", "device-role {}", Enum("host", "monitor", "router", "switch"), Overwrites(),
						Unprinted("host"), Remove("no device-role")),
					Container("hop-limit", "",
						Leaf("minimum", "hop-limit minimum {}", Uint(1, 255), Overwrites(), Remove("no hop-limit minimum")),
						Leaf("maximum", "hop-limit maximum {}", Uint(1, 255), Overwrites(), Remove("no hop-limit maximum")),
					),
					Leaf("managed-config-flag", "managed-config-flag {}", flag, Overwrites(), Remove("no managed-config-flag")),
					Leaf("other-config-flag", "other-config-flag {}", flag, Overwrites(), Remove("no other-config-flag")),
					Leaf("router-preference-maximum", "router-preference maximum {}", Enum("high", "low", "medium"), Overwrites(),
						Remove("no router-preference maximum")),
				),
			),
		),
	)
}

// portRAGuard is the RA guard of a port: on with the policy named, or
// without a name with that of the switch, for a host. One line takes the
// place of the other. The policy must be there: "% Policy x not configured
// for feature RA guard".
func portRAGuard() *Node {
	return Container("ipv6", "",
		Container("nd", "",
			Container("raguard", "ipv6 nd raguard [attach-policy {policy}]", Overwrites(), Admits(guardOfPort),
				Leaf("policy", "", String),
			),
		),
	)
}

// vlanConfiguration is what a VLAN holds beside its name: the policy of
// the RA guard for all its ports. The switch prints the VLANs of the same
// content as one block, "vlan configuration 2-3,5,9", and none for a VLAN
// without content.
//
// A second policy does not take the place of the first, as it does at a
// port: the VLAN then has both, so the first is removed before. After a
// policy was removed from a VLAN or typed again, the switch prints the
// lines of others with "priority 0", which no line takes.
func vlanConfiguration() *Node {
	return List("configuration", "vlan configuration {id}", "id", Joined(vlanRuns), Sorted(), Content(), Prompt("config-vlan-config"),
		Leaf("id", "", VlanID),
		Container("ipv6", "",
			Container("nd", "",
				Container("raguard", "ipv6 nd raguard [attach-policy {policy} [priority {priority}]]", Admits(guardOfPort),
					Leaf("policy", "", String),
					Leaf("priority", "", Uint(0, 0), Unprinted("0"), ReadOnly()),
				),
			),
		),
	)
}

func guardOfPort(_ *Node, top, _ Tree, value any) error {
	policy, ok := value.(Tree)["policy"]
	if !ok {
		return nil
	}
	ipv6, _ := top["ipv6"].(Tree)
	nd, _ := ipv6["nd"].(Tree)
	if !named(nd, "raguard", "policy", policy) {
		return fmt.Errorf("RA guard policy %v is not configured", policy)
	}
	return nil
}
