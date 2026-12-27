package ios

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/session"
)

// The switch keeps the sizes of the frames it takes beside its
// configuration: it prints no line for them, its rollback leaves them, and
// they hold from the next start. "show system mtu" tells them:
//
//	System MTU size is 1500 bytes
//	On next reload, System MTU will be 1600 bytes
//	System Jumbo MTU size is 1500 bytes
//	On next reload, System Jumbo MTU will be 9198 bytes
//	System Alternate MTU size is 1500 bytes
//	Routing MTU size is 1500 bytes

const (
	cmdShowSystemMTU = "show system mtu"
	lineMTU          = "system mtu"
	lineJumboMTU     = "system mtu jumbo"
	// DefaultMTU is the size of a frame of Ethernet, which the switch
	// takes without a line.
	DefaultMTU = "1500"
)

// The switch keeps whether its boot loader lets a password be recovered
// beside its configuration as well: "no service password-recovery" prints
// no line, not even in "show running-config all", its rollback leaves it,
// and "show version" tells it (15.2(7)E9):
//
//	The password-recovery mechanism is disabled.
const (
	cmdShowVersion       = "show version"
	linePasswordRecovery = "service password-recovery"
)

var recoveryRE = regexp.MustCompile(`(?m)^The password-recovery mechanism is (enabled|disabled)\.\s*$`)

// The names of the nodes the switch keeps beside its configuration.
const (
	nodeSystem           = "system"
	nodeMTU              = "mtu"
	nodeJumboMTU         = "mtu-jumbo"
	nodeService          = "service"
	nodePasswordRecovery = "password-recovery"
)

var (
	mtuRE       = regexp.MustCompile(`(?m)^System MTU size is ([0-9]+) bytes\s*$`)
	nextMTURE   = regexp.MustCompile(`(?m)^On next reload, System MTU will be ([0-9]+) bytes\s*$`)
	jumboRE     = regexp.MustCompile(`(?m)^System Jumbo MTU size is ([0-9]+) bytes\s*$`)
	nextJumboRE = regexp.MustCompile(`(?m)^On next reload, System Jumbo MTU will be ([0-9]+) bytes\s*$`)
)

// mtuNote is what a size that differs from the one in use prints: "Changes
// to the system jumbo MTU will not take effect until the next reload is
// done".
var mtuNote = conf.Note{
	Lines: []*regexp.Regexp{regexp.MustCompile(`^Changes to the system (jumbo )?MTU will not take effect until the next reload is done$`)},
	Print: func(string, conf.Tree) string { return "" },
}

// systemMTU is the sizes of the frames the ports take: those of 10 and 100
// Mbit/s, and those of a gigabit ("jumbo"). A size holds from the next
// start of the switch.
func systemMTU() []any {
	size := func(name, line string, most uint64) *conf.Node {
		return conf.Leaf(name, line+" {}", conf.Uint(1500, most), conf.Overwrites(), conf.Unprinted(DefaultMTU),
			conf.Remove("no "+line), conf.Reload(), conf.Notes(mtuNote), conf.RemoveNotes(mtuNote))
	}
	return []any{size(nodeMTU, lineMTU, 1998), size(nodeJumboMTU, lineJumboMTU, 9198)}
}

// Beside reads what the switch keeps beside its configuration, as the
// lines that set it.
func Beside(ctx context.Context, sess *session.Session) (string, error) {
	text, err := sess.Exec(ctx, cmdShowSystemMTU)
	if err != nil {
		return "", err
	}
	sizes, err := mtuLines(text)
	if err != nil {
		return "", err
	}
	if text, err = sess.Exec(ctx, cmdShowVersion); err != nil {
		return "", err
	}
	recovery, err := recoveryLine(text)
	if err != nil {
		return "", err
	}
	users, err := snmpUsers(sess.Exec(ctx, cmdShowSNMPUser))
	return sizes + recovery + users, err
}

// recoveryLine is what "show version" prints of password recovery as the
// line that sets it, none where it is on, as without a line.
func recoveryLine(text string) (string, error) {
	m := recoveryRE.FindStringSubmatch(text)
	switch {
	case m == nil:
		return "", fmt.Errorf("%q: %w: no state of password recovery in %q", cmdShowVersion, session.ErrUnknownOutput, text)
	case m[1] == "disabled":
		return "no " + linePasswordRecovery + "\n", nil
	}
	return "", nil
}

