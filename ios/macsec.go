package ios

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

// MACsec between two switches: the keys stand in a key chain, the terms of
// the key agreement (MKA) in a policy, and a port names both. A
// WS-C3560CX-8PC-S takes the lines on its downlinks and its uplinks.

const (
	cmac128 = "aes-128-cmac"
	cmac256 = "aes-256-cmac"
	gcm128  = "gcm-aes-128"
	gcm256  = "gcm-aes-256"
)

// macsecKeyID names a key, the CKN of MKA: an even number of hex digits
// ("key 1" is "% Invalid input"), which the switch prints in upper case.
// A WS-C3560CX-8PC-S on 15.2(7)E9 takes 64 digits without a word and keeps
// the first 32, so the name ends there.
var macsecKeyID = Typedef("macsec-key-id", `string { pattern '([0-9A-Fa-f]{2}){1,16}'; }`, func(s string) (string, error) {
	if !keyIDRE.MatchString(s) {
		return "", fmt.Errorf("%q is not an even number of hex digits, 32 at most", s)
	}
	return strings.ToUpper(s), nil
})

var (
	keyIDRE = regexp.MustCompile(`^([0-9A-Fa-f]{2}){1,16}$`)
)

// policyOpenNote is what the switch prints where a policy that exists is
// opened: `% MKA Policy "A" may have associated active MKA Sessions.` and
// two lines more.
var policyOpenNote = Note{
	Lines: []*regexp.Regexp{
		regexp.MustCompile(`^% MKA Policy "[^"]*" may have associated active MKA Sessions\.$`),
		regexp.MustCompile(`^Changes to MKA Policy "[^"]*" values$`),
		regexp.MustCompile(`^will cause all associated active MKA Sessions to be cleared\.$`),
	},
	Print: func(string, Tree) string { return "" },
}

// suiteNote is what a change of the cipher suites prints.
var suiteNote = Note{
	Lines: []*regexp.Regexp{regexp.MustCompile(`^% If cipher currently being used is not configured, new SAK will be generated$`)},
	Print: func(string, Tree) string { return "" },
}

// chainRemoveNote is what a port prints that gives up its key chain: "%
// Active MKA Session on this interface cleared for PSK key-chain: A."
var chainRemoveNote = Note{
	Lines: []*regexp.Regexp{regexp.MustCompile(`^% Active MKA Session on this interface cleared for PSK key-chain: .*\.$`)},
	Print: func(string, Tree) string { return "" },
}

// mkaPolicy is the policies of MKA by name. The switch prints the cipher
// suites of every policy, "gcm-aes-128" where none was typed, and in the
// order typed; the ports of a 3560-CX encrypt with GCM-AES-128 alone. It
// prints no line for a key server priority, a window or an offset of 0. "no
// replay-protection window-size" turns the protection off, so the window
// returns to 0 by its line.
func mkaPolicy() *Node {
	return Container("mka", "",
		List("policy", "mka policy {name}", "name", Sorted(), Prompt("config-mka-policy"), Fills(policySuites),
			Notes(policyOpenNote),
			Leaf("name", "", String),
			Leaf("key-server-priority", "key-server priority {}", Uint(0, 255), Overwrites(), Unprinted("0"),
				Remove("no key-server priority")),
			Leaf("replay-protection-window-size", "replay-protection window-size {}", Uint(0, 4294967295), Overwrites(),
				Unprinted("0"), Remove("replay-protection window-size 0")),
			LeafList("macsec-cipher-suite", "macsec-cipher-suite {*}", Enum(gcm128, gcm256), Overwrites(),
				Remove("no macsec-cipher-suite"), Notes(suiteNote), RemoveNotes(suiteNote)),
			Leaf("confidentiality-offset", "confidentiality-offset {}", Enum("0", "30", "50"), Overwrites(), Unprinted("0"),
				Remove("no confidentiality-offset")),
		),
	)
}

func policySuites(_, policy Tree) {
	if suites, _ := policy["macsec-cipher-suite"].([]string); len(suites) == 0 {
		policy["macsec-cipher-suite"] = []string{gcm128}
	}
}

