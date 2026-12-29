package ios

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"

	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

// The VLANs the switch always has and prints no line for: the default
// VLAN, and those of Token Ring and FDDI.
const (
	defaultVLAN   = "1"
	firstReserved = 1002
	lastReserved  = 1005
)

// vlan is the VLANs of a switch in VTP mode transparent or off, which
// keeps them in the configuration. VLANs without a name print together,
// neighbours as a range and with a blank after the line: "vlan 60-61",
// "vlan 63,65"; one with a name ends the line before it. A VLAN is made
// when its block is left. The switch takes the removal of a VLAN it lacks.
func vlan() *Node {
	return Container("vlan", "",
		vlanConfiguration(),
		// Printed always.
		Leaf("internal-allocation-policy", "vlan internal allocation policy {}", Enum("ascending", "descending"), ReadOnly()),
		List("vlan", "vlan {id}", "id", Runs(vlanRuns), Sorted(), Prompt("config-vlan"), Admits(configuredVLAN),
			Leaf("id", "", VlanID),
			Leaf("name", "name {}", String, Overwrites()),
			// A VLAN that carries what SPAN sessions send: the switch
			// learns no address in it.
			Flag("remote-span", "remote-span", typed),
		),
	)
}

// configuredVLAN refuses the VLANs the switch has by itself: it takes
// their line and prints none.
func configuredVLAN(_ *Node, _, _ Tree, value any) error {
	id, _ := value.(Tree)["id"].(string)
	if n, _ := strconv.Atoi(id); id == defaultVLAN || n >= firstReserved && n <= lastReserved {
		return fmt.Errorf("VLAN %s is always there: the switch prints no line for it", id)
	}
	return nil
}

// knownVLAN refuses a VLAN of a port that the configuration lacks. The
// switch makes one where an access or voice VLAN names it ("% Access VLAN
// does not exist. Creating vlan 70"), so that the configuration would hold
// a VLAN nobody asked for.
func knownVLAN(_ *Node, top, _ Tree, value any) error {
	id, ok := value.(string)
	if _, err := strconv.Atoi(id); !ok || err != nil || id == defaultVLAN {
		return nil
	}
	holder, _ := top["vlan"].(Tree)
	entries, _ := holder["vlan"].([]Tree)
	if !slices.ContainsFunc(entries, func(e Tree) bool { return e["id"] == id }) {
		return fmt.Errorf("VLAN %s is not configured", id)
	}
	return nil
}

// portfastNotes are what the switch prints where portfast is set for all
// ports: "%Warning: this command enables portfast by default on all
// interfaces. You", and two lines more. A port warns of the hosts it may
// face and, in 15.2(7)E on a WS-C3560CX-8PC-S, ends with "%Portfast has
// been configured on GigabitEthernet0/1 but will only" and "have effect when
// the interface is in a non-trunking mode.".
var portfastNotes = Note{
	Lines: []*regexp.Regexp{
		regexp.MustCompile(`^%Warning: (this command enables portfast|portfast should only be enabled)`),
		regexp.MustCompile(`^(should now disable portfast|switches and bridges as they|host\. Connecting hubs|interface +when portfast is enabled|Use with CAUTION)`),
		regexp.MustCompile(`^%Portfast has been configured on `),
		regexp.MustCompile(`^(but will only )?have effect when the interface is in a non-trunking mode\.$`),
	},
	Print: func(string, Tree) string { return "" },
}

// spanningTree prints the mode and "extend system-id" always.
func spanningTree() *Node {
	return Container("spanning-tree", "",
		Leaf("mode", "spanning-tree mode {}", Enum("pvst", "rapid-pvst", "mst"), Overwrites(),
			AdmitsRemoval(always("the switch always runs a spanning tree mode"))),
		Flag("loopguard-default", "spanning-tree loopguard default", printed),
		Container("portfast", "",
			Flag("edge-default", "spanning-tree portfast edge default", Notes(portfastNotes)),
			Flag("edge-bpduguard-default", "spanning-tree portfast edge bpduguard default"),
			Flag("edge-bpdufilter-default", "spanning-tree portfast edge bpdufilter default", printed),
		),
		Flag("extend-system-id", "spanning-tree extend system-id", ReadOnly()),
		// The VLANs of one priority print on one line.
		List("priority", "spanning-tree vlan {vlan} priority {priority}", "priority",
			Leaf("priority", "", UintStep(0, 61440, 4096)),
			LeafList("vlan", "", VlanID, Ranged(vlans)),
		),
	)
}

// errdisable is the recovery of ports an error disabled.
func errdisable() *Node {
	return Container("errdisable", "",
		LeafList("recovery-cause", "errdisable recovery cause {}", String, PerLine(), Repeats(RepeatTaken)),
		Leaf("recovery-interval", "errdisable recovery interval {}", Uint(30, 86400), Overwrites()),
	)
}
