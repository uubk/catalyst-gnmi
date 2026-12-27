// Package sim is a fake Catalyst running IOS 15.2(7)E for tests. It speaks
// the CLI as a WS-C3560CX-8PC-S on 15.2(7)E9 does: prompts and modes, echo,
// enable, the running and the saved configuration, config mode under the
// rollback of "configure terminal revert timer", reloads and their
// questions, and answers scripted per command. It applies the config lines
// it gets by the rules of conf.Config with the grammar of ios, and records
// them. With a Flash it holds files, takes them by SCP and boots the image
// chosen.
//
// The connections to one Switch share its configuration, as sessions on a
// switch do.
package sim

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/fake"

	"github.com/uubk/catalyst-gnmi/ios"
)

// Texts the switch prints.
const (
	lineEnd         = "\r\n"
	invalidInput    = "% Invalid input detected at '^' marker.\n"
	incomplete      = "% Incomplete command.\n"
	passwordPrompt  = "Password: "
	badPassword     = "% Access denied\n"
	runningHeader   = "Building configuration...\n\nCurrent configuration : %d bytes\n!\n"
	startupHeader   = "Using %d out of 524288 bytes\n!\n"
	configEnd       = "end\n"
	enterConfig     = "Enter configuration commands, one per line.  End with CNTL/Z.\n"
	writeDone       = "Building configuration...\n[OK]\n"
	backingUp       = "Rollback Confirmed Change: Backing up current running config to %s\n\n"
	rollingBack     = "Rollback Confirmed Change: rolling to:%s\n\n!Pass 1\n!List of Rollback Commands:\nend\n\n\nTotal number of passes: 1\nRollback Done\n\n"
	noRollback      = "%No Rollback Confirmed Change pending\n\n"
	noSuchFile      = "%%Error deleting %s (No such file or directory)\n"
	saveQuestion    = "\nSystem configuration has been modified. Save? [yes/no]: "
	reloadQuestion  = "Proceed with reload? [confirm]"
	noReload        = "No reload is scheduled.\n"
	noReloadToStop  = "%No reload is scheduled.\n"
	reloadScheduled = "Reload scheduled for %s (in %d minutes) by infra on vty0 (192.0.2.1)\n"
	reloadReason    = "Reload reason: Reload command\n"
	reloadAborted   = "\n\n\n***\n*** --- SHUTDOWN ABORTED ---\n***\n"
	clockLayout     = "15:04:05.000 UTC Mon Jan 2 2006"
	reloadLayout    = "15:04:05 UTC Mon Jan 2 2006"
	archiveLayout   = "Jan-02-15-04-05.000"
)

// Commands the switch knows.
const (
	cmdEnable        = "enable"
	cmdExit          = "exit"
	cmdDisable       = "disable"
	cmdEnd           = "end"
	cmdShowRunning   = "show running-config"
	cmdShowStartup   = "show startup-config"
	cmdShowVersion   = "show version"
	cmdShowReload    = "show reload"
	cmdShowClock     = "show clock"
	cmdShowSystemMTU = "show system mtu"
	cmdShowSNMPUser  = "show snmp user"
	cmdConfigure     = "configure terminal"
	cmdTimed         = "configure terminal revert timer "
	cmdConfirm       = "configure confirm"
	cmdRevert        = "configure revert now"
	cmdReplace       = "configure replace "
	cmdDeleteForce   = "delete /force "
	replaceOptions   = " list force"
	cmdWriteMemory   = "write memory"
	cmdReload        = "reload"
	cmdReloadIn      = "reload in "
	cmdReloadCancel  = "reload cancel"
	cmdTerminal      = "terminal "
)

// firstUptime is how long the switch has run when it is first used.
const firstUptime = 26 * time.Hour

// Keys of the line editor.
const (
	// keyBreak leaves a question, and keyInterrupt stops a command that
	// waits on the network ("Type escape sequence to abort.").
	keyBreak     = 0x03
	keyInterrupt = 0x1e
)

