package device

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // the switch hashes a file with MD5 and nothing else
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	core "github.com/uubk/gnxi-kit/v2/cli/device"
	"github.com/uubk/gnxi-kit/v2/cli/session"

	"github.com/uubk/catalyst-gnmi/state"
)

// Commands of the software, as a 3560-CX on 15.2(7)E9 takes them.
const (
	cmdDir      = "dir flash:"
	cmdShowBoot = "show boot"
	// flash is where the images are, as "show boot" and "show version"
	// name it.
	flash     = "flash:/"
	imageFile = ".bin"
	// lineBoot sets the image the switch boots. It takes a file the flash
	// does not hold, prints nothing, and is no line of the configuration:
	// "show boot" tells of it at once.
	lineBoot = "boot system " + flash
	// "verify /md5 flash:/f <md5>" prints dots, then "Verified (flash:/f) =
	// <md5>", or "%Error verifying flash:/f" with the two digests;
	// "delete /force flash:/f" prints nothing.
	cmdVerify = "verify /md5 " + flash
	cmdDelete = "delete /force " + flash
	verified  = "Verified ("
	// hashBase and hashRate bound "verify /md5": the switch hashes 23 MB
	// in 21 s.
	hashBase = 30 * time.Second
	hashRate = 512 << 10
)

var (
	// imageRE is the name of an image as Cisco names the files of a
	// release: "c3560cx-universalk9-mz.152-7.E9.bin" is the image
	// universalk9 of the family c3560cx in version 15.2(7)E9.
	imageRE = regexp.MustCompile(`^(c[0-9a-z]+)-[a-z0-9_]+-mz\.([0-9]{2})([0-9]+)-([0-9]+[a-z]?)\.([A-Za-z0-9]+)\.bin$`)
	// familyRE and versionRE read what an image says of itself, in clear:
	// "CW_FAMILY$C3560CX$" and "CW_VERSION$15.2(7)E5$".
	familyRE  = regexp.MustCompile(`CW_FAMILY\$([^$\x00-\x1f]{1,64})\$`)
	versionRE = regexp.MustCompile(`CW_VERSION\$([^$\x00-\x1f]{1,64})\$`)
	// dirRE is a file "dir flash:" lists: "    7  -rwx    22962176  Jun 29
	// 2022 13:46:47 +00:00  c3560cx-universalk9-mz.152-7.E5.bin".
	dirRE = regexp.MustCompile(`^\s*[0-9]+\s+-\S+\s+([0-9]+)\s+.*\s(\S+)$`)
	// freeRE is its last line: "122185728 bytes total (75536896 bytes
	// free)".
	freeRE = regexp.MustCompile(`^([0-9]+) bytes total \(([0-9]+) bytes free\)`)
	// bootRE is the images the switch boots, the first that loads: "BOOT
	// path-list      : flash:/c3560cx-universalk9-mz.152-7.E9.bin", several
	// with ";" between.
	bootRE = regexp.MustCompile(`(?m)^BOOT path-list\s*:[ \t]*(.*)$`)
)

// Errors of Install and Activate.
var (
	// ErrInstalling reports that an image is being copied already.
	ErrInstalling = errors.New("an image is being installed")
	// ErrIncompatible reports a file that does not fit the switch, or of
	// which the gateway cannot tell.
	ErrIncompatible = errors.New("the file does not fit the switch")
	// ErrTooLarge reports a file the flash has no room for.
	ErrTooLarge = errors.New("the file is larger than the flash has room for")
	// ErrNotInstalled reports an image the flash does not hold.
	ErrNotInstalled = errors.New("the flash does not hold the image")
	// ErrCorrupt reports a file the flash holds otherwise than it was sent.
	ErrCorrupt = errors.New("the switch does not hold the file as it was sent")
	// ErrNoSCP reports a switch that takes no file.
	ErrNoSCP = errors.New(`the switch takes no file over SCP: its configuration lacks "ip scp server enable"`)
)

