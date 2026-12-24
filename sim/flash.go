package sim

import (
	"bufio"
	"crypto/md5" //nolint:gosec // the switch hashes a file with MD5
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
)

// Commands and texts of the flash.
const (
	cmdDir       = "dir flash:"
	cmdShowBoot  = "show boot"
	cmdVerify    = "verify /md5 flash:/"
	cmdDelete    = "delete /force flash:/"
	lineBoot     = "boot system flash:/"
	scpSink      = "scp -t "
	flashPath    = "flash:/"
	dirHeader    = "Directory of flash:/\n\n"
	dirRow       = "%5d  -rwx  %10d  Dec 23 2026 16:14:13 +00:00  %s\n"
	dirFooter    = "\n%d bytes total (%d bytes free)\n"
	bootList     = "BOOT path-list      : %s\nConfig file         : flash:/config.text\nPrivate Config file : flash:/private-config.text\nEnable Break        : yes\nManual Boot         : no\n"
	verifiedText = "Done!\nVerified (flash:/%s) = %s\n\n"
	notVerified  = "Done!\n%%Error verifying flash:/%s\nComputed signature  = %s\nSubmitted signature = %s\n\n\n"
	noSuchHash   = "%%Error computing MD5 hash flash:/%s (No such file or directory)\n"
	noSuchDelete = "%%Error deleting flash:/%s (No such file or directory)\n"
	scpDisabled  = "Administratively disabled."
	scpNoRoom    = "%Error writing flash (No space left on device)"
)

// imageVersion reads the version from the name of an image:
// "c3560cx-universalk9-mz.152-7.E9.bin" is 15.2(7)E9.
var imageVersion = regexp.MustCompile(`-mz\.([0-9]{2})([0-9]+)-([0-9]+)\.([A-Za-z0-9]+)\.bin$`)

// Flash is the flash of a Switch. Set its fields before the first
// connection.
type Flash struct {
	// Files are the files, by name, and Total the bytes the flash holds.
	Files map[string][]byte
	Total int64
	// Boot are the files the switch boots, the first that is there, and
	// Running the image it runs.
	Boot    []string
	Running string
	// DropAfter, when set, cuts the connection of an SCP copy after that
	// many bytes, and leaves them in the flash. Corrupt makes the flash
	// hold a file otherwise than it was sent.
	DropAfter int64
	Corrupt   bool
}

// Image is an image file as the gateway takes one: it says its family and
// the version of its name in clear.
func Image(name string) []byte {
	version := ""
	if m := imageVersion.FindStringSubmatch(name); m != nil {
		version = fmt.Sprintf("%s.%s(%s)%s", m[1], m[2], m[3], m[4])
	}
	family, _, _ := strings.Cut(name, "-")
	return []byte("MZIP\x00CW_BEGIN$$\x00CW_IMAGE$" + strings.ToUpper(family) + "-UNIVERSALK9-M$\x00CW_FAMILY$" + strings.ToUpper(family) +
		"$\x00CW_VERSION$" + version + "$\x00CW_END$$\x00" + strings.Repeat(name, 64))
}

func (f *Flash) version(file string) string {
	if m := imageVersion.FindStringSubmatch(file); m != nil {
		return fmt.Sprintf("%s.%s(%s)%s", m[1], m[2], m[3], m[4])
	}
	return ""
}

func (f *Flash) free() int64 {
	free := f.Total
	for _, data := range f.Files {
		free -= int64(len(data))
	}
	return free
}

// boot makes the first image to boot that is there the one running; with
// none there the switch runs the one it ran. Called with mu of the switch
// held.
func (f *Flash) boot() {
	for _, file := range f.Boot {
		if _, ok := f.Files[file]; ok {
			f.Running = file
			return
		}
	}
}

// Held returns the files of the flash, by name.
func (s *Switch) Held() map[string][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.Flash.Files)
}

// Booting returns the files the switch boots.
func (s *Switch) Booting() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.Flash.Boot)
}

func digest(data []byte) string {
	sum := md5.Sum(data) //nolint:gosec // the switch hashes a file with MD5
	return hex.EncodeToString(sum[:])
}

