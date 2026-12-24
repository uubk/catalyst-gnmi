// Package gnoi is what gNOI does on a Catalyst running IOS beside
// restarting it: OS replaces its software with what device.Switch does on
// its CLI, and Ping and Traceroute of System probe from it.
package gnoi

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	ospb "github.com/openconfig/gnoi/os"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	core "github.com/uubk/gnxi-kit/v2/cli/device"
	kit "github.com/uubk/gnxi-kit/v2/cli/gnoi"

	"github.com/uubk/catalyst-gnmi/device"
)

// maxImage bounds an image, which is held in memory until the switch has
// it: an image of a 3560-CX is 23 MB, and its flash holds 122 MB.
const maxImage = 128 << 20

// Software is gNOI OS on the switch.
type Software struct {
	Switch *device.Switch
	// installing tells that an Install runs, from before it takes the file
	// until it ends, so that a second one is refused before its file is
	// held in memory.
	installing atomic.Bool
}

// Install takes the image the request names by its version, which is the
// name of its file as Cisco names the files of a release, like
// "c3560cx-universalk9-mz.152-7.E9.bin", with or without a directory and
// the suffix. A name that is none is INCOMPATIBLE, as is an image for
// another family of switches, and a file that says of itself another
// family or version than its name.
//
// The file is taken whole before any of it goes to the switch, so that one
// cut short or with another hash than kit's HashKey tells never reaches it.
// The switch then gets it by SCP, which SyncProgress tells of, and Validated
// follows once the switch has hashed the file in its flash as the one sent.
// What the flash holds already is Validated without a copy, and the image
// the switch runs without a transfer.
func (o *Software) Install(ctx context.Context, t *kit.Target, stream ospb.OS_InstallServer, req *ospb.TransferRequest) (int64, error) {
	if req.GetStandbySupervisor() {
		return 0, kit.Refuse(ospb.InstallError_NOT_SUPPORTED_ON_BACKUP, "a switch has no standby supervisor")
	}
	img, err := device.ParseImage(req.GetVersion())
	if err != nil {
		return 0, kit.Refuse(ospb.InstallError_INCOMPATIBLE, "%v", err)
	}
	if !o.installing.CompareAndSwap(false, true) {
		return 0, installFailure(device.ErrInstalling)
	}
	defer o.installing.Store(false)
	validated := func(description string) error { return kit.Validated(stream, img.File, description) }
	held, err := o.Switch.Admit(ctx, img, int64(req.GetPackageSize()))
	switch {
	case err != nil:
		return 0, installFailure(err)
	case held != "":
		return 0, validated(held + "; nothing was copied")
	}
	if err := stream.Send(&ospb.InstallResponse{Response: &ospb.InstallResponse_TransferReady{TransferReady: &ospb.TransferReady{}}}); err != nil {
		return 0, err
	}
	image, err := kit.Receive(stream, req.GetPackageSize(), maxImage)
	if err != nil {
		return 0, err
	}
	if err := kit.CheckHash(ctx, image); err != nil {
		return 0, err
	}
	copied, taken := kit.Progress(stream, len(image))
	done, err := o.Switch.Install(ctx, img, image, copied)
	sent := taken()
	if t.Refresh != nil {
		t.Refresh()
	}
	switch {
	case err != nil:
		return sent, installFailure(err)
	case done.Already != "":
		return sent, validated(done.Already + ", with the MD5 " + done.Digest + "; nothing was copied")
	}
	return sent, validated(fmt.Sprintf("the flash holds %s, version %s, %d bytes with the MD5 %s; what the switch boots is as it was",
		img.File, img.Version, len(image), done.Digest))
}

// installFailure is the error of an Install as its stream tells it: an
// InstallError for what the device refuses or fails at, and the error as
// it is where it carries a status.
func installFailure(err error) error {
	switch {
	case errors.Is(err, device.ErrInstalling):
		return kit.Refuse(ospb.InstallError_INSTALL_IN_PROGRESS, "%v", err)
	case errors.Is(err, device.ErrIncompatible):
		return kit.Refuse(ospb.InstallError_INCOMPATIBLE, "%v", err)
	case errors.Is(err, device.ErrTooLarge):
		return kit.Refuse(ospb.InstallError_TOO_LARGE, "%v", err)
	case errors.Is(err, device.ErrCorrupt):
		return kit.Refuse(ospb.InstallError_INTEGRITY_FAIL, "%v", err)
	case errors.Is(err, device.ErrNoSCP):
		return status.Errorf(codes.FailedPrecondition, "%v", err)
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	return kit.Refuse(ospb.InstallError_UNSPECIFIED, "%v", err)
}

// Activate makes the image the request names by its version, the name of
// its file as Install takes it, the one the switch boots, with "boot
// system" and "write memory", and unless no_reboot is set restarts the
// switch as Reboot of System does.
func (o *Software) Activate(ctx context.Context, t *kit.Target, req *ospb.ActivateRequest) (*ospb.ActivateResponse, error) {
	failed := func(kind ospb.ActivateError_Type, detail string) (*ospb.ActivateResponse, error) {
		return kit.ActivateFailed(kind, detail), nil
	}
	switch {
	case req.GetStandbySupervisor():
		return failed(ospb.ActivateError_NOT_SUPPORTED_ON_BACKUP, "a switch has no standby supervisor")
	case req.GetBootConfig() != nil:
		return nil, status.Error(codes.InvalidArgument, "boot_config is not supported: the switch boots its saved configuration")
	}
	img, err := device.ParseImage(req.GetVersion())
	if err != nil {
		return failed(ospb.ActivateError_NON_EXISTENT_VERSION, err.Error())
	}
	err = o.Switch.Activate(ctx, img)
	if t.Refresh != nil {
		t.Refresh()
	}
	switch {
	case errors.Is(err, device.ErrNotInstalled):
		return failed(ospb.ActivateError_NON_EXISTENT_VERSION, err.Error())
	case errors.Is(err, device.ErrIncompatible):
		return nil, status.Errorf(codes.FailedPrecondition, "nothing is activated: %v", err)
	case err != nil:
		return nil, err
	}
	if !req.GetNoReboot() {
		err := o.Switch.Reboot(ctx, core.RebootOptions{Message: "gNOI OS Activate of " + img.File})
		if err != nil {
			st, _ := status.FromError(err)
			return nil, status.Errorf(st.Code(), "%s is activated, but the switch is not restarted: %s", img.File, st.Message())
		}
	}
	return &ospb.ActivateResponse{Response: &ospb.ActivateResponse_ActivateOk{ActivateOk: &ospb.ActivateOK{}}}, nil
}

// Verify tells the file of the image the switch runs and, where the image
// activated last is not the one it restarted into, why.
func (o *Software) Verify(ctx context.Context, _ *kit.Target, _ *ospb.VerifyRequest) (*ospb.VerifyResponse, error) {
	sw, err := o.Switch.Software(ctx)
	if err != nil {
		return nil, err
	}
	if sw.Running == "" {
		return nil, status.Error(codes.Unavailable, "\"show version\" does not tell the file of the image the switch runs")
	}
	return &ospb.VerifyResponse{
		Version:               sw.Running,
		ActivationFailMessage: sw.ActivationFailure,
		VerifyStandby: &ospb.VerifyStandby{State: &ospb.VerifyStandby_StandbyState{
			StandbyState: &ospb.StandbyState{State: ospb.StandbyState_UNSUPPORTED},
		}},
	}, nil
}