// keyChain is the key chains of MACsec by name, which the switch prints in
// the order of their names. It prints a chain with its keys only: one
// without a key stands in no configuration, and no rollback takes it away.
// It prints the keys in the order they were made, three blanks deep, each
// with its algorithm. The removal of the last key removes the chain and
// leaves its mode.
//
// The algorithm decides the length of the key, 32 hex digits for AES-128
// and 64 for AES-256, which the switch tells in its own words ("Rejecting:
// AES-256 requires a key of 64 hex digits"), and stays as it is once the
// key has a string ("Rejecting: 32 hex digit key already specified"). The
// switch prints the string as typed, or encrypted after the digit 7 with
// "service password-encryption"; a key that loses its string leaves the
// configuration.
func keyChain() *Node {
	return Container("key", "",
		List("chain", "key chain {name} macsec", "name", Sorted(), Content(), Prompt("config-keychain-macsec"),
			Leaf("name", "", String),
			Leaf("description", "description {}", Text, Overwrites()),
			List("key", "key {id}", "id", Indent(2), Prompt("config-keychain-macsec-key"), Fills(keyAlgorithm),
				RemoveLeaves(noKeysLeft),
				Leaf("id", "", macsecKeyID),
				Leaf("cryptographic-algorithm", "cryptographic-algorithm {}", Enum(cmac128, cmac256), Overwrites(),
					Admits(algorithmOfKey)),
				Leaf("key-string", "key-string {}", key, Secret(keyMask), Overwrites(),
					AdmitsRemoval(always("a key keeps its key-string: remove the key"))),
				// From when to when the key holds by the clock of the
				// switch: "00:00:00 Jan 1 2027 infinite".
				Leaf("lifetime-local", "lifetime local {}", Text, Overwrites()),
			),
		),
	)
}

func keyAlgorithm(_, entry Tree) {
	if _, ok := entry["cryptographic-algorithm"]; !ok {
		entry["cryptographic-algorithm"] = cmac128
	}
}

func noKeysLeft(chain Tree) bool {
	keys, _ := chain["key"].([]Tree)
	return len(keys) == 0
}

// algorithmOfKey refuses another algorithm for a key that has its string.
func algorithmOfKey(_ *Node, _, entry Tree, value any) error {
	if _, ok := entry["key-string"]; ok && entry["cryptographic-algorithm"] != value {
		return fmt.Errorf("a key with a key-string keeps its algorithm: remove the key and add it with %v", value)
	}
	return nil
}

// portMACsec turns MACsec on towards another switch. "macsec" alone, for a
// host that signs in with 802.1X, has no node.
func portMACsec() *Node {
	return Container("macsec", "", Flag("network-link", "macsec network-link"))
}

// portMKA names the key chain and the policy of a port. Both must be there:
// `% MKA policy "X" has not been configured.`, `% Either the Key-Chain "X"
// is not defined or there is no valid key in the key-chain.` The switch
// takes a key chain over another silently, and a policy with `% Unable to
// apply MKA Policy "B" to this interface (error code = 6).` over another,
// on a port without "macsec network-link" and on a port that has held no
// key chain since it started. So the key chain stands first here, where
// the switch prints the policy first; the configuration it starts with it
// takes as printed.
func portMKA() *Node {
	return Container("mka", "",
		Leaf("pre-shared-key-chain", "mka pre-shared-key key-chain {}", String, Overwrites(), Admits(knownChain),
			RemoveNotes(chainRemoveNote), PrintedAfterSibling("policy")),
		Leaf("policy", "mka policy {}", String, Remove("no mka policy"), Admits(policyOfPort)),
	)
}

// policyOfPort checks the policy of a port: it is configured, and the port
// is a MACsec link with a key chain.
func policyOfPort(_ *Node, top, port Tree, value any) error {
	if !named(top, "mka", "policy", value) {
		return fmt.Errorf("MKA policy %v is not configured", value)
	}
	if link, _ := port["macsec"].(Tree); link["network-link"] == nil {
		return fmt.Errorf("MKA policy %v needs macsec network-link on the port", value)
	}
	if mka, _ := port["mka"].(Tree); mka["pre-shared-key-chain"] == nil {
		return fmt.Errorf("MKA policy %v needs a pre-shared key chain on the port", value)
	}
	return nil
}

func knownChain(_ *Node, top, _ Tree, value any) error {
	if !named(top, "key", "chain", value) {
		return fmt.Errorf("key chain %v is not configured", value)
	}
	return nil
}

// named reports whether the list of top's container holds an entry called
// name.
func named(top Tree, container, list string, name any) bool {
	holder, _ := top[container].(Tree)
	entries, _ := holder[list].([]Tree)
	return slices.ContainsFunc(entries, func(e Tree) bool { return e["name"] == name })
}
