package state

import (
	"errors"
	"slices"
	"testing"

	"github.com/uubk/gnxi-kit/v2/cli/oper"
	"github.com/uubk/gnxi-kit/v2/cli/oper/opertest"
)

func TestInterfaces(t *testing.T) {
	q := configured()
	tree, skipped := opertest.Read(t, areaNamed(t, "interfaces"), q, nil)
	if len(skipped) > 0 {
		t.Errorf("skipped %q", skipped)
	}
	if want := []string{showInterfaces, showEtherchannel, showIfIndex}; !slices.Equal(q.asked, want) {
		t.Errorf("asked %q, want %q", q.asked, want)
	}
	const up, off, lag, svi = "interface | name=GigabitEthernet0/10 | ", "interface | name=GigabitEthernet0/4 | ",
		"interface | name=Port-channel1 | ", "interface | name=Vlan30 | "
	opertest.Want(t, tree, map[string]string{
		"interface": `"16 entries"`,

		up + "type":                             `"ethernet"`,
		up + "if-index":                         `"10110"`,
		off + "if-index":                        `"10104"`,
		lag + "if-index":                        `"5001"`,
		svi + "if-index":                        `"30"`,
		up + "admin-state":                      `"up"`,
		up + "oper-state":                       `"up"`,
		up + "link-state":                       `"connected"`,
		up + "mac":                              `"0000.5e00.530b"`,
		up + "mtu":                              `"1500"`,
		up + "speed":                            `"1G"`,
		up + "duplex":                           `"full"`,
		up + "media-type":                       `"10/100/1000BaseTX"`,
		up + "description":                      `null`,
		up + "counters | rx-packets":            `"19665"`,
		up + "counters | rx-bytes":              `"1416145"`,
		up + "counters | rx-broadcast-packets":  `"34"`,
		up + "counters | rx-multicast-packets":  `"22"`,
		up + "counters | rx-crc-errors":         `"0"`,
		up + "counters | tx-packets":            `"20498"`,
		up + "counters | tx-bytes":              `"2585923"`,
		up + "counters | tx-collisions":         `"0"`,
		up + "rates | rx-bits-per-second":       `"2000"`,
		up + "rates | tx-packets-per-second":    `"4"`,
		off + "admin-state":                     `"down"`,
		off + "oper-state":                      `"down"`,
		off + "link-state":                      `"disabled"`,
		off + "description":                     `"disabled port"`,
		off + "speed":                           `null`,
		off + "duplex":                          `null`,
		lag + "type":                            `"port-channel"`,
		lag + "description":                     `"lag to core"`,
		svi + "type":                            `"vlan"`,
		svi + "admin-state":                     `"up"`,
		svi + "oper-state":                      `"down"`,
		svi + "description":                     `"iot gateway"`,
		svi + "link-state":                      `null`,
		"interface | name=Vlan40 | admin-state": `"down"`,
		"lag":                                   `"1 entries"`,
		"lag | name=Port-channel1 | protocol":   `"lacp"`,
		"lag | name=Port-channel1 | in-use":     `false`,
		"lag | name=Port-channel1 | port":       `"2 entries"`,
		"lag | name=Port-channel1 | port | name=GigabitEthernet0/6 | bundled": `false`,
		"lag | name=Port-channel1 | port | name=GigabitEthernet0/6 | flags":   `"D"`,
	})
}

func TestLLDP(t *testing.T) {
	tree, skipped := opertest.Read(t, areaNamed(t, "lldp"), &fixtures{sets: []string{"live"}}, nil)
	if len(skipped) > 0 {
		t.Errorf("skipped %q", skipped)
	}
	const n = "interface | name=GigabitEthernet0/10 | neighbor | name=core.example.test | "
	opertest.Want(t, tree, map[string]string{
		"interface":                              `"1 entries"`,
		n + "chassis-id":                         `"0000.5e00.5301"`,
		n + "port-id":                            `"eth0"`,
		n + "port-descr":                         `"uplink to sw-exampleCo-access"`,
		n + "chassis-descr":                      `"Test neighbour 1.0 on a laptop"`,
		n + "mgmt-ip":                            `["192.0.2.1"]`,
		n + "capability":                         `"2 entries"`,
		n + "capability | type=Bridge | enabled": `false`,
		n + "capability | type=Router | enabled": `true`,
	})

	// No neighbour: "Total entries displayed: 0".
	tree, skipped = opertest.Read(t, areaNamed(t, "lldp"), &fixtures{sets: []string{"configured"}}, nil)
	if len(tree) != 0 || len(skipped) > 0 {
		t.Errorf("without a neighbour: %v, skipped %q", tree, skipped)
	}
	// "% LLDP is not enabled".
	if _, _, err := areaNamed(t, "lldp").Read(t.Context(), base(), nil); !errors.Is(err, oper.ErrUnconfigured) {
		t.Errorf("without lldp run: %v, want %v", err, oper.ErrUnconfigured)
	}
}