// Switch is a fake switch. Set its fields before the first connection.
type Switch struct {
	// Hostname is the name in the prompt where the configuration sets none.
	Hostname string
	// RunningConfig is the configuration the switch starts with, running
	// and saved.
	RunningConfig string
	// Now is the clock of the switch; nil reads the time of day.
	Now func() time.Time
	// Responses script the answer to a command, keyed by the command as
	// typed without surrounding blanks, in any mode.
	Responses map[string]Response
	// Refuse are config lines the switch refuses, and what it prints for
	// each.
	Refuse map[string]string
	// Sticky are config lines no rollback takes back, as a 3560-CX on
	// 15.2(7)E9 leaves "exec-timeout 0 0" in a line.
	Sticky []string
	// Flash makes the switch hold files, take them by SCP and boot the
	// image chosen.
	Flash *Flash

	mu sync.Mutex
	// cfg is the running configuration, set at first use.
	cfg     *conf.Config
	startup string
	// sizes are the frames in use since the switch started: those of the
	// slow ports, and those of the gigabit ports.
	sizes [2]string
	// modified tells that config mode was entered since the configuration
	// was saved: a reload then asks whether to save.
	modified bool
	// pending is the configuration a rollback returns to, and the name of
	// the file it is kept in; archives counts the files.
	pending  *kept
	archives int
	// archived are the files that configurations were kept in, which
	// stay on the switch until deleted.
	archived map[string]bool
	sticky   []stuck
	lines    []Line
	execs    []string
	saves    int
	booted   time.Time
	boots    int
	reloadAt time.Time
	conns    map[io.Closer]struct{}
}

// kept is a configuration the switch keeps to return to.
type kept struct {
	file, text string
}

// stuck is a sticky line and the mode it was typed in.
type stuck struct {
	block []string
	line  string
}

// Response is a scripted answer to a command.
type Response struct {
	// Output is printed after the echo.
	Output string
	// Running makes the command run until its interrupt key is typed, as
	// a traceroute nobody answers does; Output is printed then.
	Running bool
	// Delay is how long the switch takes before it answers.
	Delay time.Duration
}

// Line is a line typed in config mode.
type Line struct {
	// Mode is the mode the line ran in, as the prompt shows it between
	// parentheses.
	Mode string
	Text string
}

// Lines returns the lines typed in config mode, in order.
func (s *Switch) Lines() []Line {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.lines)
}

// Commands returns the commands typed in privileged EXEC, in order.
func (s *Switch) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.execs)
}

// Saves counts "write memory".
func (s *Switch) Saves() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saves
}

// Boots counts the reloads.
func (s *Switch) Boots() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.boots
}

// Running is the running configuration as the switch prints it.
func (s *Switch) Running() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.printed()
}

// Pending tells whether a rollback is pending.
func (s *Switch) Pending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending != nil
}

// Archived are the files that configurations were kept in and that are
// not deleted, sorted.
func (s *Switch) Archived() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.archived))
}

// Expire runs the pending rollback, as the switch does when its timer runs
// out.
func (s *Switch) Expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollBack()
}

func (s *Switch) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// config is the running configuration. Called with mu held.
func (s *Switch) config() *conf.Config {
	if s.cfg == nil {
		s.load(s.RunningConfig)
		s.start()
		s.startup = s.printed()
		s.booted = s.now().Add(-firstUptime)
	}
	return s.cfg
}

// load makes text the running configuration, with what the switch keeps
// beside it as it is. Called with mu held.
func (s *Switch) load(text string) {
	tree, _ := conf.Parse(ios.Grammar(), text)
	if s.cfg != nil {
		tree = ios.WithBeside(tree, s.cfg.Tree())
	}
	s.cfg = conf.NewConfig(ios.Grammar(), tree)
}

