// Package gateway is the catalyst-gnmi command: the gateway of gnxi-kit for
// Catalyst switches running IOS.
package gateway

import (
	"flag"
	"fmt"
	"io"
	"sync"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	core "github.com/uubk/gnxi-kit/v2/cli/device"
	kit "github.com/uubk/gnxi-kit/v2/cli/gateway"
	kitgnsi "github.com/uubk/gnxi-kit/v2/cli/gnsi"
	"github.com/uubk/gnxi-kit/v2/cli/oper"
	"github.com/uubk/gnxi-kit/v2/metrics"

	"github.com/uubk/catalyst-gnmi/device"
	"github.com/uubk/catalyst-gnmi/gnoi"
	"github.com/uubk/catalyst-gnmi/gnsi"
	"github.com/uubk/catalyst-gnmi/ios"
	"github.com/uubk/catalyst-gnmi/state"
)

// flagStateMaxMACs is the flag of one target that its areas of state take.
const flagStateMaxMACs = "state-max-macs"

// stampedVersion and stampedRevision are what a stamped Bazel build sets
// through x_defs, from bazel/workspace_status.sh.
var stampedVersion, stampedRevision string

// Kind is IOS on a Catalyst as the gateway serves it.
var Kind = sync.OnceValue(func() *kit.Kind {
	return &kit.Kind{
		Name:           "catalyst-gnmi",
		Prefix:         "cat",
		Organization:   ios.Organization,
		Build:          metrics.Build{Version: stampedVersion, Revision: stampedRevision},
		Grammar:        ios.Grammar,
		Module:         ios.YANGModule,
		Dialect:        ios.Dialect,
		State:          stateFlags,
		Replies:        state.Replies,
		Accounts:       kitgnsi.Accounts{List: ios.AccountList, Name: ios.AccountName, Password: ios.AccountPassword},
		LoginPassword:  ios.LoginPassword,
		EnablePassword: ios.EnablePassword,
		ClearPassword:  ios.ClearText,
		PasswordLogin:  ios.PasswordLogin,
		Device:         newDevice,
	}
})

// stateFlags registers the flags of state.Options.
func stateFlags(fs *flag.FlagSet) func() ([]oper.Area, error) {
	var o state.Options
	fs.IntVar(&o.MaxMACs, flagStateMaxMACs, state.DefaultMaxMACs, "the most entries of the MAC address table that are served")
	return func() ([]oper.Area, error) {
		if o.MaxMACs < 0 {
			return nil, fmt.Errorf("-%s takes a number of entries", flagStateMaxMACs)
		}
		return state.Areas(o), nil
	}
}

func newDevice(root *conf.Node, o core.Options, upload kit.Upload) kit.Device {
	sw := device.New(root, device.Options{Options: o, Upload: upload})
	return kit.Device{
		Switch:   sw.Switch,
		Software: &gnoi.Software{Switch: sw},
		Probes:   gnoi.Probes{},
		Keys:     gnsi.Keys{Switch: sw},
		Copying:  sw.Installing,
	}
}

// Main runs the command until SIGINT or SIGTERM. Logs go to stderr.
func Main(args []string, stderr io.Writer) error { return kit.Main(Kind(), args, stderr) }