func TestPoE(t *testing.T) {
	tree, skipped := opertest.Read(t, areaNamed(t, "poe"), configured(), nil)
	if len(skipped) > 0 {
		t.Errorf("skipped %q", skipped)
	}
	opertest.Want(t, tree, map[string]string{
		"capacity": `"240000"`,
		"used":     `"15400"`,
		"free":     `"224600"`,
		"port":     `"8 entries"`,
		"port | name=GigabitEthernet0/3 | admin-state": `"static"`,
		"port | name=GigabitEthernet0/3 | oper-state":  `"off"`,
		"port | name=GigabitEthernet0/3 | consumed":    `"15400"`,
		"port | name=GigabitEthernet0/3 | maximum":     `"15400"`,
		"port | name=GigabitEthernet0/3 | pd-type":     `null`,
		"port | name=GigabitEthernet0/4 | admin-state": `"off"`,
		"port | name=GigabitEthernet0/8 | maximum":     `"30000"`,
	})
}

func TestMACTable(t *testing.T) {
	tree, skipped := opertest.Read(t, areaNamed(t, "mac"), configured(), nil)
	if len(skipped) > 0 {
		t.Errorf("skipped %q", skipped)
	}
	opertest.Want(t, tree, map[string]string{
		"total-entries":                     `"22"`,
		"truncated":                         `false`,
		"entry":                             `"1 entries"`,
		"entry | mac=0000.5e00.530e | vlan": `"1"`,
		"entry | mac=0000.5e00.530e | port": `["GigabitEthernet0/10"]`,
		"entry | mac=0000.5e00.530e | type": `"dynamic"`,
	})

	var b builder
	if tree := b.macTable(" 1 0000.5e00.5301 DYNAMIC Gi0/1\n 1 0000.5e00.5302 DYNAMIC Gi0/2\n", 1); tree["truncated"] != true {
		t.Errorf("above the most entries: %v", tree)
	}
}

func TestHardware(t *testing.T) {
	q := configured()
	tree, skipped := opertest.Read(t, areaNamed(t, "hardware"), q, nil)
	if len(skipped) > 0 {
		t.Errorf("skipped %q", skipped)
	}
	const u = "unit | id=1 | "
	opertest.Want(t, tree, map[string]string{
		"model":                            `"WS-C3560CX-8PC-S"`,
		"started":                          `"16:12:48 UTC Wed Dec 23 2026"`,
		"restart-reason":                   `"power-on"`,
		"boot":                             `"flash:/c3560cx-universalk9-mz.152-7.E9.bin"`,
		"cpu | busy-5-sec":                 `"43"`,
		"cpu | busy-60-sec":                `"25"`,
		"cpu | busy-300-sec":               `"23"`,
		u + "model":                        `"WS-C3560CX-8PC-S"`,
		u + "mac":                          `"0000.5e00.530f"`,
		u + "image":                        `"C3560CX-UNIVERSALK9-M"`,
		u + "version":                      `"15.2(7)E9"`,
		u + "serial":                       `"ABC1234D567"`,
		u + "license":                      `"ipservices"`,
		u + "uptime":                       `"240"`,
		u + "memory | total":               `"536870912"`,
		u + "memory | dynamic-total":       `"368446100"`,
		u + "memory | dynamic-free":        `"312656452"`,
		u + "memory | used":                `"15"`,
		u + "power-supply | id=1 | status": `"ok"`,
		u + "power-supply | id=1 | type":   `"Built-in"`,
		u + "fan":                          `null`,
		u + "temperature | sensor=system | current":  `"42.0"`,
		u + "temperature | sensor=system | state":    `"green"`,
		u + "temperature | sensor=system | warning":  `"89.0"`,
		u + "temperature | sensor=system | shutdown": `"96.0"`,
	})
}

func TestUptime(t *testing.T) {
	for text, want := range map[string]int{
		"4 minutes":                               240,
		"1 hour, 2 minutes":                       3720,
		"2 weeks, 3 days, 4 hours, 5 minutes":     (17*24+4)*3600 + 300,
		"1 year, 1 week, 1 day, 1 hour, 1 minute": (365+8)*86400 + 3660,
	} {
		if d, ok := seconds(text); !ok || int(d.Seconds()) != want {
			t.Errorf("%q: %v, want %d s", text, d, want)
		}
	}
}