// printed is the running configuration as the switch prints it: without
// what it keeps beside it. Called with mu held.
func (s *Switch) printed() string {
	return conf.NewConfig(ios.Grammar(), ios.WithoutBeside(s.config().Tree())).Text()
}

// mtu is what "show system mtu" prints: the sizes in use since the switch
// started, and those of the configuration where they differ. Called with
// mu held.
func (s *Switch) mtu() string {
	mtu, jumbo := ios.FrameSizes(s.config().Tree())
	var b strings.Builder
	for i, size := range []struct{ name, due string }{{"System", mtu}, {"System Jumbo", jumbo}} {
		fmt.Fprintf(&b, "%s MTU size is %s bytes\n", size.name, s.sizes[i])
		if size.due != s.sizes[i] {
			fmt.Fprintf(&b, "On next reload, %s MTU will be %s bytes\n", size.name, size.due)
		}
	}
	return b.String() + "System Alternate MTU size is 1500 bytes\nRouting MTU size is 1500 bytes\n"
}

// start takes the sizes of the frames the configuration holds into use.
// Called with mu held.
func (s *Switch) start() {
	s.sizes[0], s.sizes[1] = ios.FrameSizes(s.cfg.Tree())
}

// rollBack returns to the configuration kept, but for the sticky lines
// typed since. Called with mu held.
func (s *Switch) rollBack() bool {
	if s.pending == nil {
		return false
	}
	s.load(s.pending.text)
	for _, st := range s.sticky {
		k := s.cfg.Cursor()
		for _, l := range append(slices.Clone(st.block), st.line) {
			_, _ = k.Line(l)
		}
	}
	s.pending, s.sticky = nil, nil
	return true
}

// name is the host name the prompt shows. Called with mu held.
func (s *Switch) name() string {
	if v, ok := s.config().Tree()["hostname"].(string); ok {
		return v
	}
	return s.Hostname
}

// privileged tells whether a login starts in privileged EXEC, as with
// "aaa authorization exec default local". Called with mu held.
func (s *Switch) privileged() bool {
	return ios.Unmanaged(conf.Tree{"vtp": conf.Tree{"mode": "transparent"}, "archive": conf.Tree{"path": "x"}, "aaa": s.config().Tree()["aaa"]}) == ""
}

// Conn returns an in-memory connection to the CLI, logged in. Closing it
// ends the switch's side.
func (s *Switch) Conn() io.ReadWriteCloser {
	client, server := fake.Pipe()
	go func() {
		defer server.Close()
		// An error only ends the connection.
		_ = s.serve(server)
	}()
	return client
}

func (s *Switch) track(c io.Closer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns == nil {
		s.conns = map[io.Closer]struct{}{}
	}
	s.conns[c] = struct{}{}
}

func (s *Switch) untrack(c io.Closer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.conns, c)
}

// serve runs the CLI on rw until the connection ends or the user logs out.
// A reload closes rw.
func (s *Switch) serve(rw io.ReadWriteCloser) error {
	s.track(rw)
	defer s.untrack(rw)
	c := &conn{sw: s, r: bufio.NewReader(rw), w: rw}
	s.mu.Lock()
	c.enabled = s.privileged()
	s.mu.Unlock()
	for {
		if !c.inText() {
			if _, err := io.WriteString(c.w, c.prompt()); err != nil {
				return err
			}
		}
		line, err := c.readLine(true)
		if err != nil {
			return err
		}
		if c.inText() {
			c.record(line)
			if err := c.apply(line); err != nil {
				return err
			}
			continue
		}
		if quit, err := c.do(strings.TrimSpace(line)); quit || err != nil {
			return err
		}
	}
}

type conn struct {
	sw *Switch
	r  *bufio.Reader
	w  io.Writer
	// skipLF drops the "\n" of a "\r\n" line end.
	skipLF  bool
	enabled bool
	// cursor is the place in the running configuration, nil outside config
	// mode; block are the lines that opened the blocks it is in.
	cursor *conf.Cursor
	block  []string
}

