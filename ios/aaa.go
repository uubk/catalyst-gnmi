package ios

import (
	"errors"

	. "github.com/uubk/gnxi-kit/v2/cli/conf" //nolint:staticcheck // the grammar reads as a table with the constructors unqualified
)

// errNewModel refuses a change of "aaa new-model". Its removal asks
// "Changing configuration back to no aaa new-model is not supported.
// Continue?[confirm]" in the middle of a rollback, which then waits for a
// key nobody types, and with it go the lines that let the gateway log in.
var errNewModel = errors.New(`"aaa new-model" is set and removed on the console, before the gateway manages the switch`)

// username is the local accounts. The switch prints a password as its
// scrypt digest, and no privilege 1, the default. A line typed again
// without a privilege keeps the one the account has. The removal asks
// "This operation will remove all username related configurations with
// same name.Do you want to continue? [confirm]".
func username() *Node {
	return List("username", "username {name} [privilege {privilege}] secret {secret}", "name",
		Overwrites(), Remove("no username {name}"), RemoveAsks(),
		Leaf("name", "", String),
		Leaf("privilege", "", Uint(0, 15), Unprinted("1"), Stays()),
		Leaf("secret", "", secret, Secret(secretMask)),
	)
}

// aaa is the method lists. The switch prints a blank after the methods of
// "aaa authorization".
func aaa() *Node {
	list := func(name, line string, services *Type, extra ...any) *Node {
		return List(name, line, "service list", append([]any{Overwrites(), Remove("no aaa " + name + " {service} {list}"),
			Leaf("service", "", services),
			// "default", or the name of a list a line or a port refers to.
			Leaf("list", "", String),
			LeafList("method", "", String),
		}, extra...)...)
	}
	return Container("aaa", "",
		Flag("new-model", "aaa new-model", Unset("no aaa new-model"),
			Admits(func(*Node, Tree, Tree, any) error { return errNewModel }), AdmitsRemoval(always(errNewModel.Error()))),
		// A group of RADIUS servers by their names, asked in the order
		// typed, which a method list names after "group". Printed before
		// the lists.
		List("group-server-radius", "aaa group server radius {name}", "name", Prompt("config-sg-radius"),
			Leaf("name", "", String),
			LeafList("server-name", "server name {}", String, PerLine(), Ordered()),
		),
		list("authentication", "aaa authentication {service} {list} {method*}", Enum("login", "enable", "dot1x")),
		list("authorization", "aaa authorization {service} {list} {method*}", Enum("exec", "network")),
		list("accounting", "aaa accounting {service} {list} {record} {method*}", Enum("exec", "network", "dot1x", "system"),
			Leaf("record", "", Enum("start-stop", "stop-only", "none")),
		),
		// The records of a session that goes on: with what is new about
		// it, every so many minutes, or both. Printed after the lists.
		Container("accounting-update", "aaa accounting update [newinfo {newinfo}] [periodic {periodic}]", Overwrites(),
			Remove("no aaa accounting update"),
			Flag("newinfo", ""),
			Leaf("periodic", "", Uint(1, 71582)),
		),
		dynamicAuthor(),
		// Printed with "aaa new-model", whatever is typed.
		Leaf("session-id", "aaa session-id {}", Enum("common", "unique"), ReadOnly()),
	)
}

// dynamicAuthor is the RADIUS servers that may end or change a session of
// a device (RFC 5176), each with the key it signs with, and the port the
// switch listens on, 1700 without a line. The switch prints the clients
// before the port, a key as radius prints one, and keeps the block
// without lines.
func dynamicAuthor() *Node {
	return Container("dynamic-author", "aaa server radius dynamic-author", Prompt("config-locsvr-da-radius"),
		List("client", "client {address} server-key {server-key}", "address", Sorted(), Overwrites(), Remove("no client {address}"),
			Leaf("address", "", IPv4),
			Leaf("server-key", "", key, Secret(keyMask)),
		),
		Leaf("port", "port {}", uint16Type, Overwrites(), Unprinted(dynamicAuthorPort), Remove("no port")),
	)
}

// dynamicAuthorPort is the port of dynamicAuthor without a line.
const dynamicAuthorPort = "1700"

// radius is the RADIUS servers by name. A server typed without ports
// prints the old ones, 1645 and 1646. The switch prints a key as it was
// typed, or encrypted after the digit 7 with "service password-encryption";
// it warns of a key typed in clear text, and of a server left without an
// address. The wait for an answer in seconds and the tries after the first
// print between the address and the key.
func radius() *Node {
	return Container("radius", "",
		// What the requests to let a device in hold beside its name: the
		// kind of service asked for (6), the address of the device (8)
		// and the class a server gave it before (25).
		Container("attribute-6", "",
			Flag("on-for-login-auth", "radius-server attribute 6 on-for-login-auth"),
		),
		Container("attribute-8", "",
			Flag("include-in-access-req", "radius-server attribute 8 include-in-access-req"),
		),
		Container("attribute-25", "",
			Flag("access-request-include", "radius-server attribute 25 access-request include"),
		),
		// A server counts as dead after so many seconds without an answer
		// and so many tries in a row, and is then left out for the
		// minutes of deadtime.
		Container("dead-criteria", "radius-server dead-criteria [time {time}] [tries {tries}]", Overwrites(),
			Leaf("time", "", Uint(1, 120)),
			Leaf("tries", "", Uint(1, 100)),
		),
		Leaf("deadtime", "radius-server deadtime {}", Uint(1, 1440), Overwrites()),
		List("server", "radius server {name}", "name", Prompt("config-radius-server"),
			Leaf("name", "", String),
			Container("address", "address ipv4 {host} [auth-port {auth-port}] [acct-port {acct-port}]", Overwrites(),
				Remove("no address ipv4"), Fills(radiusPorts),
				Leaf("host", "", IPv4),
				Leaf("auth-port", "", uint16Type),
				Leaf("acct-port", "", uint16Type),
			),
			Leaf("timeout", "timeout {}", Uint(1, 1000), Overwrites(), Remove("no timeout")),
			Leaf("retransmit", "retransmit {}", Uint(0, 100), Overwrites(), Remove("no retransmit")),
			Leaf("key", "key {}", key, Secret(keyMask), Overwrites(), Remove("no key")),
		),
	)
}

// The ports a RADIUS server has where its line names none.
const (
	radiusAuthPort = "1645"
	radiusAcctPort = "1646"
)

func radiusPorts(_, address Tree) {
	for name, port := range map[string]string{"auth-port": radiusAuthPort, "acct-port": radiusAcctPort} {
		if _, ok := address[name]; !ok {
			address[name] = port
		}
	}
}
