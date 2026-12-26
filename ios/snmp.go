package ios

import (
	"fmt"
	"regexp"
	"strings"

	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
	"github.com/uubk/gnxi-kit/v2/cli/session"
)

// SNMP version 3. A user belongs to a group, which names the views it
// reads, writes and is told of; a host is sent the traps as a user.
//
// The switch prints a user without authentication alone. One with
// authentication it keeps beside its configuration, with keys nothing
// shows ("nvram:private-config" is "Permission denied"): "show snmp user"
// tells its name, its group and its protocols, and the rollback of the
// switch leaves it.

const (
	cmdShowSNMPUser = "show snmp user"
	// agentOff is what the show commands of SNMP print on a switch that
	// was told nothing of SNMP.
	agentOff = "%SNMP agent not enabled"
	// snmpMask stands for a key of a user: the switch shows none.
	snmpMask = "....."

	nodeSNMP     = "snmp-server"
	nodeUser     = "user"
	nodeAuth     = "auth"
	nodeAuthKey  = "auth-key"
	nodePriv     = "priv"
	nodePrivKey  = "priv-key"
	nodeGroup    = "group"
	nodeUserName = "name"
)

var (
	// snmpKey is the password a key of a user is made of, one word.
	snmpKey = Pattern("snmp-key", `\S+`)
	// authProtocols and privProtocols are the protocols as "show snmp
	// user" names them, and as a line does.
	authProtocols = map[string]string{"MD5": "md5", "SHA": "sha"}
	privProtocols = map[string]string{"DES": "des", "3DES": "3des", "AES128": "aes 128", "AES192": "aes 192", "AES256": "aes 256"}
	noProtocol    = "None"

	shownUserRE = regexp.MustCompile(`(?m)^User name: (\S+)\s*\n(?:.*\n)*?Authentication Protocol: (\S+)\s*\nPrivacy Protocol: (\S+)\s*\nGroup-name: (\S+)\s*$`)
)

// byNameLength orders the entries of a table of SNMP as the switch prints
// them: the shorter name first, names of one length by their letters.
func byNameLength(entry Tree) int {
	name, _ := entry[nodeUserName].(string)
	return len(name)
}

// snmpServer prints its lines after those of "ip", each of a user, a group
// and a host with a blank after it. A line of a user or a group takes the
// place of the one before; the removal of a user names it and any group.
func snmpServer() *Node {
	level := Enum("noauth", "auth", "priv")
	return Container(nodeSNMP, "",
		List(nodeUser, "snmp-server user {name} {group} v3 [auth {auth} {auth-key} [priv {priv} {priv-key}]]", nodeUserName,
			Grouped(byNameLength), Sorted(), Overwrites(), Remove("no snmp-server user {name} {group} v3"),
			Leaf(nodeUserName, "", String),
			Leaf(nodeGroup, "", String),
			Leaf(nodeAuth, "", Enum("md5", "sha")),
			Leaf(nodeAuthKey, "", snmpKey, Secret(snmpMask)),
			Leaf(nodePriv, "", Enum("des", "3des", "aes 128", "aes 192", "aes 256")),
			Leaf(nodePrivKey, "", snmpKey, Secret(snmpMask)),
		),
		List(nodeGroup, "snmp-server group {name} v3 {level} [read {read}] [write {write}] [notify {notify}]", "name level",
			Grouped(byNameLength), Sorted(), Overwrites(),
			Leaf(nodeUserName, "", String),
			Leaf("level", "", level),
			Leaf("read", "", String),
			Leaf("write", "", String),
			Leaf("notify", "", String),
		),
		List("view", "snmp-server view {name} {oid} {match}", "name oid", Grouped(byNameLength), Sorted(), Overwrites(),
			Leaf(nodeUserName, "", String),
			Leaf("oid", "", String),
			Leaf("match", "", Enum("included", "excluded")),
		),
		// Where the switch stands and whom to ask about it, each the rest
		// of its line; printed after the views.
		Leaf("location", "snmp-server location {}", Text, Overwrites()),
		Leaf("contact", "snmp-server contact {}", Text, Overwrites()),
		// A host of a user the switch lacks makes a group of that name:
		// "snmp-server group reader v3 priv".
		List("host", "snmp-server host {address} version 3 {level} {user}", "address user", Overwrites(), Admits(userOfHost),
			Leaf("address", "", IPv4),
			Leaf("level", "", level),
			Leaf(nodeUser, "", String),
		),
	)
}

func userOfHost(_ *Node, top, _ Tree, value any) error {
	user := value.(Tree)[nodeUser]
	if !named(top, nodeSNMP, nodeUser, user) {
		return fmt.Errorf("SNMP user %v is not configured", user)
	}
	return nil
}

// authenticated reports whether a user has authentication: one the switch
// keeps beside its configuration.
func authenticated(user Tree) bool {
	_, ok := user[nodeAuth]
	return ok
}

// snmpUsers reads the users with authentication as lines, each key as its
// mask.
func snmpUsers(shown string, err error) (string, error) {
	if err != nil && !strings.Contains(shown, agentOff) {
		return "", err
	}
	var b strings.Builder
	for _, m := range shownUserRE.FindAllStringSubmatch(shown, -1) {
		name, auth, priv, group := m[1], m[2], m[3], m[4]
		if auth == noProtocol {
			continue
		}
		if authProtocols[auth] == "" || priv != noProtocol && privProtocols[priv] == "" {
			return "", fmt.Errorf("%q: %w: user %s with the protocols %s and %s", cmdShowSNMPUser, session.ErrUnknownOutput, name, auth, priv)
		}
		fmt.Fprintf(&b, "snmp-server user %s %s v3 auth %s %s", name, group, authProtocols[auth], snmpMask)
		if priv != noProtocol {
			fmt.Fprintf(&b, " priv %s %s", privProtocols[priv], snmpMask)
		}
		b.WriteByte('\n')
	}
	if strings.Count(shown, "User name:") != len(shownUserRE.FindAllStringIndex(shown, -1)) {
		return "", fmt.Errorf("%q: %w: a user without its protocols and group in %q", cmdShowSNMPUser, session.ErrUnknownOutput, shown)
	}
	return b.String(), nil
}

// HeldSNMPKeys is desired with the keys of each user of SNMP that before
// holds with the same group and protocols as before holds them: masked.
// Nothing tells a key of the switch from the one desired, so a plan types
// the keys with the line of a user that is new or changes otherwise, and
// leaves a user alone whose keys alone may differ.
func HeldSNMPKeys(desired, before Tree) Tree {
	snmp, _ := before[nodeSNMP].(Tree)
	held, _ := snmp[nodeUser].([]Tree)
	out := Clone(desired)
	snmp, _ = out[nodeSNMP].(Tree)
	users, _ := snmp[nodeUser].([]Tree)
	for _, user := range users {
		for _, h := range held {
			if h[nodeUserName] != user[nodeUserName] || h[nodeGroup] != user[nodeGroup] || h[nodeAuth] != user[nodeAuth] || h[nodePriv] != user[nodePriv] {
				continue
			}
			for _, key := range []string{nodeAuthKey, nodePrivKey} {
				if _, ok := user[key]; ok {
					user[key] = h[key]
				}
			}
		}
	}
	return out
}