func (c *conn) prompt() string {
	c.sw.mu.Lock()
	defer c.sw.mu.Unlock()
	name := c.sw.name()
	switch {
	case c.cursor != nil:
		return name + "(" + c.mode() + ")#"
	case c.enabled:
		return name + "#"
	}
	return name + ">"
}

// mode is the config mode the prompt shows.
func (c *conn) mode() string {
	if m := c.cursor.Mode(); m != "" {
		return m
	}
	return "config"
}

func (c *conn) inText() bool { return c.cursor != nil && c.cursor.InText() }

// print writes text with "\r\n" line ends.
func (c *conn) print(text string) error {
	if text == "" {
		return nil
	}
	_, err := io.WriteString(c.w, strings.ReplaceAll(text, "\n", lineEnd))
	return err
}

// readLine reads a line ended by "\r", "\n" or "\r\n", echoing what is
// typed if echo is set, and the line end always.
func (c *conn) readLine(echo bool) (string, error) {
	var line, out []byte
	for {
		b, err := c.r.ReadByte()
		if err != nil {
			return "", err
		}
		if c.skipLF {
			c.skipLF = false
			if b == '\n' {
				continue
			}
		}
		end := b == '\r' || b == '\n'
		switch {
		case end:
			c.skipLF = b == '\r'
			out = append(out, lineEnd...)
		case echo:
			line = append(line, b)
			out = append(out, b)
		default:
			line = append(line, b)
		}
		if len(out) > 0 && (end || c.r.Buffered() == 0) {
			if _, err := c.w.Write(out); err != nil {
				return "", err
			}
			out = out[:0]
		}
		if end {
			return string(line), nil
		}
	}
}

// key reads one key, as the answer to "[confirm]" is.
func (c *conn) key() (byte, error) {
	b, err := c.r.ReadByte()
	if err != nil {
		return 0, err
	}
	return b, c.print("\n")
}

// record notes a line typed in config mode.
func (c *conn) record(line string) {
	c.sw.mu.Lock()
	defer c.sw.mu.Unlock()
	c.sw.lines = append(c.sw.lines, Line{Mode: c.mode(), Text: line})
}

// unknown is what the switch prints for a command it does not know: the
// command again, a caret, and the refusal.
func (c *conn) unknown(cmd string) error {
	return c.print(cmd + "\n^\n" + invalidInput + "\n")
}

// do runs a command and reports whether the session ends.
func (c *conn) do(cmd string) (quit bool, err error) {
	switch {
	case cmd == "":
		return false, nil
	case c.cursor != nil:
		c.record(cmd)
	case c.enabled:
		c.sw.mu.Lock()
		c.sw.execs = append(c.sw.execs, cmd)
		c.sw.mu.Unlock()
	}
	if r, scripted := c.sw.Responses[cmd]; scripted {
		time.Sleep(r.Delay)
		for r.Running {
			b, err := c.r.ReadByte()
			if err != nil {
				return true, err
			}
			if b == keyInterrupt {
				break
			}
		}
		return false, c.print(r.Output)
	}
	switch {
	case c.cursor != nil:
		return false, c.configLine(cmd)
	case c.enabled:
		return c.exec(cmd)
	case cmd == cmdExit:
		return true, nil
	case cmd == cmdEnable:
		return false, c.enable()
	case strings.HasPrefix(cmd, cmdTerminal):
		return false, nil
	}
	return false, c.unknown(cmd)
}

// enable asks for the password of "enable secret" where the configuration
// holds one.
func (c *conn) enable() error {
	c.sw.mu.Lock()
	held := ios.EnablePassword(c.sw.config().Tree())
	c.sw.mu.Unlock()
	if held != "" {
		if err := c.print(passwordPrompt); err != nil {
			return err
		}
		got, err := c.readLine(false)
		if err != nil {
			return err
		}
		if !ios.SamePassword(held, got) {
			return c.print(badPassword)
		}
	}
	c.enabled = true
	return nil
}

