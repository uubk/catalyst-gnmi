// Package device is the switch of the gateway: the Switch of gnxi-kit's
// cli/device, which keeps and changes the configuration under the rollback
// of IOS, with what a Catalyst has beside it: its software (Software,
// Install, Activate) and the keys its accounts log in with (ClientKeys,
// SetClientKeys).
package device

import (
	"cmp"
	"context"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	core "github.com/uubk/gnxi-kit/v2/cli/device"
	"github.com/uubk/gnxi-kit/v2/cli/session"

	"github.com/uubk/catalyst-gnmi/ios"
	"github.com/uubk/catalyst-gnmi/state"
)

// defaultFlashWait is how long the switch may take to take an image and to
// hash it. A 3560-CX on 15.2(7)E9 takes 23 MB in under a minute and hashes
// them in 21 s.
const defaultFlashWait = 30 * time.Minute

// Options configure a Switch.
type Options struct {
	core.Options
	// Upload copies a file to the switch over a connection of its own, as
	// session.SCP does; without it no software image is installed.
	Upload func(context.Context, session.Upload) error
	// FlashWait is how long the switch may take to take an image and to
	// hash it.
	FlashWait time.Duration
}

// Switch is one Catalyst running IOS.
type Switch struct {
	*core.Switch
	opts Options
	// installing tells that an image is being copied to the switch.
	installing atomic.Bool

	mu sync.Mutex
	// software is what "show version" told of the software last, and
	// activation the image Activate made the one to boot.
	software   running
	activation activation
}

// errCopying refuses a reload while a file is copied to the switch.
var errCopying = status.Error(codes.FailedPrecondition, "a file is being copied to the switch, and a reload now leaves it half written")

// label is the version of the software "show version" names, as the label
// of what the switch runs. The grammar holds no node only some images take.
func label(showVersion string) (string, conf.Image) {
	_, version, _ := state.Running(showVersion)
	return version, conf.AnyImage
}

// New returns a Switch that reads the configuration below root once Run or
// Change is called. Each change runs under the rollback of the switch
// itself, and none is made to a switch ios.Unmanaged names a reason for.
func New(root *conf.Node, opts Options) *Switch {
	opts.FlashWait = cmp.Or(opts.FlashWait, defaultFlashWait)
	s := &Switch{opts: opts}
	o := opts.Options
	o.Timed = ios.RevertTimer
	o.Admit = ios.Unmanaged
	o.Beside = ios.Beside
	o.Held = func(_ context.Context, desired, before conf.Tree) (conf.Tree, error) {
		return ios.HeldSNMPKeys(desired, before), nil
	}
	o.Version = s.learnRunning
	o.Image = label
	o.Restarted = func() {
		s.mu.Lock()
		s.activation.settle(s.software)
		s.mu.Unlock()
		if opts.Restarted != nil {
			opts.Restarted()
		}
	}
	o.Busy = func() error {
		if s.installing.Load() {
			return errCopying
		}
		return nil
	}
	o.Clock = s.clock
	s.Switch = core.New(root, o)
	return s
}

// Installing tells whether an image is being copied to the switch.
func (s *Switch) Installing() bool { return s.installing.Load() }

// clock reads the time "show clock" prints, in the zones the configuration
// served names.
func (s *Switch) clock(showClock string) (time.Time, bool) {
	var tree conf.Tree
	if snap, _ := s.Current(); snap != nil {
		tree = snap.Tree
	}
	return ios.ParseClock(showClock, ios.Zones(tree))
}