// flashCommand runs the commands of the flash in privileged EXEC.
func (c *conn) flashCommand(cmd string) (known bool, err error) {
	s, f := c.sw, c.sw.Flash
	if f == nil {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case cmd == cmdDir:
		var b strings.Builder
		b.WriteString(dirHeader)
		for i, name := range slices.Sorted(maps.Keys(f.Files)) {
			fmt.Fprintf(&b, dirRow, i+2, len(f.Files[name]), name)
		}
		fmt.Fprintf(&b, dirFooter, f.Total, f.free())
		return true, c.print(b.String())
	case cmd == cmdShowBoot:
		paths := make([]string, len(f.Boot))
		for i, file := range f.Boot {
			paths[i] = flashPath + file
		}
		return true, c.print(fmt.Sprintf(bootList, strings.Join(paths, ";")))
	case strings.HasPrefix(cmd, cmdVerify):
		file, want, _ := strings.Cut(strings.TrimPrefix(cmd, cmdVerify), " ")
		data, ok := f.Files[file]
		switch got := digest(data); {
		case !ok:
			return true, c.print(fmt.Sprintf(noSuchHash, file))
		case got != want:
			return true, c.print("....." + fmt.Sprintf(notVerified, file, got, want))
		default:
			return true, c.print("....." + fmt.Sprintf(verifiedText, file, got))
		}
	case strings.HasPrefix(cmd, cmdDelete):
		file := strings.TrimPrefix(cmd, cmdDelete)
		if _, ok := f.Files[file]; !ok {
			return true, c.print(fmt.Sprintf(noSuchDelete, file))
		}
		delete(f.Files, file)
		return true, nil
	}
	return false, nil
}

// bootLine runs "boot system" in config mode: the switch takes a file its
// flash does not hold, prints nothing, and keeps the line out of its
// configuration.
func (c *conn) bootLine(cmd string) (known bool, err error) {
	file, ok := strings.CutPrefix(cmd, lineBoot)
	if !ok || c.sw.Flash == nil {
		return false, nil
	}
	c.sw.mu.Lock()
	defer c.sw.mu.Unlock()
	c.sw.Flash.Boot = []string{file}
	return true, nil
}

// exec returns what runs the command of an exec request: the sink of an
// SCP copy.
func (s *Switch) exec(command string) func(io.ReadWriter) (uint32, bool) {
	remote, ok := strings.CutPrefix(command, scpSink)
	if !ok {
		return nil
	}
	return func(rw io.ReadWriter) (uint32, bool) { return s.sink(rw, remote) }
}

// sink takes a file as the sink of "scp file user@host:flash:/name" (the
// rcp protocol), where "ip scp server enable" is set. It writes over a
// file of that name without asking.
func (s *Switch) sink(rw io.ReadWriter, remote string) (status uint32, drop bool) {
	fail := func(text string) (uint32, bool) {
		_, _ = fmt.Fprintf(rw, "\x02%s\n", text)
		return 1, false
	}
	s.mu.Lock()
	scp, _ := s.config().Tree()["ip"].(conf.Tree)
	scp, _ = scp["scp"].(conf.Tree)
	enabled := scp["server-enable"] == true
	s.mu.Unlock()
	name, ok := strings.CutPrefix(remote, flashPath)
	if s.Flash == nil || !enabled || !ok {
		return fail(scpDisabled)
	}
	r := bufio.NewReader(rw)
	if _, err := rw.Write([]byte{0}); err != nil {
		return 1, false
	}
	head, err := r.ReadString('\n')
	if err != nil {
		return 1, false
	}
	fields := strings.Fields(head)
	if len(fields) != 3 || !strings.HasPrefix(fields[0], "C") {
		return fail("unexpected " + strings.TrimSpace(head))
	}
	size, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || size <= 0 {
		return fail("unexpected " + strings.TrimSpace(head))
	}
	s.mu.Lock()
	room := s.Flash.free() + int64(len(s.Flash.Files[name]))
	limit, corrupt := s.Flash.DropAfter, s.Flash.Corrupt
	s.mu.Unlock()
	if size > room {
		return fail(scpNoRoom)
	}
	if _, err := rw.Write([]byte{0}); err != nil {
		return 1, false
	}
	store := func(data []byte) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.Flash.Files[name] = data
	}
	data := make([]byte, size)
	if limit > 0 && limit < size {
		_, _ = io.ReadFull(r, data[:limit])
		store(data[:limit])
		return 1, true
	}
	if _, err := io.ReadFull(r, data); err != nil {
		return 1, false
	}
	if _, err := r.ReadByte(); err != nil {
		return 1, false
	}
	if corrupt {
		data[len(data)-1] ^= 0xff
	}
	store(data)
	_, _ = rw.Write([]byte{0})
	return 0, false
}
