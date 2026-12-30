package ios

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/plan"
	"github.com/uubk/gnxi-kit/v2/cli/session"
)

const (
	nacCapture    = "testdata/c3560cx-access-nac.conf"
	macsecCapture = "testdata/c3560cx-uplink-macsec.conf"
	authorCapture = "testdata/c3560cx-author-snooping.conf"
	deadCapture   = "testdata/c3560cx-dead-server.conf"
	portCapture   = "testdata/c3560cx-port-lines.conf"
)

func parsed(t *testing.T, text string) conf.Tree {
	t.Helper()
	tree, unparsed := conf.Parse(Grammar(), body(text))
	if len(unparsed) != 0 {
		t.Fatalf("lines without a command: %v", unparsed)
	}
	return tree
}

func planned(t *testing.T, from, to conf.Tree) []string {
	t.Helper()
	p, err := plan.New(Grammar(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(p.Steps))
	for i, st := range p.Steps {
		lines[i] = st.Line
	}
	return lines
}

// A port takes its policy after its key chain, and the switch prints the
// policy first.
func TestMACsecPortOrder(t *testing.T) {
	without, with := parsed(t, read(t, nacCapture)), parsed(t, read(t, macsecCapture))
	for _, tc := range []struct {
		name     string
		from, to conf.Tree
		first    string
		then     string
	}{
		{"set", without, with, "mka pre-shared-key key-chain uplink", "mka policy uplink"},
		{"removed", with, without, "no mka policy", "no mka pre-shared-key key-chain uplink"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := planned(t, tc.from, tc.to)
			first := slices.Index(lines, tc.first)
			if first < 0 || lines[first+1] != tc.then {
				t.Errorf("%q does not follow %q in\n%s", tc.then, tc.first, strings.Join(lines, "\n"))
			}
		})
	}
}

func TestMACsecRefused(t *testing.T) {
	const (
		portChain = " mka policy plain\n mka pre-shared-key key-chain uplink\n"
		key128    = "   cryptographic-algorithm aes-128-cmac\n   key-string 7 1159485744465E5A537272252A3031271557475152020C0E040C57021A155D5D51\n"
		digits32  = "0123456789abcdef0123456789abcdef"
	)
	capture := read(t, macsecCapture)
	without, with := parsed(t, read(t, nacCapture)), parsed(t, capture)
	for _, tc := range []struct {
		name     string
		from     conf.Tree
		old, new string
		want     string
	}{
		{"policy without key chain", without, portChain, " mka policy plain\n", "needs a pre-shared key chain"},
		{"policy without network-link", without, " macsec network-link\n" + portChain, portChain, "needs macsec network-link"},
		{"policy unknown", without, portChain, " mka policy none\n mka pre-shared-key key-chain uplink\n", "MKA policy none is not configured"},
		{"key chain unknown", without, portChain, " mka policy plain\n mka pre-shared-key key-chain none\n", "key chain none is not configured"},
		{"algorithm of a key", with, key128, "   cryptographic-algorithm aes-256-cmac\n   key-string " + digits32 + digits32 + "\n", "keeps its algorithm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Count(capture, tc.old) != 1 {
				t.Fatalf("%q is not once in %s", tc.old, macsecCapture)
			}
			_, err := plan.New(Grammar(), tc.from, parsed(t, strings.Replace(capture, tc.old, tc.new, 1)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("plan: %v, want an error with %q", err, tc.want)
			}
		})
	}
}

// Snooping goes off in a VLAN with a "no" line and on again without it.
func TestIGMPSnoopingPerVLAN(t *testing.T) {
	text := read(t, nacCapture)
	on, off := parsed(t, text), parsed(t, strings.Replace(text, "\nline con 0\n", "\nno ip igmp snooping vlan 6\nline con 0\n", 1))
	if reflect.DeepEqual(on, off) {
		t.Fatal("the line parses to nothing")
	}
	for _, tc := range []struct {
		name     string
		from, to conf.Tree
		want     string
	}{
		{"off", on, off, "no ip igmp snooping vlan 6"},
		{"on again", off, on, "ip igmp snooping vlan 6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if lines := planned(t, tc.from, tc.to); !slices.Contains(lines, tc.want) {
				t.Errorf("planned %q, want %q among them", lines, tc.want)
			}
		})
	}
	rendered := conf.Render(Grammar(), off)
	if again := parsed(t, rendered); !strings.Contains(conf.Render(Grammar(), again), "no ip igmp snooping vlan 6\n") {
		t.Errorf("the line does not survive parsing:\n%s", rendered)
	}
}

func TestRAGuardRefused(t *testing.T) {
	const (
		capture  = "testdata/c3560cx-raguard-igmp.conf"
		attached = " ipv6 nd raguard attach-policy client\n"
		reason   = "RA guard policy none is not configured"
	)
	text := read(t, capture)
	if strings.Count(text, attached) != 1 {
		t.Fatalf("%q is not once in %s", attached, capture)
	}
	want := parsed(t, strings.Replace(text, attached, " ipv6 nd raguard attach-policy none\n", 1))
	_, err := plan.New(Grammar(), parsed(t, read(t, nacCapture)), want)
	if err == nil || !strings.Contains(err.Error(), reason) {
		t.Errorf("plan: %v, want an error with %q", err, reason)
	}
}

