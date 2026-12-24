// Package gnsi is what gNSI Credentialz rotates on a Catalyst running IOS
// beside passwords: the keys its accounts log in with.
package gnsi

import (
	"context"

	crpb "github.com/openconfig/gnsi/credentialz"
	"golang.org/x/crypto/ssh"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kit "github.com/uubk/gnxi-kit/v2/cli/gnsi"

	"github.com/uubk/catalyst-gnmi/device"
	"github.com/uubk/catalyst-gnmi/ios"
)

// Keys are the SSH keys of the switch. Each account logs in with up to two
// RSA keys, which the configuration holds by their MD5: a key the switch
// held before a rotation is one without its key, and goes back as its
// digest. Host keys are not generated.
type Keys struct {
	Switch *device.Switch
}

// Takes is true for RSA keys: a 3560-CX on 15.2(7)E9 logs in with those of
// 2048, 3072 and 4096 bits, and refuses any other kind ("% SSH: keytype not
// supported ssh-ed25519").
func (Keys) Takes(kind crpb.KeyType) bool {
	switch kind {
	case crpb.KeyType_KEY_TYPE_RSA_2048, crpb.KeyType_KEY_TYPE_RSA_3072, crpb.KeyType_KEY_TYPE_RSA_4096:
		return true
	}
	return false
}

func (Keys) Kinds() string { return "the switch logs in with RSA keys" }

func (Keys) Shared() bool { return false }

func (Keys) MaxClientKeys() int { return ios.MaxClientKeys }

func (k Keys) ClientKeys(ctx context.Context) ([]kit.ClientKey, error) {
	held, err := k.Switch.ClientKeys(ctx)
	if err != nil || held == nil {
		return nil, err
	}
	out := make([]kit.ClientKey, len(held))
	for i, h := range held {
		out[i] = kit.ClientKey{Account: h.Account, Hash: h.Digest, Comment: h.Comment}
	}
	return out, nil
}

func (k Keys) SetClientKeys(ctx context.Context, keys []kit.ClientKey) error {
	out := make([]device.ClientKey, len(keys))
	for i, key := range keys {
		out[i] = device.ClientKey{Account: key.Account, Digest: key.Hash, Comment: key.Comment}
		if key.Key != nil {
			out[i].Digest = ios.KeyDigest(key.Key.Marshal())
		}
	}
	return k.Switch.SetClientKeys(ctx, out)
}

func (Keys) CanGenerate(crpb.KeyGen) bool { return false }

func (Keys) GenerateHostKeys(context.Context, []crpb.KeyGen, ssh.PublicKey) (*crpb.GenerateKeysResponse, error) {
	return nil, status.Error(codes.Unimplemented, "the gateway generates no host key on this kind of switch: "+
		`"crypto key generate rsa modulus 2048 label <name>" and "ip ssh rsa keypair-name <name>" on its CLI replace it`)
}
