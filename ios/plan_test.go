package ios

import (
	"slices"
	"strings"
	"testing"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/plan"
)

const (
	nacCapture    = "testdata/c3560cx-access-nac.conf"
	macsecCapture = "testdata/c3560cx-uplink-macsec.conf"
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
