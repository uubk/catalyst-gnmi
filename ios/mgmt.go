package ios

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

// ip is printed in two places: the names before the VTP mode, the rest
// after the interfaces. The switch prints both servers of the web
// interface, on or off.
func ip() *Node {
	return Container("ip", "",
		// DHCP snooping holds for the VLANs named, once it is on for the
		// switch; a port of them passes the answers of a server where it
		// is trusted. The switch prints the VLANs first, in runs.
		Container("dhcp", "", PrintedAfter("system"),
			Container("snooping", "",
				LeafList("vlan", "ip dhcp snooping vlan {*}", VlanID, Ranged(vlanRuns)),
				// The switch adds option 82 to what a device asks a
				// server, unless told not to.
				Bool("information-option", "ip dhcp snooping information option", true),
				Flag("enable", "ip dhcp snooping"),
			),
		),
		Bool("domain-lookup", "ip domain-lookup", true, PrintedAfter("system")),
		Leaf("domain-name", "ip domain-name {}", String, Overwrites(), PrintedAfter("system")),
		LeafList("name-server", "ip name-server {}", IPv4, PerLine(), Ordered(), PrintedAfter("system")),
		// The seconds the switch waits after a link comes up before it
		// asks the device on it for its address; none without a line.
		Container("device-tracking", "", PrintedAfter("system"),
			Leaf("probe-delay", "ip device tracking probe delay {}", Uint(1, 120), Overwrites()),
			// Off on a WS-C3560CX-8PC-S as built; on, the switch keeps
			// the addresses of the devices on all its ports.
			Flag("enable", "ip device tracking", printed),
		),
		igmp(),
		Leaf("default-gateway", "ip default-gateway {}", IPv4, Overwrites()),
		// Printed always.
		Leaf("forward-protocol", "ip forward-protocol {}", Text, ReadOnly()),
		Container("http", "",
			Flag("server", "ip http server", Unset("no ip http server")),
			Flag("secure-server", "ip http secure-server", Unset("no ip http secure-server")),
		),
		List("route", "ip route {prefix} {next-hop}", "prefix next-hop",
			Leaf("prefix", "", IPv4Interface),
			Leaf("next-hop", "", IPv4),
		),
		Container("ssh", "",
			Leaf("time-out", "ip ssh time-out {}", Uint(1, 120), Overwrites()),
			Leaf("authentication-retries", "ip ssh authentication-retries {}", Uint(0, 5), Overwrites()),
			// The key pair of the SSH server, made on the console.
			Leaf("rsa-keypair-name", "ip ssh rsa keypair-name {}", String, Overwrites()),
			Leaf("version", "ip ssh version {}", Enum("1", "2"), Overwrites()),
			// The ways a client may log in, all three without a line. The
			// switch refuses "no" of the last one, as a server needs one.
			Container("server", "", Container("algorithm", "",
				LeafList("authentication", "ip ssh server algorithm authentication {*}", Enum("publickey", "keyboard", "password"),
					Overwrites(), Remove("default ip ssh server algorithm authentication")),
			)),
			pubkeyChain(),
		),
		Container("scp", "", Flag("server-enable", "ip scp server enable")),
		accessLists(),
		// The interface whose address the requests to the RADIUS servers
		// come from. The switch prints a blank after it.
		Container("radius", "", Leaf("source-interface", "ip radius source-interface {}", VlanName, Overwrites())),
	)
}

// accessLists is the standard access lists by name: addresses a login from
// the network may come from, where the VTY lines name the list. The switch
// prints the entries in the order typed, and "deny" with three blanks
// after it, as wide as "permit". A remark stands where it was typed, before
// the entry it is about; the grammar holds the remarks of a list apart from
// its entries, each in their order.
func accessLists() *Node {
	return Container("access-list", "",
		List("standard", "ip access-list standard {name}", "name", Prompt("config-std-nacl"),
			Leaf("name", "", String),
			LeafList("remark", "remark {}", Text, PerLine(), Ordered()),
			LeafList("entry", "{}", aclEntry, PerLine(), Ordered()),
		),
	)
}

// aclEntry is an entry of a standard access list as the switch prints it:
// "permit" or "deny" before "any", an address or an address with the bits
// that may differ, and "log" for a match that is logged. A host typed as
// "host 192.0.2.7" prints as its address alone.
var aclEntry = Union(aclRule(4), aclRule(3), aclRule(2))

func aclRule(words int) *Type {
	pattern := map[int]string{
		2: `(any|[0-9.]+)`,
		3: `((any|[0-9.]+) log|[0-9.]+ [0-9.]+)`,
		4: `[0-9.]+ [0-9.]+ log`,
	}[words]
	return Phrase("", fmt.Sprintf(`string { pattern '(permit|deny) %s'; }`, pattern), words, func(w []string) (string, error) {
		line := strings.Join(w, " ")
		if w[0] != "permit" && w[0] != "deny" {
			return "", fmt.Errorf("%q is no permit or deny line", line)
		}
		rest := w[1:]
		if rest[len(rest)-1] == "log" {
			rest = rest[:len(rest)-1]
		}
		if len(rest) == 0 || len(rest) > 2 || len(rest) == 2 && rest[0] == "any" {
			return "", fmt.Errorf(`%q is not "any", an address or an address with its wildcard bits, and "log" at most after it`, line)
		}
		for i, word := range rest {
			if i == 0 && word == "any" {
				continue
			}
			if _, err := IPv4.Canonical(word); err != nil {
				return "", fmt.Errorf(`%q: %q is not "any" nor an address; the switch prints a host by its address alone`, line, word)
			}
		}
		return line, nil
	})
}