// The lines with a "%" that the switch prints for its own rollback of
// MACsec refuse nothing.
func TestRefusal(t *testing.T) {
	for line, want := range map[string]bool{
		"% Invalid input detected at '^' marker.":                                   true,
		`% Unable to apply MKA Policy "uplink" to this interface (error code = 6).`: true,
		"Rejecting: AES-256 requires a key of 64 hex digits":                        true,
		"% No such key-chain": false,
		"% Active MKA Session on this interface cleared for PSK key-chain: uplink.":     false,
		`% MKA Policy "uplink" may have associated active MKA Sessions.`:                false,
		"% If cipher currently being used is not configured, new SAK will be generated": false,
		"Rollback Done": false,
	} {
		if got := Dialect().ErrorLine(line); got != want {
			t.Errorf("ErrorLine(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestMTULines(t *testing.T) {
	const (
		plain   = "System MTU size is 1500 bytes\nSystem Jumbo MTU size is 1500 bytes\nSystem Alternate MTU size is 1500 bytes\nRouting MTU size is 1500 bytes\n"
		waiting = "System MTU size is 1500 bytes\nOn next reload, System MTU will be 1600 bytes\nSystem Jumbo MTU size is 1500 bytes\n" +
			"On next reload, System Jumbo MTU will be 9198 bytes\nSystem Alternate MTU size is 1500 bytes\nRouting MTU size is 1500 bytes\n"
		inUse     = "System MTU size is 1500 bytes\nSystem Jumbo MTU size is 9198 bytes\nSystem Alternate MTU size is 1500 bytes\nRouting MTU size is 1500 bytes\n"
		returning = "System MTU size is 1500 bytes\nSystem Jumbo MTU size is 9198 bytes\nOn next reload, System Jumbo MTU will be 1500 bytes\n"
	)
	for _, tc := range []struct{ name, shown, want string }{
		{"nothing set", plain, ""},
		{"waiting for a reload", waiting, "system mtu 1600\nsystem mtu jumbo 9198\n"},
		{"in use", inUse, "system mtu jumbo 9198\n"},
		{"taken back, in use until a reload", returning, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := mtuLines(tc.shown)
			if err != nil || got != tc.want {
				t.Errorf("mtuLines = %q, %v; want %q", got, err, tc.want)
			}
			if tree, unparsed := conf.Parse(Grammar(), got); len(unparsed) != 0 || len(tree) != min(len(got), 1) {
				t.Errorf("the lines %q parse to %v, without a command %v", got, tree, unparsed)
			}
		})
	}
	if _, err := mtuLines("% Invalid input detected at '^' marker.\n"); err == nil {
		t.Error("mtuLines takes what is no answer to show system mtu")
	}
}

func TestSNMPUsers(t *testing.T) {
	const (
		user  = "\nUser name: %s\nEngine ID: 800000090300000000000001\nstorage-type: nonvolatile\t active\nAuthentication Protocol: %s\nPrivacy Protocol: %s\nGroup-name: %s\n"
		shown = "the switch said so"
	)
	print := func(users ...[4]string) string {
		var b strings.Builder
		for _, u := range users {
			fmt.Fprintf(&b, user, u[0], u[1], u[2], u[3])
		}
		return b.String()
	}
	refused := errors.New(shown)
	for _, tc := range []struct {
		name, shown string
		err         error
		want        string
		fails       bool
	}{
		{name: "agent off", shown: agentOff + "\n", err: refused},
		{name: "no user"},
		{name: "protocols", shown: print([4]string{"reader", "MD5", "DES", "default"}, [4]string{"big", "SHA", "AES256", "zeta"},
			[4]string{"authonly", "SHA", "None", "plain"}, [4]string{"nobody", "None", "None", "open"}),
			want: "snmp-server user reader default v3 auth md5 ..... priv des .....\nsnmp-server user big zeta v3 auth sha ..... priv aes 256 .....\n" +
				"snmp-server user authonly plain v3 auth sha .....\n"},
		{name: "refused", shown: "% Invalid input detected at '^' marker.\n", err: refused, fails: true},
		{name: "unknown protocol", shown: print([4]string{"reader", "SHA512", "None", "default"}), fails: true},
		{name: "cut short", shown: "\nUser name: reader\nEngine ID: 800000090300000000000001\n", fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := snmpUsers(tc.shown, tc.err)
			if got != tc.want || (err != nil) != tc.fails {
				t.Fatalf("snmpUsers = %q, %v; want %q, an error %v", got, err, tc.want, tc.fails)
			}
			if _, unparsed := conf.Parse(Grammar(), got); len(unparsed) != 0 {
				t.Errorf("lines without a command: %v", unparsed)
			}
		})
	}
}

func TestSNMPHostRefused(t *testing.T) {
	const reason = "SNMP user reader is not configured"
	_, err := plan.New(Grammar(), conf.Tree{}, parsed(t, "snmp-server host 192.0.2.9 version 3 priv reader\n"))
	if err == nil || !strings.Contains(err.Error(), reason) {
		t.Errorf("plan: %v, want an error with %q", err, reason)
	}
}

// A VLAN takes a second policy of the RA guard beside the first, so the
// first is removed before another is set.
func TestVLANRAGuardChanges(t *testing.T) {
	const (
		capture = "testdata/c3560cx-vlan-raguard.conf"
		held    = "vlan configuration 20\n ipv6 nd raguard attach-policy uplink\n"
	)
	text := read(t, capture)
	if strings.Count(text, held) != 1 {
		t.Fatalf("%q is not once in %s", held, capture)
	}
	want := parsed(t, strings.Replace(text, held, "vlan configuration 20\n ipv6 nd raguard attach-policy client\n", 1))
	got := planned(t, parsed(t, text), want)
	if lines := []string{"vlan configuration 20", "no ipv6 nd raguard attach-policy uplink", "ipv6 nd raguard attach-policy client", "exit"}; !slices.Equal(got, lines) {
		t.Errorf("the lines of another policy for a VLAN: %q, want %q", got, lines)
	}
	if rendered := conf.Render(Grammar(), want); !strings.Contains(rendered, "vlan configuration 1,20,30\n ipv6 nd raguard attach-policy client\n") {
		t.Errorf("the VLANs of one policy are not one block in\n%s", rendered)
	}
}

// The lines of a template as a WS-C3560CX-8PC-S on 15.2(7)E9 took and
// printed them: it keeps a template without lines, and wraps the VLANs of
// one as it wraps those of a port.
func TestTemplateLines(t *testing.T) {
	const (
		trunk   = "template AP\n switchport trunk allowed vlan 2,3,6\n switchport trunk native vlan 6\n switchport mode trunk\n"
		bare    = "template AP\n"
		wrapped = "template AP\n switchport trunk allowed vlan 2-5,7,9,11,13,15,17,19,21,23,25,27,29,31,33,35\n" +
			" switchport trunk allowed vlan add 37,39,41,43,45,47,49,51,53,55,57,59,61,63,65\n" +
			" switchport trunk allowed vlan add 67,69\n switchport mode trunk\n"
	)
	for _, tc := range []struct {
		name, from, to string
		want           []string
	}{
		{"made", "", trunk, []string{
			"template AP", "switchport trunk allowed vlan 2,3,6", "switchport trunk native vlan 6", "switchport mode trunk", "exit",
		}},
		{"emptied", trunk, bare, []string{
			"template AP", "no switchport mode trunk", "no switchport trunk native vlan 6", "no switchport trunk allowed vlan", "exit",
		}},
		{"changed", trunk, "template AP\n switchport trunk allowed vlan 2,3\n switchport mode access\n", []string{
			"template AP", "no switchport trunk native vlan 6", "switchport trunk allowed vlan 2,3", "switchport mode access", "exit",
		}},
		{"removed", trunk, "", []string{"no template AP"}},
		{"removed without lines", bare, "", []string{"no template AP"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := planned(t, parsed(t, tc.from), parsed(t, tc.to)); !slices.Equal(got, tc.want) {
				t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
	for _, text := range []string{bare, wrapped} {
		if got := conf.Render(Grammar(), parsed(t, text)); !strings.Contains(got, "!\n"+text+"!\n") {
			t.Errorf("rendered:\n%s\nswitch:\n%s", got, text)
		}
	}
}

// The name of a key ends at the 32 hex digits the switch keeps of it.
func TestMACsecKeyName(t *testing.T) {
	const kept = "0123456789ABCDEF0123456789ABCDEF"
	tree := parsed(t, "key chain uplink macsec\n key "+kept+"\n   cryptographic-algorithm aes-128-cmac\n   key-string "+kept+"\n")
	data, err := conf.MarshalJSON(YANGModule(), Grammar(), tree)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		taken bool
	}{
		{kept, true},
		{kept + "01", false},
		{kept + kept, false},
	} {
		named := strings.Replace(string(data), `"id": "`+kept+`"`, `"id": "`+tc.name+`"`, 1)
		if _, err := conf.UnmarshalJSON(YANGModule(), Grammar(), []byte(named)); (err == nil) != tc.taken {
			t.Errorf("a name of %d digits: %v; taken %v is wanted", len(tc.name), err, tc.taken)
		}
	}
}

// A port that sends no CDP prints its line between the lines of its VLANs
// and those of MACsec, as Gi0/10 of a WS-C3560CX-8PC-S on 15.2(7)E9 does.
func TestCDPLines(t *testing.T) {
	const (
		quiet = "interface GigabitEthernet0/10\n switchport trunk allowed vlan 2-6\n switchport trunk native vlan 6\n switchport mode trunk\n" +
			" no cdp enable\n macsec network-link\n mka policy HOME\n mka pre-shared-key key-chain HOME\n"
		line = " no cdp enable\n"
	)
	speaking := strings.Replace(quiet, line, "", 1)
	if got := conf.Render(Grammar(), parsed(t, quiet)); !strings.Contains(got, "!\n"+quiet+"!\n") {
		t.Errorf("rendered:\n%s\nswitch:\n%s", got, quiet)
	}
	for _, tc := range []struct {
		name, from, to string
		want           []string
	}{
		{"silenced", speaking, quiet, []string{"interface GigabitEthernet0/10", "no cdp enable", "exit"}},
		{"speaking again", quiet, speaking, []string{"interface GigabitEthernet0/10", "cdp enable", "exit"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := planned(t, parsed(t, tc.from), parsed(t, tc.to)); !slices.Equal(got, tc.want) {
				t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// A WS-C3560CX-8PC-S on 15.2(7)E9 takes logins by key alone with the line
// of its methods, and takes "default" of it, not "no", back to all three.
func TestSSHAuthenticationLines(t *testing.T) {
	const (
		all    = "ip ssh version 2\n"
		keyed  = all + "ip ssh server algorithm authentication publickey\n"
		typed  = "ip ssh server algorithm authentication publickey"
		remove = "default ip ssh server algorithm authentication"
	)
	if got := conf.Render(Grammar(), parsed(t, keyed)); !strings.Contains(got, keyed) {
		t.Errorf("rendered:\n%s\nswitch:\n%s", got, keyed)
	}
	for _, tc := range []struct {
		name, from, to string
		want           []string
	}{
		{"keys alone", all, keyed, []string{typed}},
		{"every method", keyed, all, []string{remove}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := planned(t, parsed(t, tc.from), parsed(t, tc.to)); !slices.Equal(got, tc.want) {
				t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// A port that is open prints its line before the one of its control, as
// Gi0/9 of a WS-C3560CX-8PC-S on 15.2(7)E9 did with a device signed in by
// its address; the switch's rollback takes it back with "no".
func TestAuthenticationOpenLines(t *testing.T) {
	const (
		opened = "interface GigabitEthernet0/9\n switchport access vlan 6\n switchport mode access\n" +
			" authentication open\n authentication port-control auto\n mab\n"
		line = " authentication open\n"
	)
	closed := strings.Replace(opened, line, "", 1)
	if got := conf.Render(Grammar(), parsed(t, opened)); !strings.Contains(got, "!\n"+opened+"!\n") {
		t.Errorf("rendered:\n%s\nswitch:\n%s", got, opened)
	}
	for _, tc := range []struct {
		name, from, to string
		want           []string
	}{
		{"opened", closed, opened, []string{"interface GigabitEthernet0/9", "authentication open", "exit"}},
		{"closed", opened, closed, []string{"interface GigabitEthernet0/9", "no authentication open", "exit"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := planned(t, parsed(t, tc.from), parsed(t, tc.to)); !slices.Equal(got, tc.want) {
				t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// captured is lines of a capture with what the plan types to add them to a
// switch that lacks them, and to take them back.
type captured struct {
	name     string
	lines    []string
	add, cut []string
}

// checkCaptured plans each case of a capture both ways.
func checkCaptured(t *testing.T, capture string, cases []captured) {
	t.Helper()
	full := read(t, capture)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text := full
			for _, line := range tc.lines {
				if !strings.Contains(text, line+"\n") {
					t.Fatalf("capture lacks %q", line)
				}
				text = strings.Replace(text, line+"\n", "", 1)
			}
			with, lacking := parsed(t, full), parsed(t, text)
			if got := planned(t, lacking, with); !slices.Equal(got, tc.add) {
				t.Errorf("added:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.add, "\n"))
			}
			if got := planned(t, with, lacking); !slices.Equal(got, tc.cut) {
				t.Errorf("taken back:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.cut, "\n"))
			}
		})
	}
}

// The lines of authorCapture, as a WS-C3560CX-8PC-S on 15.2(7)E9 took them
// and as its own rollback took them back.
func TestAuthorSnoopingLines(t *testing.T) {
	checkCaptured(t, authorCapture, []captured{
		{"records of a session that goes on", []string{"aaa accounting update newinfo periodic 15"},
			[]string{"aaa accounting update newinfo periodic 15"}, []string{"no aaa accounting update"}},
		{"servers that end a session",
			[]string{"aaa server radius dynamic-author", " client 192.0.2.7 server-key example-key", " port 3799"},
			[]string{"aaa server radius dynamic-author", "client 192.0.2.7 server-key example-key", "port 3799", "exit"},
			[]string{"no aaa server radius dynamic-author"}},
		{"port of those servers", []string{" port 3799"},
			[]string{"aaa server radius dynamic-author", "port 3799", "exit"},
			[]string{"aaa server radius dynamic-author", "no port", "exit"}},
		{"snooping", []string{"ip dhcp snooping vlan 900-901", "ip dhcp snooping"},
			[]string{"ip dhcp snooping vlan 900-901", "ip dhcp snooping"},
			[]string{"no ip dhcp snooping", "no ip dhcp snooping vlan 900-901"}},
		{"portfast of a template", []string{" spanning-tree portfast edge trunk"},
			[]string{"template AP", "spanning-tree portfast edge trunk", "exit"},
			[]string{"template AP", "no spanning-tree portfast", "exit"}},
		{"filter of a port", []string{" spanning-tree bpdufilter enable"},
			[]string{"interface GigabitEthernet0/8", "spanning-tree bpdufilter enable", "exit"},
			[]string{"interface GigabitEthernet0/8", "no spanning-tree bpdufilter enable", "exit"}},
		{"patience with a server", []string{" timeout 7", " retransmit 4"},
			[]string{"radius server nac", "timeout 7", "retransmit 4", "exit"},
			[]string{"radius server nac", "no retransmit", "no timeout", "exit"}},
	})
}

// The lines of deadCapture: what a port does while no RADIUS server
// answers, option 82, the address of a device in a request, and the wait
// before the switch asks a device for its address.
func TestDeadServerLines(t *testing.T) {
	const port = "interface GigabitEthernet0/8"
	checkCaptured(t, deadCapture, []captured{
		{"VLAN while no server answers", []string{" authentication event server dead action authorize vlan 6"},
			[]string{port, "authentication event server dead action authorize vlan 6", "exit"},
			[]string{port, "no authentication event server dead action authorize vlan 6", "exit"}},
		{"phones while no server answers", []string{" authentication event server dead action authorize voice"},
			[]string{port, "authentication event server dead action authorize voice", "exit"},
			[]string{port, "no authentication event server dead action authorize voice", "exit"}},
		{"anew once a server answers", []string{" authentication event server alive action reinitialize "},
			[]string{port, "authentication event server alive action reinitialize", "exit"},
			[]string{port, "no authentication event server alive action reinitialize", "exit"}},
		{"option 82", []string{"no ip dhcp snooping information option"},
			[]string{"no ip dhcp snooping information option"}, []string{"ip dhcp snooping information option"}},
		{"address in a request", []string{"radius-server attribute 8 include-in-access-req"},
			[]string{"radius-server attribute 8 include-in-access-req"}, []string{"no radius-server attribute 8 include-in-access-req"}},
		{"wait before asking", []string{"ip device tracking probe delay 10"},
			[]string{"ip device tracking probe delay 10"}, []string{"no ip device tracking probe delay 10"}},
	})
}

// The place and the contact of a switch print after its views and before
// its hosts, as a WS-C3560CX-8PC-S on 15.2(7)E9 does, whose rollback takes
// each back with "no" and the line.
func TestSNMPLocationLines(t *testing.T) {
	const (
		placed = "snmp-server view all iso included\nsnmp-server location rack 1\nsnmp-server contact ops\n"
		bare   = "snmp-server view all iso included\n"
	)
	if got := conf.Render(Grammar(), parsed(t, placed)); !strings.Contains(got, "!\n"+placed+"!\n") {
		t.Errorf("rendered:\n%s\nswitch:\n%s", got, placed)
	}
	if got, want := planned(t, parsed(t, bare), parsed(t, placed)), []string{"snmp-server location rack 1", "snmp-server contact ops"}; !slices.Equal(got, want) {
		t.Errorf("added: %q, want %q", got, want)
	}
	if got, want := planned(t, parsed(t, placed), parsed(t, bare)), []string{"no snmp-server contact ops", "no snmp-server location rack 1"}; !slices.Equal(got, want) {
		t.Errorf("taken back: %q, want %q", got, want)
	}
}

// The persistence of ifIndex prints after the views and before the RADIUS
// servers, as a WS-C3560CX-8PC-S on 15.2(7)E9 does, whose rollback takes it
// back with "no" and the line.
func TestIfIndexPersistLine(t *testing.T) {
	const (
		bare      = "snmp-server view all iso included\n"
		persisted = bare + "snmp ifmib ifindex persist\n"
	)
	if got := conf.Render(Grammar(), parsed(t, persisted)); !strings.Contains(got, "!\n"+persisted+"!\n") {
		t.Errorf("rendered:\n%s\nswitch:\n%s", got, persisted)
	}
	if got, want := planned(t, parsed(t, bare), parsed(t, persisted)), []string{"snmp ifmib ifindex persist"}; !slices.Equal(got, want) {
		t.Errorf("added: %q, want %q", got, want)
	}
	if got, want := planned(t, parsed(t, persisted), parsed(t, bare)), []string{"no snmp ifmib ifindex persist"}; !slices.Equal(got, want) {
		t.Errorf("taken back: %q, want %q", got, want)
	}
}

// A key chain prints its description before its keys, as a
// WS-C3560CX-8PC-S on 15.2(7)E9 does, whose rollback takes it back with
// "no" and the line.
func TestKeyChainDescription(t *testing.T) {
	const (
		keys    = " key 01\n   cryptographic-algorithm aes-128-cmac\n   key-string 12345678901234567890123456789012\n"
		inChain = "key chain uplink macsec"
		note    = " description to the core\n"
		unnamed = inChain + "\n" + keys
		named   = inChain + "\n" + note + keys
	)
	if got := conf.Render(Grammar(), parsed(t, named)); !strings.Contains(got, "!\n"+named+"!\n") {
		t.Errorf("rendered:\n%s\nswitch:\n%s", got, named)
	}
	if got, want := planned(t, parsed(t, unnamed), parsed(t, named)), []string{inChain, "description to the core", "exit"}; !slices.Equal(got, want) {
		t.Errorf("added: %q, want %q", got, want)
	}
	if got, want := planned(t, parsed(t, named), parsed(t, unnamed)), []string{inChain, "no description to the core", "exit"}; !slices.Equal(got, want) {
		t.Errorf("taken back: %q, want %q", got, want)
	}
}

// The lines no probe typed on a switch in service, as Cisco's manuals
// print them, where the switch prints its defaults.
func TestPrintedLines(t *testing.T) {
	const text = "ip device tracking\n" +
		"spanning-tree mode rapid-pvst\nspanning-tree loopguard default\nspanning-tree portfast edge bpdufilter default\n" +
		"no cdp run\n" +
		"line vty 0 4\n access-class mgmt in\n transport input ssh\n"
	bare := "spanning-tree mode rapid-pvst\nline vty 0 4\n transport input ssh\n"
	rendered := conf.Render(Grammar(), parsed(t, text))
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if !strings.Contains(rendered, line+"\n") {
			t.Errorf("rendered lacks %q:\n%s", line, rendered)
		}
	}
	add := []string{"spanning-tree loopguard default", "spanning-tree portfast edge bpdufilter default", "no cdp run", "ip device tracking",
		"line vty 0 4", "access-class mgmt in", "exit"}
	if got := planned(t, parsed(t, bare), parsed(t, text)); !slices.Equal(got, add) {
		t.Errorf("added:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(add, "\n"))
	}
	cut := []string{"line vty 0 4", "no access-class mgmt in", "exit", "no ip device tracking", "cdp run",
		"no spanning-tree portfast edge bpdufilter default", "no spanning-tree loopguard default"}
	if got := planned(t, parsed(t, text), parsed(t, bare)); !slices.Equal(got, cut) {
		t.Errorf("taken back:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(cut, "\n"))
	}
}

// NetFlow and SPAN in the places a WS-C3560CX-8PC-S on 15.2(7)E9 printed
// them, with the lines around them; it printed a port's monitor after
// its switchport lines and before shutdown or authentication. A port takes a monitor only after its
// record, exporter and sampler, and a session sends to a VLAN only once it
// is a remote SPAN VLAN.
func TestFlowAndSessionLines(t *testing.T) {
	const port = "interface GigabitEthernet0/11"
	const captured = "vtp mode transparent\n" +
		"flow record switchd\n description switchd flows\n match ipv4 protocol\n match ipv4 source address\n match ipv4 destination address\n" +
		" match transport source-port\n match transport destination-port\n collect interface input\n" +
		" collect counter bytes long\n collect counter packets long\n collect timestamp sys-uptime first\n collect timestamp sys-uptime last\n" +
		"flow exporter switchd\n description to switchd\n destination 192.0.2.11\n source Vlan9\n transport udp 2055\n template data timeout 60\n option sampler-table timeout 60\n" +
		"flow monitor switchd\n description switchd monitor\n exporter switchd\n cache timeout active 60\n record switchd\n" +
		"sampler switchd\n description one in 32\n mode random 1 out-of 32\n" +
		"vlan 2-6,9 \n!\nvlan 990\n remote-span\nno cdp run\n" +
		port + "\n ip flow monitor switchd sampler switchd input\n shutdown\n" +
		"line vty 0 4\n transport input ssh\n" +
		"monitor session 1 source interface Gi0/1 - 8\n" +
		"monitor session 1 destination remote vlan 990 \n" +
		"monitor session 2 source interface Gi0/12 tx\n" +
		"monitor session 2 destination remote vlan 990 \n" +
		"ntp server 192.0.2.123\n"
	tree := parsed(t, captured)
	want := significant(captured, nil)
	// The render holds the lines of the switch's defaults beside them.
	got := slices.DeleteFunc(significant(conf.Render(Grammar(), tree), nil), func(l string) bool { return !slices.Contains(want, l) })
	if !slices.Equal(got, want) {
		t.Errorf("rendered:\n%s\nthe switch printed:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	bare := parsed(t, "vtp mode transparent\nvlan 2-6,9 \nno cdp run\n"+port+"\n shutdown\nline vty 0 4\n transport input ssh\nntp server 192.0.2.123\n")
	lines := planned(t, bare, tree)
	for _, order := range [][2]string{
		{"remote-span", "monitor session 1 destination remote vlan 990"},
		{"flow record switchd", "flow monitor switchd"},
		{"flow exporter switchd", "flow monitor switchd"},
		{"sampler switchd", "ip flow monitor switchd sampler switchd input"},
		{"flow monitor switchd", "ip flow monitor switchd sampler switchd input"},
	} {
		before, after := slices.Index(lines, order[0]), slices.Index(lines, order[1])
		if before < 0 || after < before {
			t.Errorf("%q does not come before %q in\n%s", order[0], order[1], strings.Join(lines, "\n"))
		}
	}
	back := planned(t, tree, bare)
	// The order the switch's own rollback took them away in, in
	// testdata/c3560cx-probe-flow-span.log.
	for _, order := range [][2]string{
		{"no monitor session 1 destination remote vlan 990", "no monitor session 1 source interface Gi0/1 - 8"},
		{"no monitor session 1 source interface Gi0/1 - 8", "no vlan 990"},
		{"no monitor session 2 source interface Gi0/12 tx", "no vlan 990"},
	} {
		before, after := slices.Index(back, order[0]), slices.Index(back, order[1])
		if before < 0 || after < before {
			t.Errorf("%q does not come before %q in\n%s", order[0], order[1], strings.Join(back, "\n"))
		}
	}
	if before, after := slices.Index(back, "no ip flow monitor switchd sampler switchd input"), slices.Index(back, "no flow monitor switchd"); before < 0 || after < before {
		t.Errorf("the port does not leave the monitor before its removal in\n%s", strings.Join(back, "\n"))
	}
}

// The lines typed are those a WS-C3560CX-8PC-S took, the lines taken back
// those its own rollback typed, or the removal of the block where it
// emptied the block first.
func TestPortLines(t *testing.T) {
	const (
		port     = "interface GigabitEthernet0/8"
		svi      = "interface Vlan901"
		list     = "ip access-list standard mgmt"
		lifetime = "lifetime local 00:00:00 Jan 1 2027 infinite"
	)
	in := func(block string, lines ...string) []string {
		return slices.Concat([]string{block}, lines, []string{"exit"})
	}
	checkCaptured(t, portCapture, []captured{
		{"group of servers", []string{"aaa group server radius nac-servers", " server name nac1"},
			in("aaa group server radius nac-servers", "server name nac1"), []string{"no aaa group server radius nac-servers"}},
		{"device at another port", []string{"authentication mac-move permit"},
			[]string{"authentication mac-move permit"}, []string{"no authentication mac-move permit"}},
		{"address as a name", []string{"mab request format attribute 1 groupsize 2 separator - lowercase"},
			[]string{"mab request format attribute 1 groupsize 2 separator - lowercase"},
			[]string{"no mab request format attribute 1 groupsize 2 separator - lowercase"}},
		{"lifetime of a key", []string{"   " + lifetime},
			[]string{"key chain spare macsec", "key 01", lifetime, "exit", "exit"},
			[]string{"key chain spare macsec", "key 01", "no " + lifetime, "exit", "exit"}},
		{"template of an access port", []string{" dot1x pae authenticator", " dot1x timeout tx-period 10", " spanning-tree portfast edge",
			" spanning-tree bpdufilter enable", " spanning-tree bpduguard enable", " spanning-tree guard root", " switchport access vlan 6",
			" switchport mode access", " switchport nonegotiate", " switchport voice vlan 6", " switchport port-security maximum 2",
			" switchport port-security", " storm-control broadcast level 1.00", " mab", " authentication periodic",
			" authentication timer reauthenticate server", " ip dhcp snooping trust", " description access template"},
			in("template t3-access", "dot1x pae authenticator", "dot1x timeout tx-period 10", "spanning-tree portfast edge",
				"spanning-tree bpdufilter enable", "spanning-tree bpduguard enable", "spanning-tree guard root", "switchport access vlan 6",
				"switchport mode access", "switchport nonegotiate", "switchport voice vlan 6", "switchport port-security maximum 2",
				"switchport port-security", "storm-control broadcast level 1.00", "mab", "authentication periodic",
				"authentication timer reauthenticate server", "ip dhcp snooping trust", "description access template"),
			in("template t3-access", "no description access template", "no ip dhcp snooping trust",
				"no authentication timer reauthenticate server", "no authentication periodic", "no mab", "no storm-control broadcast level",
				"no switchport port-security", "no switchport port-security maximum 2", "no switchport voice vlan 6",
				"no switchport nonegotiate", "no switchport mode access", "no switchport access vlan 6", "no spanning-tree guard root",
				"no spanning-tree bpduguard enable", "no spanning-tree bpdufilter enable", "no spanning-tree portfast",
				"no dot1x timeout tx-period 10", "no dot1x pae authenticator")},
		{"link one way", []string{" udld port aggressive"}, in(port, "udld port aggressive"), in(port, "no udld port aggressive")},
		{"frames to a device", []string{" authentication control-direction in"},
			in(port, "authentication control-direction in"), in(port, "no authentication control-direction in")},
		{"VLAN without 802.1X", []string{" authentication event no-response action authorize vlan 6"},
			in(port, "authentication event no-response action authorize vlan 6"),
			in(port, "no authentication event no-response action authorize vlan 6")},
		{"timers", []string{" authentication timer restart 30", " authentication timer inactivity 300",
			" dot1x timeout quiet-period 10", " dot1x max-reauth-req 3"},
			in(port, "authentication timer restart 30", "authentication timer inactivity 300", "dot1x timeout quiet-period 10",
				"dot1x max-reauth-req 3"),
			in(port, "no dot1x max-reauth-req 3", "no dot1x timeout quiet-period 10", "no authentication timer inactivity 300",
				"no authentication timer restart 30")},
		{"no keepalive", []string{" no keepalive"}, in(port, "no keepalive"), in(port, "default keepalive")},
		{"DHCP rate", []string{" ip dhcp snooping limit rate 10"},
			in(port, "ip dhcp snooping limit rate 10"), in(port, "no ip dhcp snooping limit rate 10")},
		{"interface with IPv6", []string{svi + "\n no ip address", " ipv6 address 2001:DB8:901::3/64", " ipv6 address autoconfig", " ipv6 enable"},
			in(svi, "ipv6 address 2001:DB8:901::3/64", "ipv6 address autoconfig", "ipv6 enable"), []string{"no " + svi}},
		{"IPv6 of an interface", []string{" ipv6 address 2001:DB8:901::3/64", " ipv6 address autoconfig", " ipv6 enable"},
			in(svi, "ipv6 address 2001:DB8:901::3/64", "ipv6 address autoconfig", "ipv6 enable"),
			in(svi, "no ipv6 enable", "no ipv6 address autoconfig", "no ipv6 address 2001:DB8:901::3/64")},
		{"access list", []string{list, " remark management hosts", " permit 192.0.2.7", " permit 192.0.2.0 0.0.0.255", " deny   any log"},
			in(list, "remark management hosts", "permit 192.0.2.7", "permit 192.0.2.0 0.0.0.255", "deny any log"), []string{"no " + list}},
		// An entry goes in at the end alone, so those after it go first.
		{"entry of an access list", []string{" permit 192.0.2.0 0.0.0.255"},
			in(list, "no deny any log", "permit 192.0.2.0 0.0.0.255", "deny any log"),
			in(list, "no deny any log", "no permit 192.0.2.0 0.0.0.255", "deny any log")},
		{"source interfaces", []string{"ip radius source-interface Vlan6 ", "logging source-interface Vlan6"},
			[]string{"logging source-interface Vlan6", "ip radius source-interface Vlan6"},
			[]string{"no ip radius source-interface Vlan6", "no logging source-interface Vlan6"}},
		{"requests and dead servers", []string{"radius-server attribute 6 on-for-login-auth",
			"radius-server attribute 25 access-request include", "radius-server dead-criteria time 5 tries 3", "radius-server deadtime 5"},
			[]string{"radius-server attribute 6 on-for-login-auth", "radius-server attribute 25 access-request include",
				"radius-server dead-criteria time 5 tries 3", "radius-server deadtime 5"},
			[]string{"no radius-server deadtime 5", "no radius-server dead-criteria time 5 tries 3",
				"no radius-server attribute 25 access-request include", "no radius-server attribute 6 on-for-login-auth"}},
	})
}

// A port prints the template it takes on as one line, and warns of the
// portfast the template holds.
func TestSourceTemplate(t *testing.T) {
	const (
		port = "interface GigabitEthernet0/8"
		bare = "template edge\n spanning-tree portfast edge\n switchport mode access\n" + port + "\n"
		text = bare + " source template edge\n"
	)
	if rendered := conf.Render(Grammar(), parsed(t, text)); !strings.Contains(rendered, port+"\n source template edge\n!") {
		t.Errorf("rendered:\n%s", rendered)
	}
	p, err := plan.New(Grammar(), parsed(t, bare), parsed(t, text))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Steps) != 3 || p.Steps[1].Line != "source template edge" {
		t.Fatalf("added: %v", p.Steps)
	}
	const warning = "%Portfast has been configured on GigabitEthernet0/8 but will only"
	if !slices.ContainsFunc(p.Steps[1].Notes, func(n *regexp.Regexp) bool { return n.MatchString(warning) }) {
		t.Errorf("%q is no note of the line", warning)
	}
	want := []string{port, "no source template edge", "exit"}
	if got := planned(t, parsed(t, text), parsed(t, bare)); !slices.Equal(got, want) {
		t.Errorf("taken back: %v, want %v", got, want)
	}
}

// A port answers portfast with a warning of eight lines and takes it.
func TestPortPortfastNotes(t *testing.T) {
	const bare = "interface GigabitEthernet0/1\n switchport mode access\n"
	p, err := plan.New(Grammar(), parsed(t, bare), parsed(t, bare+" spanning-tree portfast edge\n"))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(p.Steps, func(s plan.Step) bool { return s.Line == "spanning-tree portfast edge" })
	if i < 0 {
		t.Fatalf("steps: %v", p.Steps)
	}
	out := []string{
		"%Warning: portfast should only be enabled on ports connected to a single",
		" host. Connecting hubs, concentrators, switches, bridges, etc... to this",
		" interface  when portfast is enabled, can cause temporary bridging loops.",
		" Use with CAUTION",
		"",
		"%Portfast has been configured on GigabitEthernet0/1 but will only",
		" have effect when the interface is in a non-trunking mode.",
	}
	if got := dialect.Classify(out, p.Steps[i].Notes); got == session.StatusError {
		t.Errorf("the switch's answer to portfast counts as a refusal")
	}
}

// The switch answers "authentication control-direction in" on a port
// without portfast with a line that starts like a refusal.
func TestDirectionNote(t *testing.T) {
	const (
		note = "%Unidirectional control for authentication has no effect when portfast is disabled."
		bare = "interface GigabitEthernet0/8\n"
		text = bare + " authentication control-direction in\n authentication port-control auto\n spanning-tree portfast edge\n"
	)
	if refusal(note) {
		t.Errorf("%q counts as a refusal", note)
	}
	if !refusal("%Unidirectional control is not supported") {
		t.Error("another line with a percent sign counts as no refusal")
	}
	for _, steps := range [][2]string{{bare, text}, {text, bare}} {
		p, err := plan.New(Grammar(), parsed(t, steps[0]), parsed(t, steps[1]))
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range p.Steps[1 : len(p.Steps)-1] {
			if !slices.ContainsFunc(st.Notes, func(n *regexp.Regexp) bool { return n.MatchString(note) }) {
				t.Errorf("%q may not print the note", st.Line)
			}
		}
	}
}

func TestAccessListEntries(t *testing.T) {
	for _, tc := range []struct{ typed, held string }{
		{"permit 192.0.2.7", "permit 192.0.2.7"},
		{"permit 192.0.2.0 0.0.0.255", "permit 192.0.2.0 0.0.0.255"},
		{"deny   any log", "deny any log"},
		{"permit 192.0.2.0 0.0.0.255 log", "permit 192.0.2.0 0.0.0.255 log"},
		{"permit host 192.0.2.7", ""},
		{"permit any 0.0.0.255", ""},
		{"permit 192.0.2.7 255", ""},
		{"permit", ""},
		{"allow any", ""},
		{"remark management hosts", ""},
	} {
		got, err := aclEntry.Canonical(tc.typed)
		if tc.held == "" {
			if err == nil {
				t.Errorf("%q is taken as %q", tc.typed, got)
			}
			continue
		}
		if err != nil || got != tc.held {
			t.Errorf("%q: %q, %v; want %q", tc.typed, got, err, tc.held)
		}
	}
}

// The switch prints the case of the digits where none was typed, the
// address of an interface in upper case, and the key chains by name.
func TestFormsAsPrinted(t *testing.T) {
	typed := parsed(t, "mab request format attribute 1 groupsize 2 separator -\n"+
		"key chain uplink macsec\n key 02\n   key-string 0123456789ABCDEF0123456789ABCDEF\n"+
		"key chain spare macsec\n key 01\n   key-string 0123456789ABCDEF0123456789ABCDEF\n")
	rendered := conf.Render(Grammar(), conf.Normalize(Grammar(), typed))
	if !strings.Contains(rendered, "mab request format attribute 1 groupsize 2 separator - lowercase\n") {
		t.Errorf("no case of the digits:\n%s", rendered)
	}
	if spare, uplink := strings.Index(rendered, "key chain spare"), strings.Index(rendered, "key chain uplink"); spare < 0 || spare > uplink {
		t.Errorf("key chains not by name:\n%s", rendered)
	}
	if got, err := ipv6Address.Canonical("2001:db8:0901::3/64"); err != nil || got != "2001:DB8:901::3/64" {
		t.Errorf("address: %q, %v", got, err)
	}
	if got, err := ipv6Address.Canonical("192.0.2.1/24"); err == nil {
		t.Errorf("an IPv4 address is taken as %q", got)
	}
}