// Image names a software image.
type Image struct {
	// File is its file in the flash, Family the switches it runs on, as
	// its name says in lower case, and Version its version as the switch
	// prints one, like 15.2(7)E9.
	File, Family, Version string
}

// ParseImage reads the name of an image: that of its file, with or without
// a directory before it and ".bin" after it.
func ParseImage(name string) (Image, error) {
	file := path.Base(strings.TrimPrefix(strings.TrimSpace(name), "flash:"))
	if !strings.HasSuffix(file, imageFile) {
		file += imageFile
	}
	m := imageRE.FindStringSubmatch(file)
	if m == nil {
		return Image{}, fmt.Errorf("%q is no name of an image of IOS, like c3560cx-universalk9-mz.152-7.E9.bin", name)
	}
	return Image{File: file, Family: m[1], Version: fmt.Sprintf("%s.%s(%s)%s", m[2], m[3], m[4], m[5])}, nil
}

// holds checks that data is the image its name says: the file itself tells
// its family and its version.
func (i Image) holds(data []byte) error {
	family, version := familyRE.FindSubmatch(data), versionRE.FindSubmatch(data)
	switch {
	case family == nil || version == nil:
		return fmt.Errorf("%w: the file tells neither a family nor a version, as an image of IOS does", ErrIncompatible)
	case !strings.EqualFold(string(family[1]), i.Family) || string(version[1]) != i.Version:
		return fmt.Errorf("%w: the file is %s for %s, not %s for %s as its name says", ErrIncompatible, version[1], family[1], i.Version, i.Family)
	}
	return nil
}

// running is the software the switch runs, as "show version" told last.
type running struct {
	// file is the file it was loaded from, without its directory, family
	// the family of its image in lower case and version its version; each
	// empty where unknown.
	file, family, version string
}

// activation is the image Activate made the one to boot, and what came of
// it at the restart after. Owned with mu.
type activation struct {
	file    string
	pending bool
	failure string
}

// settle judges the activation by the software the switch restarted into.
func (a *activation) settle(now running) {
	if !a.pending {
		return
	}
	a.pending, a.failure = false, ""
	if now.file != a.file {
		a.failure = fmt.Sprintf("the switch restarted into %s, not into %s, which was activated", now.file, a.file)
	}
}

