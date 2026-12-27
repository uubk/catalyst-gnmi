package device_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	core "github.com/uubk/gnxi-kit/v2/cli/device"
	"github.com/uubk/gnxi-kit/v2/cli/session"

	"github.com/uubk/catalyst-gnmi/device"
	"github.com/uubk/catalyst-gnmi/ios"
	"github.com/uubk/catalyst-gnmi/sim"
)

const (
	captureFile = "../ios/testdata/c3560cx-base.conf"
	e5          = "c3560cx-universalk9-mz.152-7.E5.bin"
	e9          = "c3560cx-universalk9-mz.152-7.E9.bin"
)

var fast = session.Options{Dialect: ios.Dialect(), Timeout: 5 * time.Second, Settle: 20 * time.Millisecond}

// capture is the configuration of a managed switch that takes files.
func capture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(captureFile)
	if err != nil {
		t.Fatal(err)
	}
	return edited(t, string(data), "ip ssh version 2\n", "ip ssh version 2\nip scp server enable\n",
		"no aaa new-model\n", "aaa new-model\n!\n!\naaa authentication login default local\naaa authorization exec default local\n")
}

// edited is text with each pair of old and new text replaced once.
func edited(t *testing.T, text string, pairs ...string) string {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(text, pairs[i]) {
			t.Fatalf("the text lacks %q", pairs[i])
		}
		text = strings.Replace(text, pairs[i], pairs[i+1], 1)
	}
	return text
}

// bench is a fake switch and a device.Switch on it, which keeps what the
// switch printed of the secrets written as a gateway does.
type bench struct {
	sw      *sim.Switch
	dev     *device.Switch
	written *written
	opts    device.Options
}

// written keeps core.Written in memory.
type written struct {
	mu   sync.Mutex
	data []byte
}

func (w *written) Load(context.Context) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.data == nil {
		return nil, fs.ErrNotExist
	}
	return w.data, nil
}

func (w *written) Save(_ context.Context, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.data = data
	return nil
}

// start runs a gateway's device.Switch on the bench's switch until the
// test ends, as a gateway does after a restart.
func (b *bench) start(t *testing.T) *device.Switch {
	t.Helper()
	d := device.New(ios.Grammar(), b.opts)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return d
}