// exec runs a command of privileged EXEC.
func (c *conn) exec(cmd string) (quit bool, err error) {
	s := c.sw
	if known, quit, err := c.reloadCommand(cmd); known {
		return quit, err
	}
	if known, err := c.flashCommand(cmd); known {
		return false, err
	}
	switch {
	case cmd == cmdExit:
		return true, nil
	case cmd == cmdDisable:
		c.enabled = false
		return false, nil
	case cmd == cmdEnable, strings.HasPrefix(cmd, cmdTerminal):
		return false, nil
	case cmd == cmdShowRunning:
		s.mu.Lock()
		text := s.printed()
		s.mu.Unlock()
		return false, c.print(fmt.Sprintf(runningHeader, len(text)) + ended(text) + "\n")
	case cmd == cmdShowStartup:
		s.mu.Lock()
		s.config()
		text := s.startup
		s.mu.Unlock()
		return false, c.print(fmt.Sprintf(startupHeader, len(text)) + ended(text) + "\n")
	case cmd == cmdShowVersion:
		return false, c.print(s.version())
	case cmd == cmdShowSystemMTU:
		s.mu.Lock()
		text := s.mtu()
		s.mu.Unlock()
		return false, c.print(text)
	case cmd == cmdShowSNMPUser:
		s.mu.Lock()
		text := ios.ShownUsers(s.config().Tree())
		s.mu.Unlock()
		return false, c.print(text)
	case cmd == cmdShowClock:
		return false, c.print(s.now().UTC().Format(clockLayout) + "\n")
	case cmd == cmdWriteMemory:
		s.mu.Lock()
		s.startup, s.modified = s.printed(), false
		s.saves++
		s.mu.Unlock()
		return false, c.print(writeDone)
	case cmd == cmdConfigure:
		c.enter()
		return false, c.print(enterConfig)
	case strings.HasPrefix(cmd, cmdTimed):
		s.mu.Lock()
		s.archives++
		s.pending = &kept{file: fmt.Sprintf("flash:%s-%s-%d", s.name(), s.now().UTC().Format(archiveLayout), s.archives), text: s.printed()}
		s.sticky = nil
		file := s.pending.file
		if s.archived == nil {
			s.archived = map[string]bool{}
		}
		s.archived[file] = true
		s.mu.Unlock()
		c.enter()
		return false, c.print(fmt.Sprintf(backingUp, file) + enterConfig)
	case cmd == cmdConfirm:
		s.mu.Lock()
		was := s.pending
		s.pending, s.sticky = nil, nil
		s.mu.Unlock()
		if was == nil {
			return false, c.print(noRollback)
		}
		return false, nil
	case cmd == cmdRevert:
		s.mu.Lock()
		var file string
		if s.pending != nil {
			file = s.pending.file
		}
		back := s.rollBack()
		s.mu.Unlock()
		if !back {
			return false, c.print(noRollback)
		}
		return false, c.print(fmt.Sprintf(rollingBack, file))
	case strings.HasPrefix(cmd, cmdDeleteForce):
		file := strings.TrimPrefix(cmd, cmdDeleteForce)
		s.mu.Lock()
		was := s.archived[file]
		delete(s.archived, file)
		s.mu.Unlock()
		if !was {
			return false, c.print(fmt.Sprintf(noSuchFile, file))
		}
		return false, nil
	case strings.HasPrefix(cmd, cmdReplace):
		return false, c.unknown(cmd)
	}
	return false, c.unknown(cmd)
}

// ended is a configuration with the line that ends it.
func ended(text string) string {
	if strings.HasSuffix(text, configEnd) {
		return text
	}
	return text + configEnd
}

// enter enters config mode.
func (c *conn) enter() {
	c.sw.mu.Lock()
	defer c.sw.mu.Unlock()
	c.cursor, c.block = c.sw.config().Cursor(), nil
	c.sw.modified = true
}