// learnRunning takes the software the switch runs from "show version".
func (s *Switch) learnRunning(version string) {
	image, v, file := state.Running(version)
	family, _, _ := strings.Cut(image, "-")
	r := running{family: strings.ToLower(family), version: v}
	if file != "" {
		r.file = path.Base(strings.TrimPrefix(file, "flash:"))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.software = r
}

// Software is the software of the switch: what it runs, what its flash
// holds, and what it boots.
type Software struct {
	// Running is the file of the image the switch runs, Family the family
	// of that image and Version its version. Each is empty where "show
	// version" does not tell.
	Running, Family, Version string
	// Files are the sizes of the files of the flash, by name, and Free the
	// bytes it has free.
	Files map[string]int64
	Free  int64
	// Boot are the files the switch boots, the first that loads.
	Boot []string
	// ActivationFailure tells why the image activated last is not the one
	// the switch restarted into; empty where it is, or none was.
	ActivationFailure string
}

// Software reads the software of the switch.
func (s *Switch) Software(ctx context.Context) (Software, error) {
	if err := s.Acquire(ctx); err != nil {
		return Software{}, err
	}
	defer s.Release()
	return s.readSoftware(ctx)
}

// readSoftware is Software with the turn held.
func (s *Switch) readSoftware(ctx context.Context) (Software, error) {
	sess, err := s.Session(ctx)
	if err != nil {
		return Software{}, status.Errorf(codes.Unavailable, "cannot read the software of the switch: %v", err)
	}
	var sw Software
	for _, read := range []struct {
		command string
		take    func(text string) bool
	}{
		{cmdDir, sw.takeDir},
		{cmdShowBoot, sw.takeBoot},
	} {
		text, err := sess.Exec(ctx, read.command)
		if err != nil {
			s.DropUnlessSynced(err)
			return Software{}, status.Errorf(codes.Unavailable, "cannot read the software of the switch: %v", err)
		}
		if !read.take(text) {
			return Software{}, status.Errorf(codes.Unavailable, "%q: %v: %q", read.command, session.ErrUnknownOutput, strings.TrimSpace(text))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sw.Running, sw.Family, sw.Version = s.software.file, s.software.family, s.software.version
	sw.ActivationFailure = s.activation.failure
	return sw, nil
}

// takeDir reads "dir flash:"; false for a text without its last line.
func (f *Software) takeDir(text string) bool {
	f.Files = map[string]int64{}
	told := false
	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, " \r\n")
		if m := dirRE.FindStringSubmatch(l); m != nil {
			f.Files[m[2]], _ = strconv.ParseInt(m[1], 10, 64)
		}
		if m := freeRE.FindStringSubmatch(l); m != nil {
			f.Free, _ = strconv.ParseInt(m[2], 10, 64)
			told = true
		}
	}
	return told
}

// takeBoot reads "show boot"; false for a text without the images to boot.
func (f *Software) takeBoot(text string) bool {
	m := bootRE.FindStringSubmatch(text)
	if m == nil {
		return false
	}
	f.Boot = nil
	for _, file := range strings.Split(m[1], ";") {
		if file = strings.TrimSpace(file); file != "" {
			f.Boot = append(f.Boot, path.Base(strings.TrimPrefix(file, "flash:")))
		}
	}
	return true
}

// fits checks that img is for the family of the switch.
func (f Software) fits(img Image) error {
	switch {
	case f.Family == "":
		return fmt.Errorf("%w: \"show version\" does not tell the family of the switch", ErrIncompatible)
	case img.Family != f.Family:
		return fmt.Errorf("%w: %s is for %s, and the switch runs an image for %s", ErrIncompatible, img.File, img.Family, f.Family)
	}
	return nil
}

// scpPath is where the configuration says that the switch takes a file
// over SCP.
var scpPath = []conf.PathElem{{Name: "ip"}, {Name: "scp"}, {Name: "server-enable"}}

// takesFiles is ErrNoSCP for a switch whose configuration, as it is
// served, does not have it take a file.
func (s *Switch) takesFiles() error {
	snap, _ := s.Current()
	if snap == nil {
		return status.Error(codes.Unavailable, "the configuration of the switch is not read yet")
	}
	if r, err := conf.Resolve(s.Root(), snap.Tree, scpPath); err != nil || r.Value != true {
		return ErrNoSCP
	}
	return nil
}

// unreloaded is the software of a switch that awaits no reload: one in the
// middle of a copy leaves a file half written.
func (s *Switch) unreloaded(ctx context.Context) (Software, error) {
	if err := s.Acquire(ctx); err != nil {
		return Software{}, err
	}
	defer s.Release()
	if s.RebootAwaited() {
		return Software{}, core.ErrRestarting
	}
	sw, err := s.readSoftware(ctx)
	if err != nil {
		return Software{}, err
	}
	if !s.Asked(ctx) {
		return Software{}, status.Error(codes.Unavailable, "the switch cannot be asked whether a reload is scheduled")
	}
	if s.GuardStatus() != core.GuardNone {
		return Software{}, status.Errorf(codes.FailedPrecondition, "nothing is copied: %s", s.GuardState())
	}
	return sw, nil
}

// Admit checks img, a file of size bytes or of an unknown size for zero,
// against the switch before any of it is sent. held tells that the switch
// runs it already. Its errors are ErrIncompatible, ErrTooLarge and
// ErrNoSCP, or carry a status.
func (s *Switch) Admit(ctx context.Context, img Image, size int64) (held string, err error) {
	sw, err := s.Software(ctx)
	if err != nil {
		return "", err
	}
	if err := sw.fits(img); err != nil {
		return "", err
	}
	if sw.Running == img.File {
		return fmt.Sprintf("the switch runs %s", img.File), nil
	}
	if _, there := sw.Files[img.File]; there {
		// What the file holds shows once the image is here to compare.
		return "", nil
	}
	if size > sw.Free {
		return "", fmt.Errorf("%w: %d bytes, and it has %d free", ErrTooLarge, size, sw.Free)
	}
	return "", s.takesFiles()
}

// Installed is what Install did.
type Installed struct {
	// Already tells that the flash held the image before: nothing was
	// copied.
	Already string
	// Digest is the MD5 the switch computed of the file.
	Digest string
}

// Install copies the image data of img to the flash of the switch with
// Options.Upload, over a connection beside the session, and has the switch
// hash it. copied is told how much of it the switch has taken.
//
// The file must say of itself what its name says. A file of its name that
// the flash holds already is hashed: the same one is left as it is, and
// another one is refused, as SCP writes over it without asking and the
// switch may boot it. A file that does not hash as it was sent is deleted
// again. What the switch boots is left alone: Activate sets it.
//
// The session is held only to ask: changes and reads go on meanwhile.
func (s *Switch) Install(ctx context.Context, img Image, data []byte, copied func(sent int64)) (Installed, error) {
	if s.opts.Upload == nil {
		return Installed{}, errors.New("the gateway has no way to copy a file to the switch")
	}
	if !s.installing.CompareAndSwap(false, true) {
		return Installed{}, ErrInstalling
	}
	defer s.installing.Store(false)
	// The copy runs beside the turn: one the gateway retires meanwhile
	// sees installing set, or this sees it retired.
	if why := s.Retirement(); why != nil {
		return Installed{}, why.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, s.opts.FlashWait)
	defer cancel()
	sw, err := s.unreloaded(ctx)
	if err != nil {
		return Installed{}, err
	}
	if err := sw.fits(img); err != nil {
		return Installed{}, err
	}
	if err := img.holds(data); err != nil {
		return Installed{}, err
	}
	sum := md5.Sum(data) //nolint:gosec // the switch hashes a file with MD5 and nothing else
	digest, size := hex.EncodeToString(sum[:]), int64(len(data))
	log := s.LogOf(ctx).With("file", img.File, "bytes", size)
	if have, there := sw.Files[img.File]; there {
		if err := s.hashed(ctx, img.File, digest, have); err != nil {
			return Installed{}, fmt.Errorf("%w: the flash holds a file %s of %d bytes that is not the one sent (%w), and a copy writes over it: delete it on the switch first",
				ErrIncompatible, img.File, have, err)
		}
		return Installed{Already: fmt.Sprintf("the flash holds %s already", img.File), Digest: digest}, nil
	}
	if size > sw.Free {
		return Installed{}, fmt.Errorf("%w: %d bytes, and it has %d free", ErrTooLarge, size, sw.Free)
	}
	if err := s.takesFiles(); err != nil {
		return Installed{}, err
	}
	log.Warn("copying a software image to the switch")
	up := session.Upload{Remote: flash + img.File, Name: img.File, Size: size, Data: bytes.NewReader(data), Progress: copied}
	if err := s.opts.Upload(ctx, up); err != nil {
		err = fmt.Errorf("copying the image: %w", err)
		log.Warn("the image was not copied", "error", err)
		return Installed{}, s.discarded(ctx, img.File, err)
	}
	if err := s.hashed(ctx, img.File, digest, size); err != nil {
		log.Warn("the image copied is not the one sent", "error", err)
		return Installed{}, s.discarded(ctx, img.File, err)
	}
	log.Info("the flash holds the image", "md5", digest)
	return Installed{Digest: digest}, nil
}

// hashed has the switch hash file, of size bytes, and checks that it is
// digest: ErrCorrupt where it is not, with what the switch says.
func (s *Switch) hashed(ctx context.Context, file, digest string, size int64) error {
	if err := s.Acquire(ctx); err != nil {
		return err
	}
	defer s.Release()
	sess, err := s.Session(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "cannot have the switch hash %s: %v", file, err)
	}
	command := cmdVerify + file + " " + digest
	text, err := sess.ExecWithin(ctx, command, hashBase+time.Duration(size/hashRate)*time.Second)
	switch {
	case errors.Is(err, session.ErrRejected):
		return fmt.Errorf("%w: %v", ErrCorrupt, err)
	case err != nil:
		s.DropUnlessSynced(err)
		return status.Errorf(codes.Unavailable, "cannot have the switch hash %s: %v", file, err)
	case !strings.Contains(text, verified+flash+file+") = "+digest):
		return fmt.Errorf("%w: %q: %v: %q", ErrCorrupt, command, session.ErrUnknownOutput, strings.TrimSpace(text))
	}
	return nil
}

