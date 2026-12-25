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

// The names of the nodes the switch keeps beside its configuration.
const (
	nodeSystem   = "system"
	nodeMTU      = "mtu"
	nodeJumboMTU = "mtu-jumbo"
)

// beside are the paths of the nodes the switch keeps beside its
// configuration.
var beside = [][]string{{nodeSystem, nodeMTU}, {nodeSystem, nodeJumboMTU}}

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
	return mtuLines(text)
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
// configuration, what from holds.
func WithBeside(tree, from conf.Tree) conf.Tree {
	out := conf.Clone(tree)
	for _, path := range beside {
		holder, source := out, from
		for _, name := range path[:len(path)-1] {
			source, _ = source[name].(conf.Tree)
			next, ok := holder[name].(conf.Tree)
			if !ok {
				next = conf.Tree{}
				holder[name] = next
			}
			holder = next
		}
		leaf := path[len(path)-1]
		if value, ok := source[leaf]; ok {
			holder[leaf] = value
		} else {
			delete(holder, leaf)
		}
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