// configLine runs a line in config mode.
func (c *conn) configLine(cmd string) error {
	if known, err := c.bootLine(cmd); known {
		return err
	}
	if cmd == cmdEnd || cmd == cmdExit && c.cursor.Depth() == 0 {
		c.cursor, c.block = nil, nil
		return nil
	}
	return c.apply(cmd)
}

// apply runs a line on the running configuration.
func (c *conn) apply(cmd string) error {
	s := c.sw
	if text, ok := s.Refuse[cmd]; ok {
		return c.print(text)
	}
	s.mu.Lock()
	depth := c.cursor.Depth()
	effect, err := c.cursor.Line(cmd)
	switch after := c.cursor.Depth(); {
	case err != nil:
	case after > depth:
		c.block = append(c.block, cmd)
	case after < depth:
		c.block = c.block[:after]
	}
	if err == nil {
		s.encrypt(ios.Grammar(), s.cfg.Tree())
	}
	if err == nil && slices.Contains(s.Sticky, cmd) {
		s.sticky = append(s.sticky, stuck{block: slices.Clone(c.block), line: cmd})
	}
	note := ""
	if printNote := effect.Note().Print; err == nil && printNote != nil {
		_, tree := c.cursor.Block()
		note = printNote(cmd, effect.NoteBlock(tree))
	}
	s.mu.Unlock()
	var printed *conf.PrintedError
	switch {
	case errors.Is(err, conf.ErrNoCommand):
		return c.unknown(cmd)
	case errors.As(err, &printed):
		return c.print(printed.Text)
	case err != nil:
		return c.print("% " + err.Error() + "\n")
	}
	return c.print(note)
}

// encrypt holds each key below n in tree that is in clear text in type 6,
// as the switch does under "password encryption aes": encrypted with a
// salt of its own each time it is typed, so that no clear text compares
// with it. Called with mu held.
func (s *Switch) encrypt(n *conf.Node, tree conf.Tree) {
	if !ios.AESEncryption(s.cfg.Tree()) {
		return
	}
	for _, c := range n.Children {
		switch v := tree[c.Name].(type) {
		case conf.Tree:
			s.encrypt(c, v)
		case []conf.Tree:
			for _, e := range v {
				s.encrypt(c, e)
			}
		case string:
			if c.Secret && strings.HasPrefix(c.Mask, type7) && !c.Type.Encrypted(v) {
				salt := make([]byte, 8)
				_, _ = rand.Read(salt)
				tree[c.Name] = type6 + hex.EncodeToString(salt) + hex.EncodeToString([]byte(v))
			}
		}
	}
}

// The prefixes of a key in type 7, as the masks of keys start, and in type 6.
const (
	type7 = "7 "
	type6 = "6 "
)

// version is what "show version" prints, in the lines the gateway reads.
func (s *Switch) version() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, version := "c3560cx-universalk9-mz.152-7.E9.bin", "15.2(7)E9"
	if s.Flash != nil {
		file, version = s.Flash.Running, s.Flash.version(s.Flash.Running)
	}
	up := max(s.now().Sub(s.booted), 0)
	recovery := "enabled"
	if !ios.PasswordRecovery(s.config().Tree()) {
		recovery = "disabled"
	}
	return fmt.Sprintf("Cisco IOS Software, C3560CX Software (C3560CX-UNIVERSALK9-M), Version %s, RELEASE SOFTWARE (fc1)\n"+
		"ROM: Bootstrap program is C3560CX boot loader\n\n"+
		"%s uptime is %d hours, %d minutes\n"+
		"System returned to ROM by power-on\n"+
		"System image file is \"flash:/%s\"\n\n"+
		"cisco WS-C3560CX-8PC-S (APM86XXX) processor (revision Q0) with 524288K bytes of memory.\n"+
		"Model number                    : WS-C3560CX-8PC-S\n\n"+
		"The password-recovery mechanism is %s.\n",
		version, s.name(), int(up.Hours()), int(up.Minutes())%60, file, recovery)
}