// discarded deletes file, which a failed copy may have left in the flash,
// and returns why, the reason of the failure: with what the switch says
// where it does not delete the file.
func (s *Switch) discarded(ctx context.Context, file string, why error) error {
	// The copy may have failed because ctx ended; the file is deleted all
	// the same.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	left := func(err error) error {
		return fmt.Errorf("%w; what the flash holds of %s is not deleted (%v): delete it on the switch", why, file, err)
	}
	if err := s.Acquire(ctx); err != nil {
		return left(err)
	}
	defer s.Release()
	sess, err := s.Session(ctx)
	if err != nil {
		return left(err)
	}
	sw, err := s.readSoftware(ctx)
	if err != nil {
		return left(err)
	}
	if _, there := sw.Files[file]; !there {
		return why
	}
	if _, err := sess.Exec(ctx, cmdDelete+file); err != nil {
		s.DropUnlessSynced(err)
		return left(err)
	}
	return fmt.Errorf("%w; what the flash held of %s is deleted", why, file)
}

// Activate makes img the image the switch boots, with "boot system" and
// "write memory", without which a reload asks whether to save, and checks
// what "show boot" tells then. The flash must hold the image
// (ErrNotInstalled), and the running configuration must be the saved one
// (FailedPrecondition): Activate saves no change of others.
func (s *Switch) Activate(ctx context.Context, img Image) error {
	if err := s.Acquire(ctx); err != nil {
		return err
	}
	defer s.Release()
	if s.RebootAwaited() {
		return core.ErrRestarting
	}
	sw, err := s.readSoftware(ctx)
	if err != nil {
		return err
	}
	if err := sw.fits(img); err != nil {
		return err
	}
	if _, there := sw.Files[img.File]; !there {
		return fmt.Errorf("%w %s", ErrNotInstalled, img.File)
	}
	log := s.LogOf(ctx).With("file", img.File)
	if len(sw.Boot) != 1 || sw.Boot[0] != img.File {
		snap, err := s.Reread(ctx)
		if err != nil {
			return status.Errorf(codes.Unavailable, "cannot read the configuration of the switch: %v", err)
		}
		s.ReadSaved(ctx)
		switch differs, known := s.SavedState(); {
		case !known:
			return status.Error(codes.Unavailable, "nothing is activated: the saved configuration cannot be read, and activating saves the running one")
		case differs:
			return status.Error(codes.FailedPrecondition, "nothing is activated: the running configuration differs from the saved one, and activating saves it: save it first")
		}
		if err := core.TypedStatus(s.TypeConfig(ctx, []session.Line{{Text: lineBoot + img.File}}), "the image is not activated"); err != nil {
			return err
		}
		if err := s.WriteMemory(ctx, snap.Tree); err != nil {
			return status.Errorf(codes.Unavailable, "the switch boots %s, but whether its configuration is saved is unknown: %v", img.File, err)
		}
		after, err := s.readSoftware(ctx)
		if err != nil {
			return err
		}
		if len(after.Boot) != 1 || after.Boot[0] != img.File {
			return status.Errorf(codes.Internal, "after %q the switch boots %v, not %s", lineBoot+img.File, after.Boot, img.File)
		}
		log.Warn("the switch boots another image at its next reload", "before", sw.Boot)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activation = activation{file: img.File, pending: sw.Running != img.File}
	return nil
}