func TestVLANs(t *testing.T) {
	tree, skipped := opertest.Read(t, areaNamed(t, "vlans"), configured(), nil)
	if len(skipped) > 0 {
		t.Errorf("skipped %q", skipped)
	}
	opertest.Want(t, tree, map[string]string{
		"vlan":                    `"12 entries"`,
		"vlan | id=1 | name":      `"default"`,
		"vlan | id=1 | status":    `"active"`,
		"vlan | id=1 | port":      `["GigabitEthernet0/3","GigabitEthernet0/4","GigabitEthernet0/5","GigabitEthernet0/6","GigabitEthernet0/7","GigabitEthernet0/8","GigabitEthernet0/9","GigabitEthernet0/10","GigabitEthernet0/11","GigabitEthernet0/12"]`,
		"vlan | id=30 | name":     `"iot"`,
		"vlan | id=30 | port":     `["GigabitEthernet0/2"]`,
		"vlan | id=40 | port":     `null`,
		"vlan | id=1002 | status": `"act/unsup"`,
	})

	// The ports of a VLAN go on below their column.
	var b builder
	got := b.vlans("VLAN Name                             Status    Ports\n" +
		"---- -------------------------------- --------- -------------------------------\n" +
		"1    default                          active    Gi0/1, Gi0/2\n" +
		"                                                Gi0/3\n")
	if ports, _ := got[0][nodePort].([]string); len(got) != 1 || !slices.Equal(ports, []string{"GigabitEthernet0/1", "GigabitEthernet0/2", "GigabitEthernet0/3"}) {
		t.Errorf("ports on a second line: %v", got)
	}
}

func TestSpanningTree(t *testing.T) {
	tree, skipped := opertest.Read(t, areaNamed(t, "stp"), configured(), nil)
	if len(skipped) > 0 {
		t.Errorf("skipped %q", skipped)
	}
	const v, p = "vlan | id=1 | ", "vlan | id=1 | port | name=GigabitEthernet0/10 | "
	opertest.Want(t, tree, map[string]string{
		v + "protocol":        `"rstp"`,
		v + "root":            `true`,
		v + "root-priority":   `"32769"`,
		v + "root-address":    `"0000.5e00.530f"`,
		v + "root-cost":       `"0"`,
		v + "root-port":       `null`,
		v + "bridge-priority": `"32769"`,
		v + "bridge-address":  `"0000.5e00.530f"`,
		v + "hello-time":      `"2"`,
		v + "max-age":         `"20"`,
		v + "forward-delay":   `"15"`,
		p + "role":            `"designated"`,
		p + "state":           `"forwarding"`,
		p + "path-cost":       `"4"`,
		p + "priority":        `"128"`,
		p + "type":            `"P2p"`,
	})
}

func TestSystem(t *testing.T) {
	tree, skipped := opertest.Read(t, areaNamed(t, "system"), configured(), nil)
	if len(skipped) > 0 {
		t.Errorf("skipped %q", skipped)
	}
	opertest.Want(t, tree, map[string]string{
		"ntp":                                       `"2 entries"`,
		"ntp | address=192.0.2.9 | configured":      `true`,
		"ntp | address=192.0.2.9 | status":          `null`,
		"ntp | address=192.0.2.9 | stratum":         `"16"`,
		"ntp | address=192.0.2.9 | poll":            `"64"`,
		"ntp | address=192.0.2.9 | reach":           `"0"`,
		"ntp | address=192.0.2.9 | reference-clock": `".INIT."`,
		"session":                        `"2 entries"`,
		"session | line=vty-1 | own":     `true`,
		"session | line=vty-1 | user":    `"infra"`,
		"session | line=vty-1 | address": `"192.0.2.1"`,
		"session | line=vty-1 | id":      `"2"`,
		"session | line=vty-0 | own":     `false`,
		"session | line=vty-0 | idle":    `"00:00:07"`,
	})
}

// A command the switch does not know leaves its area out.
func TestUnknownCommand(t *testing.T) {
	none := &fixtures{}
	for _, a := range Areas(Options{}) {
		if _, _, err := a.Read(t.Context(), none, nil); !errors.Is(err, oper.ErrUnsupported) {
			t.Errorf("%s: %v, want %v", a.Name, err, oper.ErrUnsupported)
		}
	}
}

func TestLongName(t *testing.T) {
	for short, want := range map[string]string{
		"Gi0/1": "GigabitEthernet0/1", "Gi1/0/24": "GigabitEthernet1/0/24", "Te1/1/1": "TenGigabitEthernet1/1/1",
		"Fa0/3": "FastEthernet0/3", "Po12": "Port-channel12", "Vl30": "Vlan30", "CPU": "CPU", "GigabitEthernet0/2": "GigabitEthernet0/2",
	} {
		if got := longName(short); got != want {
			t.Errorf("longName(%q) = %q, want %q", short, got, want)
		}
	}
}