// PasswordRecovery tells whether tree lets the boot loader recover a
// password.
func PasswordRecovery(tree conf.Tree) bool {
	service, _ := tree[nodeService].(conf.Tree)
	on, ok := service[nodePasswordRecovery].(bool)
	return !ok || on
}

// mtuLines is what "show system mtu" prints as lines: the sizes that hold
// from the next start, or those in use where none waits, but for the size
// the switch takes without a line.
func mtuLines(text string) (string, error) {
	var b strings.Builder
	for _, size := range []struct {
		line     string
		now, due *regexp.Regexp
	}{{lineMTU, mtuRE, nextMTURE}, {lineJumboMTU, jumboRE, nextJumboRE}} {
		m := size.due.FindStringSubmatch(text)
		if m == nil {
			m = size.now.FindStringSubmatch(text)
		}
		if m == nil {
			return "", fmt.Errorf("%q: %w: no size for %q in %q", cmdShowSystemMTU, session.ErrUnknownOutput, size.line, text)
		}
		if m[1] != DefaultMTU {
			fmt.Fprintf(&b, "%s %s\n", size.line, m[1])
		}
	}
	return b.String(), nil
}

// WithoutBeside is tree without what the switch keeps beside its
// configuration: what it prints of it.
func WithoutBeside(tree conf.Tree) conf.Tree { return WithBeside(tree, nil) }

// WithBeside is tree with, of what the switch keeps beside its
// configuration, what from holds: the sizes of frames, password recovery,
// and the users of SNMP with authentication.
func WithBeside(tree, from conf.Tree) conf.Tree {
	out := conf.Clone(tree)
	for _, beside := range []struct {
		container string
		leaves    []string
	}{{nodeSystem, []string{nodeMTU, nodeJumboMTU}}, {nodeService, []string{nodePasswordRecovery}}} {
		block, _ := out[beside.container].(conf.Tree)
		if block == nil {
			block = conf.Tree{}
			out[beside.container] = block
		}
		held, _ := from[beside.container].(conf.Tree)
		for _, leaf := range beside.leaves {
			if value, ok := held[leaf]; ok {
				block[leaf] = value
			} else {
				delete(block, leaf)
			}
		}
	}
	var users []conf.Tree
	for _, of := range []struct {
		holder conf.Tree
		beside bool
	}{{out, false}, {from, true}} {
		snmp, _ := of.holder[nodeSNMP].(conf.Tree)
		list, _ := snmp[nodeUser].([]conf.Tree)
		for _, user := range list {
			if authenticated(user) == of.beside {
				users = append(users, user)
			}
		}
	}
	snmp, _ := out[nodeSNMP].(conf.Tree)
	switch {
	case len(users) > 0 && snmp == nil:
		out[nodeSNMP] = conf.Tree{nodeUser: users}
	case len(users) > 0:
		snmp[nodeUser] = users
	case snmp != nil:
		delete(snmp, nodeUser)
	}
	return out
}

// FrameSizes is the sizes of the frames tree holds: those of the ports of
// 10 and 100 Mbit/s, and those of the gigabit ports.
func FrameSizes(tree conf.Tree) (mtu, jumbo string) {
	system, _ := tree[nodeSystem].(conf.Tree)
	mtu, _ = system[nodeMTU].(string)
	jumbo, _ = system[nodeJumboMTU].(string)
	return cmp.Or(mtu, DefaultMTU), cmp.Or(jumbo, DefaultMTU)
}

// ShownUsers is what "show snmp user" prints for the users tree holds.
func ShownUsers(tree conf.Tree) string {
	snmp, ok := tree[nodeSNMP].(conf.Tree)
	if !ok {
		return agentOff + "\n"
	}
	shown := func(names map[string]string, value any) string {
		for name, line := range names {
			if line == value {
				return name
			}
		}
		return noProtocol
	}
	var b strings.Builder
	list, _ := snmp[nodeUser].([]conf.Tree)
	for _, user := range list {
		fmt.Fprintf(&b, "\nUser name: %v\nEngine ID: 800000090300000000000000\nstorage-type: nonvolatile\t active\nAuthentication Protocol: %s\nPrivacy Protocol: %s\nGroup-name: %v\n",
			user[nodeUserName], shown(authProtocols, user[nodeAuth]), shown(privProtocols, user[nodePriv]), user[nodeGroup])
	}
	return b.String()
}