// Names of the nodes of the client keys.
const (
	PubkeyChain  = "pubkey-chain"
	PubkeyUser   = "username"
	PubkeyName   = "name"
	PubkeyHash   = "key-hash"
	PubkeyDigest = "hash"
	PubkeyNote   = "comment"
	// MaxClientKeys is how many keys an account logs in with: a third is
	// "%SSH: Maximum supported number of keyhash for user x is already
	// configured".
	MaxClientKeys = 2
)

// pubkeyChain is the keys the accounts log in with over SSH, RSA keys
// alone ("% SSH: keytype not supported ssh-ed25519"). The switch keeps the
// MD5 of a key and prints that, also for a key typed whole after
// "key-string"; a comment is one word. It prints the accounts two blanks
// deep and their keys three, in the order they were made, and a blank
// after a key without a comment. An account need not exist.
func pubkeyChain() *Node {
	return Container(PubkeyChain, "ip ssh pubkey-chain", Prompt("conf-ssh-pubkey"), Indent(2),
		List(PubkeyUser, "username {name}", PubkeyName, Prompt("conf-ssh-pubkey-user"),
			Leaf(PubkeyName, "", String),
			List(PubkeyHash, "key-hash ssh-rsa {hash} [{comment}]", PubkeyDigest, Overwrites(),
				Leaf(PubkeyDigest, "", keyDigest),
				Leaf(PubkeyNote, "", String),
			),
		),
	)
}

// keyDigest is the MD5 of a public key as the switch prints it.
var keyDigest = Pattern("key-digest", `[0-9A-F]{32}`)

// KeyDigest is the MD5 of the public key wire, in the wire format of SSH,
// as the switch prints it.
func KeyDigest(wire []byte) string {
	sum := md5.Sum(wire) //nolint:gosec // the switch names a key by its MD5
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// textRequestNote is what the line that opens a text of several lines
// prints: "Enter TEXT message.  End with the character '#'."
var textRequestNote = Note{
	Lines: []*regexp.Regexp{regexp.MustCompile(`^Enter TEXT message\. +End with the character '.'\.$`)},
	Print: func(string, Tree) string { return "" },
}

// banner is the texts the switch shows at a login. It prints one between
// two "^C", whatever it was typed between; "^C" typed is the delimiter "^"
// and a text that starts with "C".
func banner() *Node {
	text := func(kind string) *Node {
		return Leaf(kind, "banner "+kind+" {}", bannerText, Body(), Overwrites(), Remove("no banner "+kind), OpenNotes(textRequestNote))
	}
	return Container("banner", "",
		text("exec"),
		text("incoming"),
		text("login"),
		text("motd"),
	)
}

var bannerText = Marked("^C")

// lines are the console and the lines of remote logins, which are always
// there. The switch prints the remote ones as 0 to 4 and 5 to 15 where
// they are set alike. "login" is printed without "aaa new-model" only.
func lines() *Node {
	content := func() []any {
		return []any{
			Container("login", "login [local {local}]", Flag("local", "")),
			// Ten minutes without a line typed end a login, and print no
			// line; "no exec-timeout" is "exec-timeout 0 0", which never
			// ends one, and what the switch's own rollback leaves of
			// another value.
			Leaf("exec-timeout", "exec-timeout {}", execTimeout, Overwrites(), Unprinted(defaultExecTimeout),
				Remove("exec-timeout "+defaultExecTimeout)),
			Flag("logging-synchronous", "logging synchronous"),
			LeafList("transport-input", "transport input {*}", Enum("ssh", "telnet", "all", "none"), Overwrites(),
				Remove("no transport input")),
		}
	}
	return Container("line", "",
		Container("console", "line con 0", join([]any{Fixed(), Prompt(promptLine)}, content())...),
		List("vty", "line vty {first} {last}", "first last", join([]any{Fixed(), Sorted(), Prompt(promptLine),
			Leaf("first", "", Uint(0, 15)),
			Leaf("last", "", Uint(0, 15)),
			// The access list a login from the network has to pass.
			Container("access-class", "", Leaf("in", "access-class {} in", String, Overwrites(), printed)),
		}, content())...),
	)
}

const (
	promptLine         = "config-line"
	defaultExecTimeout = "10 0"
)

// execTimeout is minutes and seconds.
var execTimeout = Phrase("exec-timeout", `string { pattern '[0-9]+ [0-9]+'; }`, 2, func(w []string) (string, error) {
	minutes, err := Uint(0, 35791).Canonical(w[0])
	if err != nil {
		return "", err
	}
	seconds, err := Uint(0, 2147483).Canonical(w[1])
	if err != nil {
		return "", err
	}
	return minutes + " " + seconds, nil
})