// newBench starts a bench on a switch that prints running and runs the E9
// image of the two its flash holds, after setup.
func newBench(t *testing.T, running string, setup func(*sim.Switch)) *bench {
	t.Helper()
	b := &bench{written: &written{}, sw: &sim.Switch{Hostname: "sw", RunningConfig: running, Flash: &sim.Flash{
		Files: map[string][]byte{e5: sim.Image(e5), e9: sim.Image(e9), "config.text": []byte("!\n")},
		Total: 1 << 20, Boot: []string{e9}, Running: e9,
	}}}
	if setup != nil {
		setup(b.sw)
	}
	srv, err := b.sw.ListenSSH(sim.SSHOptions{User: "infra", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	opts := device.Options{Options: core.Options{
		Dial:       func(context.Context) (io.ReadWriteCloser, error) { return b.sw.Conn(), nil },
		Session:    fast,
		Save:       true,
		MinBackoff: 5 * time.Millisecond, MaxBackoff: 20 * time.Millisecond,
		Logger:  slog.New(slog.DiscardHandler),
		Written: b.written,
	}}
	opts.Upload = func(ctx context.Context, u session.Upload) error {
		return session.SCP(ctx, session.SSH{Addr: srv.Addr(), User: "infra", Auth: session.PasswordAuth("pw"), HostKey: ssh.FixedHostKey(srv.HostKey()),
			KeyExchanges: ios.Dialect().KeyExchanges, HostKeyAlgorithms: ios.Dialect().HostKeyAlgorithms}, u)
	}
	b.opts = opts
	b.dev = b.start(t)
	if _, err := b.dev.Read(t.Context()); err != nil {
		t.Fatalf("reading the switch: %v", err)
	}
	return b
}

// set returns the edit that sets the leaf at path to value.
func set(value any, path ...string) func(conf.Tree) (conf.Tree, error) {
	elems := make([]conf.PathElem, len(path))
	for i, name := range path {
		elems[i] = conf.PathElem{Name: name}
	}
	return func(tree conf.Tree) (conf.Tree, error) { return conf.Replace(ios.Grammar(), tree, elems, value) }
}

func done(context.Context) error { return nil }

// from are the commands typed since the first of them that is start.
func from(commands []string, start string) []string {
	return commands[max(slices.Index(commands, start), 0):]
}

// A change runs under the rollback of the switch: it is typed after
// "configure terminal revert timer", confirmed once the switch holds it,
// and saved after that. The file the switch kept the configuration from
// before in is deleted.
func TestChangeConfirms(t *testing.T) {
	b := newBench(t, capture(t), nil)
	if _, err := b.dev.Change(t.Context(), set("core-1", "hostname"), done); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.sw.Running(), "hostname core-1\n") || b.sw.Pending() || b.sw.Saves() != 1 {
		t.Errorf("after the change: pending %v, %d saves, running\n%s", b.sw.Pending(), b.sw.Saves(), b.sw.Running())
	}
	typed := from(b.sw.Commands(), "configure terminal revert timer 5")
	var order []string
	for _, c := range typed {
		if c == "configure terminal revert timer 5" || c == "configure confirm" || c == "write memory" {
			order = append(order, c)
		}
	}
	if want := []string{"configure terminal revert timer 5", "configure confirm", "write memory"}; !slices.Equal(order, want) {
		t.Errorf("the commands of the change: %q; want %q among them, in this order", typed, want)
	}
	if got := b.sw.Archived(); len(got) != 0 {
		t.Errorf("after the change the switch keeps %q", got)
	}
}

// A line the switch refuses fails the change with the words of the switch,
// and the switch's own rollback takes back what was typed before it.
func TestChangeRefused(t *testing.T) {
	const refusal = "Command rejected: conflicts with what the switch holds\n"
	b := newBench(t, capture(t), func(sw *sim.Switch) {
		sw.Refuse = map[string]string{"ip domain-name example.org": refusal}
	})
	before := b.sw.Running()
	_, err := b.dev.Change(t.Context(), func(tree conf.Tree) (conf.Tree, error) {
		tree, err := set("core-1", "hostname")(tree)
		if err != nil {
			return nil, err
		}
		return set("example.org", "ip", "domain-name")(tree)
	}, done)
	if status.Code(err) != codes.Aborted || !strings.Contains(err.Error(), strings.TrimSpace(refusal)) {
		t.Fatalf("Change: %v; want Aborted with the words of the switch", err)
	}
	if got := b.sw.Running(); got != before || b.sw.Pending() || b.sw.Saves() != 0 {
		t.Errorf("after the refusal: pending %v, %d saves, running\n%s\nwant\n%s", b.sw.Pending(), b.sw.Saves(), got, before)
	}
	if !slices.Contains(b.sw.Commands(), "configure revert now") {
		t.Errorf("the switch was not told to roll back: %q", b.sw.Commands())
	}
	if got := b.sw.Archived(); len(got) != 0 {
		t.Errorf("after the rollback the switch keeps %q", got)
	}
}

// What the rollback of the switch leaves behind, the gateway takes back
// itself.
func TestChangeRollbackLeftovers(t *testing.T) {
	b := newBench(t, capture(t), func(sw *sim.Switch) {
		sw.Refuse = map[string]string{"ip domain-name example.org": "% Refused\n"}
		sw.Sticky = []string{"hostname core-1"}
	})
	before := b.sw.Running()
	_, err := b.dev.Change(t.Context(), func(tree conf.Tree) (conf.Tree, error) {
		tree, err := set("core-1", "hostname")(tree)
		if err != nil {
			return nil, err
		}
		return set("example.org", "ip", "domain-name")(tree)
	}, done)
	if status.Code(err) != codes.Aborted {
		t.Fatalf("Change: %v; want Aborted", err)
	}
	if got := b.sw.Running(); got != before {
		t.Errorf("after the rollback the switch holds\n%s\nwant\n%s", got, before)
	}
}

// The switch keeps the size of jumbo frames and password recovery beside
// its configuration: it prints no line for them and its rollback leaves
// them. The gateway reads them with the configuration, and takes them back
// itself after a change that fails.
func TestChangeBeside(t *testing.T) {
	const refused = "ip domain-name example.org"
	for _, tc := range []struct {
		name          string
		path          []string
		value, failed any
	}{
		{"jumbo frames", []string{"system", "mtu-jumbo"}, "9198", "9000"},
		{"password recovery", []string{"service", "password-recovery"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			held := func(tree conf.Tree) any {
				block, _ := tree[tc.path[0]].(conf.Tree)
				return block[tc.path[1]]
			}
			b := newBench(t, capture(t), func(sw *sim.Switch) {
				sw.Refuse = map[string]string{refused: "% Refused\n"}
			})
			before := b.sw.Running()
			after, err := b.dev.Change(t.Context(), set(tc.value, tc.path...), done)
			if err != nil {
				t.Fatal(err)
			}
			if held(after.Tree) != tc.value || b.sw.Running() != before {
				t.Errorf("after the change the gateway reads %v, want %v, and the switch prints\n%s\nwant\n%s", held(after.Tree), tc.value, b.sw.Running(), before)
			}

			_, err = b.dev.Change(t.Context(), func(tree conf.Tree) (conf.Tree, error) {
				tree, err := set(tc.failed, tc.path...)(tree)
				if err != nil {
					return nil, err
				}
				return set("example.org", "ip", "domain-name")(tree)
			}, done)
			if status.Code(err) != codes.Aborted {
				t.Fatalf("Change: %v; want Aborted", err)
			}
			now, err := b.dev.Read(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if held(now.Tree) != tc.value {
				t.Errorf("after the change that failed the switch holds %v, want %v", held(now.Tree), tc.value)
			}
		})
	}
}

// Under "password encryption aes" the switch prints a key in type 6, with a
// salt of its own each time it is typed, so no key in clear text compares
// with it. The gateway keeps what the switch printed after writing a key:
// the key stated again is not typed again, and a key changed beside the
// gateway shows in the state tree until a change states it again.
func TestChangeType6Key(t *testing.T) {
	const (
		key, other = "s3cret-key", "other-key"
		path       = "/ios/radius/server[name=nac]/key"
	)
	server := func(k string) func(conf.Tree) (conf.Tree, error) {
		return func(tree conf.Tree) (conf.Tree, error) {
			return conf.Replace(ios.Grammar(), tree, []conf.PathElem{{Name: "radius"}, {Name: "server", Keys: map[string]string{"name": "nac"}}},
				conf.Tree{"name": "nac", "address": conf.Tree{"host": "192.0.2.9", "auth-port": "1812", "acct-port": "1813"}, "key": k})
		}
	}
	held := func(tree conf.Tree) string {
		r, err := conf.Resolve(ios.Grammar(), tree, []conf.PathElem{{Name: "radius"}, {Name: "server", Keys: map[string]string{"name": "nac"}}, {Name: "key"}})
		if err != nil {
			t.Fatal(err)
		}
		v, _ := r.Value.(string)
		return v
	}
	typed := func(b *bench) int {
		n := 0
		for _, l := range b.sw.Lines() {
			if l.Text == "key "+key {
				n++
			}
		}
		return n
	}
	changed := func(b *bench) []string {
		snap, _ := b.dev.State().Current()
		secrets, _ := snap.Tree["secrets"].(conf.Tree)
		c, _ := secrets["changed"].([]string)
		return c
	}
	b := newBench(t, edited(t, capture(t), "hostname ", "password encryption aes\nhostname "), nil)
	for range 2 {
		after, err := b.dev.Change(t.Context(), server(key), done)
		if err != nil {
			t.Fatal(err)
		}
		if got := held(after.Tree); !strings.HasPrefix(got, "6 ") {
			t.Fatalf("the switch holds the key as %q; want type 6", got)
		}
	}
	if n := typed(b); n != 1 {
		t.Errorf("the key, stated twice, was typed %d times; want once", n)
	}
	if c := changed(b); len(c) != 0 {
		t.Errorf("changed secrets %v after the gateway wrote them; want none", c)
	}

	sess, err := session.New(t.Context(), b.sw.Conn(), fast)
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.EnterConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Configure(t.Context(), []session.Line{{Text: "radius server nac"}, {Text: "key " + other}, {Text: "exit"}}); err != nil {
		t.Fatal(err)
	}
	if err := sess.ExitConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()
	if _, err := b.dev.Change(t.Context(), func(tree conf.Tree) (conf.Tree, error) { return tree, nil }, done); err != nil {
		t.Fatal(err)
	}
	if c := changed(b); !slices.Equal(c, []string{path}) {
		t.Errorf("changed secrets %v after a key was typed beside the gateway; want %s", c, path)
	}
	if _, err := b.dev.Change(t.Context(), server(key), done); err != nil {
		t.Fatal(err)
	}
	if n, c := typed(b), changed(b); n != 2 || len(c) != 0 {
		t.Errorf("after the key is stated again it was typed %d times in all, and the changed secrets are %v; want twice and none", n, c)
	}
}

// A gateway that starts again takes what the switch printed of the secrets
// written from the record before it publishes its first read, so a type 6
// key it wrote does not show as one a change types again.
func TestType6KeyAfterRestart(t *testing.T) {
	b := newBench(t, edited(t, capture(t), "hostname ", "password encryption aes\nhostname "), nil)
	if _, err := b.dev.Change(t.Context(), func(tree conf.Tree) (conf.Tree, error) {
		return conf.Replace(ios.Grammar(), tree, []conf.PathElem{{Name: "radius"}, {Name: "server", Keys: map[string]string{"name": "nac"}}},
			conf.Tree{"name": "nac", "address": conf.Tree{"host": "192.0.2.9", "auth-port": "1812", "acct-port": "1813"}, "key": "s3cret-key"})
	}, done); err != nil {
		t.Fatal(err)
	}
	again := b.start(t)
	deadline := time.Now().Add(5 * time.Second)
	for {
		snap, _ := again.State().Current()
		if snap != nil {
			if cache, _ := snap.Tree["cache"].(conf.Tree); cache["read-time"] != nil {
				secrets, _ := snap.Tree["secrets"].(conf.Tree)
				if c, _ := secrets["changed"].([]string); len(c) != 0 {
					t.Fatalf("changed secrets %v after a restart; want none", c)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the gateway did not read the switch after its start")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A key typed beside the gateway under "password encryption aes", which
// the gateway never wrote, prints in type 6, which no key in clear text
// compares with: it shows in the state tree as one a change types again,
// until a change states it.
func TestUnwrittenType6Key(t *testing.T) {
	const (
		key  = "s3cret-key"
		path = "/ios/radius/server[name=nac]/key"
	)
	b := newBench(t, edited(t, capture(t), "hostname ", "password encryption aes\nhostname "), nil)
	sess, err := session.New(t.Context(), b.sw.Conn(), fast)
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.EnterConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	lines := []session.Line{{Text: "radius server nac"}, {Text: "address ipv4 192.0.2.9 auth-port 1812 acct-port 1813"}, {Text: "key " + key}, {Text: "exit"}}
	if _, err := sess.Configure(t.Context(), lines); err != nil {
		t.Fatal(err)
	}
	if err := sess.ExitConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()
	changed := func() []string {
		snap, _ := b.dev.State().Current()
		secrets, _ := snap.Tree["secrets"].(conf.Tree)
		c, _ := secrets["changed"].([]string)
		return c
	}
	if _, err := b.dev.Reread(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c := changed(); !slices.Equal(c, []string{path}) {
		t.Errorf("changed secrets %v with a type 6 key the gateway did not write; want %s", c, path)
	}
	before := len(b.sw.Lines())
	if _, err := b.dev.Change(t.Context(), func(tree conf.Tree) (conf.Tree, error) {
		return conf.Replace(ios.Grammar(), tree, []conf.PathElem{{Name: "radius"}, {Name: "server", Keys: map[string]string{"name": "nac"}}, {Name: "key"}}, key)
	}, done); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(b.sw.Lines()[before:], func(l sim.Line) bool { return l.Text == "key "+key }) {
		t.Errorf("the key stated in clear text was not typed again: %v", b.sw.Lines()[before:])
	}
	if c := changed(); len(c) != 0 {
		t.Errorf("changed secrets %v after a change stated the key; want none", c)
	}
}

// The switch keeps a user of SNMP with authentication beside its
// configuration, with keys nothing shows. The gateway types the keys with
// a user that is new or whose key differs from the one it wrote, leaves a
// user alone that it holds, and removes one that a change that failed made.
func TestChangeSNMPUser(t *testing.T) {
	const (
		refused = "ntp server 192.0.2.7"
		typed   = "snmp-server user reader default v3 auth sha one priv aes 128 two"
	)
	userKey := func(name, priv string) func(conf.Tree) (conf.Tree, error) {
		return func(tree conf.Tree) (conf.Tree, error) {
			return conf.Replace(ios.Grammar(), tree, []conf.PathElem{{Name: "snmp-server"}, {Name: "user", Keys: map[string]string{"name": name}}},
				conf.Tree{"name": name, "group": "default", "auth": "sha", "auth-key": "one", "priv": "aes 128", "priv-key": priv})
		}
	}
	user := func(name string) func(conf.Tree) (conf.Tree, error) { return userKey(name, "two") }
	users := func(tree conf.Tree) []conf.Tree {
		snmp, _ := tree["snmp-server"].(conf.Tree)
		list, _ := snmp["user"].([]conf.Tree)
		return list
	}
	lines := func(b *bench) int {
		n := 0
		for _, l := range b.sw.Lines() {
			if strings.Contains(l.Text, "snmp-server user ") {
				n++
			}
		}
		return n
	}
	b := newBench(t, capture(t), func(sw *sim.Switch) {
		sw.Refuse = map[string]string{refused: "% Refused\n"}
	})
	before := b.sw.Running()
	for range 2 {
		after, err := b.dev.Change(t.Context(), user("reader"), done)
		if err != nil {
			t.Fatal(err)
		}
		if held := users(after.Tree); len(held) != 1 || held[0]["auth-key"] == "one" || b.sw.Running() != before {
			t.Fatalf("the gateway reads the users %v, and the switch prints\n%s\nwant\n%s", held, b.sw.Running(), before)
		}
	}
	if got := b.sw.Lines(); lines(b) != 1 || !slices.ContainsFunc(got, func(l sim.Line) bool { return l.Text == typed }) {
		t.Errorf("the lines typed for one user, set twice: %v; want %q once", got, typed)
	}
	if _, err := b.dev.Change(t.Context(), userKey("reader", "three"), done); err != nil {
		t.Fatal(err)
	}
	if got := b.sw.Lines(); lines(b) != 2 || !slices.ContainsFunc(got, func(l sim.Line) bool {
		return l.Text == "snmp-server user reader default v3 auth sha one priv aes 128 three"
	}) {
		t.Errorf("the lines typed after the user's priv key changed: %v; want the user again with the new key", got)
	}

	_, err := b.dev.Change(t.Context(), func(tree conf.Tree) (conf.Tree, error) {
		tree, err := user("writer")(tree)
		if err != nil {
			return nil, err
		}
		return conf.Replace(ios.Grammar(), tree, []conf.PathElem{{Name: "ntp"}, {Name: "server", Keys: map[string]string{"address": "192.0.2.7"}}},
			conf.Tree{"address": "192.0.2.7"})
	}, done)
	if status.Code(err) != codes.Aborted || lines(b) != 4 {
		t.Fatalf("Change: %v after %d lines of users; want Aborted after the line of the user and that of its removal", err, lines(b))
	}
	now, err := b.dev.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if held := users(now.Tree); len(held) != 1 || held[0]["name"] != "reader" {
		t.Errorf("after the change that failed the switch holds the users %v, want reader alone", held)
	}
}

// A switch the rollback does not protect is not changed.
func TestChangeUnmanaged(t *testing.T) {
	b := newBench(t, edited(t, capture(t), "vtp mode transparent\n", ""), nil)
	_, err := b.dev.Change(t.Context(), set("core-1", "hostname"), done)
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "VTP server") {
		t.Fatalf("Change: %v; want FailedPrecondition that names the VTP mode", err)
	}
	if len(b.sw.Lines()) != 0 {
		t.Errorf("lines were typed: %v", b.sw.Lines())
	}
}

// An image goes to the flash by SCP and is hashed there; one the flash
// holds is hashed alone.
func TestInstall(t *testing.T) {
	const e7 = "c3560cx-universalk9-mz.152-7.E7.bin"
	image := func(t *testing.T, name string) device.Image {
		img, err := device.ParseImage(name)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	t.Run("copied", func(t *testing.T) {
		b := newBench(t, capture(t), nil)
		var sent int64
		got, err := b.dev.Install(t.Context(), image(t, e7), sim.Image(e7), func(n int64) { sent = n })
		if err != nil || got.Already != "" || len(got.Digest) != 32 {
			t.Fatalf("Install = %+v, %v", got, err)
		}
		if !bytes.Equal(b.sw.Held()[e7], sim.Image(e7)) || sent != int64(len(sim.Image(e7))) {
			t.Errorf("the flash holds %d bytes of the image, and %d were told", len(b.sw.Held()[e7]), sent)
		}
		if !slices.Equal(b.sw.Booting(), []string{e9}) {
			t.Errorf("the switch boots %v", b.sw.Booting())
		}
	})
	t.Run("held already", func(t *testing.T) {
		b := newBench(t, capture(t), nil)
		got, err := b.dev.Install(t.Context(), image(t, e5), sim.Image(e5), func(int64) { t.Error("bytes were copied") })
		if err != nil || got.Already == "" {
			t.Fatalf("Install = %+v, %v", got, err)
		}
	})
	t.Run("another file of the name", func(t *testing.T) {
		b := newBench(t, capture(t), func(sw *sim.Switch) { sw.Flash.Files[e5] = []byte("another one") })
		_, err := b.dev.Install(t.Context(), image(t, e5), sim.Image(e5), func(int64) { t.Error("bytes were copied") })
		if !errors.Is(err, device.ErrIncompatible) || !strings.Contains(err.Error(), "%Error verifying") {
			t.Fatalf("Install: %v; want ErrIncompatible with the words of the switch", err)
		}
		if string(b.sw.Held()[e5]) != "another one" {
			t.Error("the file of the flash was touched")
		}
	})
	t.Run("not what its name says", func(t *testing.T) {
		b := newBench(t, capture(t), nil)
		if _, err := b.dev.Install(t.Context(), image(t, e7), sim.Image(e5), nil); !errors.Is(err, device.ErrIncompatible) {
			t.Fatalf("Install: %v; want ErrIncompatible", err)
		}
	})
	t.Run("another family", func(t *testing.T) {
		const other = "c2960x-universalk9-mz.152-7.E7.bin"
		b := newBench(t, capture(t), nil)
		if _, err := b.dev.Install(t.Context(), image(t, other), sim.Image(other), nil); !errors.Is(err, device.ErrIncompatible) {
			t.Fatalf("Install: %v; want ErrIncompatible", err)
		}
	})
	t.Run("no room", func(t *testing.T) {
		b := newBench(t, capture(t), func(sw *sim.Switch) { sw.Flash.Total = 6000 })
		if _, err := b.dev.Install(t.Context(), image(t, e7), sim.Image(e7), nil); !errors.Is(err, device.ErrTooLarge) {
			t.Fatalf("Install: %v; want ErrTooLarge", err)
		}
	})
	t.Run("no SCP", func(t *testing.T) {
		b := newBench(t, edited(t, capture(t), "ip scp server enable\n", ""), nil)
		if _, err := b.dev.Install(t.Context(), image(t, e7), sim.Image(e7), nil); !errors.Is(err, device.ErrNoSCP) {
			t.Fatalf("Install: %v; want ErrNoSCP", err)
		}
	})
	t.Run("held otherwise than sent", func(t *testing.T) {
		b := newBench(t, capture(t), func(sw *sim.Switch) { sw.Flash.Corrupt = true })
		_, err := b.dev.Install(t.Context(), image(t, e7), sim.Image(e7), func(int64) {})
		if !errors.Is(err, device.ErrCorrupt) || !strings.Contains(err.Error(), "is deleted") {
			t.Fatalf("Install: %v; want ErrCorrupt, and the file deleted", err)
		}
		if _, there := b.sw.Held()[e7]; there {
			t.Error("the flash still holds the file")
		}
	})
	t.Run("cut off", func(t *testing.T) {
		b := newBench(t, capture(t), func(sw *sim.Switch) { sw.Flash.DropAfter = 100 })
		_, err := b.dev.Install(t.Context(), image(t, e7), sim.Image(e7), func(int64) {})
		if err == nil || !strings.Contains(err.Error(), "is deleted") {
			t.Fatalf("Install: %v; want the copy failed, and the file deleted", err)
		}
		if _, there := b.sw.Held()[e7]; there {
			t.Error("the flash still holds what came of the file")
		}
	})
}

// Activate makes an image of the flash the one the switch boots and saves,
// so that a reload asks nothing; the restart after tells what came of it.
func TestActivate(t *testing.T) {
	img, err := device.ParseImage(e5)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("activated", func(t *testing.T) {
		b := newBench(t, capture(t), nil)
		if err := b.dev.Activate(t.Context(), img); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(b.sw.Booting(), []string{e5}) || b.sw.Saves() != 1 {
			t.Fatalf("the switch boots %v after %d saves", b.sw.Booting(), b.sw.Saves())
		}
		if err := b.dev.Reboot(t.Context(), core.RebootOptions{}); err != nil {
			t.Fatalf("Reboot: %v", err)
		}
		sw := awaitRunning(t, b, e5)
		if sw.ActivationFailure != "" {
			t.Errorf("the activation failed: %s", sw.ActivationFailure)
		}
	})
	t.Run("booted another", func(t *testing.T) {
		b := newBench(t, capture(t), nil)
		if err := b.dev.Activate(t.Context(), img); err != nil {
			t.Fatal(err)
		}
		// The image is gone at the reload, and the switch runs what it ran.
		delete(b.sw.Flash.Files, e5)
		if err := b.dev.Reboot(t.Context(), core.RebootOptions{}); err != nil {
			t.Fatalf("Reboot: %v", err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			sw, err := b.dev.Software(t.Context())
			if err == nil && b.sw.Boots() == 1 && sw.ActivationFailure != "" {
				if !strings.Contains(sw.ActivationFailure, e9) || !strings.Contains(sw.ActivationFailure, e5) {
					t.Errorf("the failure %q names neither image", sw.ActivationFailure)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("no activation failure is told: %+v, %v", sw, err)
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	t.Run("not in the flash", func(t *testing.T) {
		b := newBench(t, capture(t), func(sw *sim.Switch) { delete(sw.Flash.Files, e5) })
		if err := b.dev.Activate(t.Context(), img); !errors.Is(err, device.ErrNotInstalled) {
			t.Fatalf("Activate: %v; want ErrNotInstalled", err)
		}
		if !slices.Equal(b.sw.Booting(), []string{e9}) {
			t.Errorf("the switch boots %v", b.sw.Booting())
		}
	})
	t.Run("unsaved changes of others", func(t *testing.T) {
		b := newBench(t, capture(t), nil)
		conn := b.sw.Conn()
		defer conn.Close()
		if _, err := io.WriteString(conn, "configure terminal\nhostname other\nend\n"); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(b.sw.Running(), "hostname other\n") {
			if time.Now().After(deadline) {
				t.Fatal("the line typed beside the gateway did not arrive")
			}
			time.Sleep(5 * time.Millisecond)
		}
		if err := b.dev.Activate(t.Context(), img); status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("Activate: %v; want FailedPrecondition", err)
		}
		if !slices.Equal(b.sw.Booting(), []string{e9}) || b.sw.Saves() != 0 {
			t.Errorf("the switch boots %v after %d saves", b.sw.Booting(), b.sw.Saves())
		}
	})
}

// awaitRunning waits until the switch is back from a reload and runs file.
func awaitRunning(t *testing.T, b *bench, file string) device.Software {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		sw, err := b.dev.Software(t.Context())
		if err == nil && sw.Running == file {
			return sw
		}
		if time.Now().After(deadline) {
			t.Fatalf("the switch does not run %s: %+v, %v", file, sw, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The client keys are those of the configuration, by account, and are set
// as one change of it.
func TestClientKeys(t *testing.T) {
	b := newBench(t, capture(t), nil)
	keys := []device.ClientKey{
		{Account: "infra", Digest: "0123456789ABCDEF0123456789ABCDEF", Comment: "a laptop"},
		{Account: "infra", Digest: "FEDCBA9876543210FEDCBA9876543210"},
		{Account: "ops", Digest: "00112233445566778899AABBCCDDEEFF", Comment: "ops@example"},
	}
	if err := b.dev.SetClientKeys(t.Context(), keys); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"ip ssh pubkey-chain\n", "  username infra\n", "   key-hash ssh-rsa 0123456789ABCDEF0123456789ABCDEF a_laptop\n", "  username ops\n"} {
		if !strings.Contains(b.sw.Running(), line) {
			t.Errorf("the switch lacks %q:\n%s", line, b.sw.Running())
		}
	}
	got, err := b.dev.ClientKeys(t.Context())
	keys[0].Comment = "a_laptop"
	if err != nil || !slices.Equal(got, keys) {
		t.Errorf("ClientKeys = %+v, %v; want %+v", got, err, keys)
	}
	if err := b.dev.SetClientKeys(t.Context(), keys[2:]); err != nil {
		t.Fatal(err)
	}
	if got, err := b.dev.ClientKeys(t.Context()); err != nil || !slices.Equal(got, keys[2:]) {
		t.Errorf("ClientKeys = %+v, %v; want %+v", got, err, keys[2:])
	}
	if err := b.dev.SetClientKeys(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if got, err := b.dev.ClientKeys(t.Context()); err != nil || len(got) != 0 || strings.Contains(b.sw.Running(), "pubkey-chain") {
		t.Errorf("after all keys are removed: %+v, %v\n%s", got, err, b.sw.Running())
	}
}

// The clock is read in the zone the configuration names.
func TestTime(t *testing.T) {
	at := time.Date(2026, 12, 23, 19, 15, 17, 640e6, time.UTC)
	b := newBench(t, capture(t), func(sw *sim.Switch) { sw.Now = func() time.Time { return at } })
	if got, err := b.dev.Time(t.Context()); err != nil || !got.Equal(at) {
		t.Errorf("Time = %v, %v; want %v", got, err, at)
	}
}

// The switch is labeled with the version of the software it runs, which the
// status of its target tells.
func TestSoftwareLabel(t *testing.T) {
	b := newBench(t, capture(t), nil)
	if _, err := b.dev.Time(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := b.dev.Stats().Software; got != "15.2(7)E9" {
		t.Errorf("the software is labeled %q", got)
	}
}
