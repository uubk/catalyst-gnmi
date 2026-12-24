package device

import (
	"context"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/uubk/gnxi-kit/v2/cli/conf"

	"github.com/uubk/catalyst-gnmi/ios"
)

// ClientKey is a key an account logs in with over SSH, as the switch holds
// it: by the MD5 of the key, as ios.KeyDigest makes it, with a comment of
// one word.
type ClientKey struct {
	Account, Digest, Comment string
}

// chainPath is where the configuration holds the client keys.
var chainPath = []conf.PathElem{{Name: "ip"}, {Name: "ssh"}, {Name: ios.PubkeyChain}}

// ClientKeys reads the client keys of the switch from its configuration,
// read now.
func (s *Switch) ClientKeys(ctx context.Context) ([]ClientKey, error) {
	snap, err := s.Read(ctx)
	if err != nil {
		return nil, err
	}
	r, err := conf.Resolve(s.Root(), snap.Tree, chainPath)
	if err != nil {
		return nil, nil
	}
	chain, _ := r.Value.(conf.Tree)
	var keys []ClientKey
	accounts, _ := chain[ios.PubkeyUser].([]conf.Tree)
	for _, a := range accounts {
		name, _ := a[ios.PubkeyName].(string)
		hashes, _ := a[ios.PubkeyHash].([]conf.Tree)
		for _, h := range hashes {
			k := ClientKey{Account: name}
			k.Digest, _ = h[ios.PubkeyDigest].(string)
			k.Comment, _ = h[ios.PubkeyNote].(string)
			keys = append(keys, k)
		}
	}
	return keys, nil
}

// SetClientKeys makes keys the client keys of the switch, in place of all
// it held, as one change of its configuration. A comment of several words
// is typed as one, with "_" for what stands between them.
func (s *Switch) SetClientKeys(ctx context.Context, keys []ClientKey) error {
	var accounts []conf.Tree
	byName := map[string]int{}
	for _, k := range keys {
		i, ok := byName[k.Account]
		if !ok {
			i = len(accounts)
			byName[k.Account] = i
			accounts = append(accounts, conf.Tree{ios.PubkeyName: k.Account})
		}
		h := conf.Tree{ios.PubkeyDigest: k.Digest}
		if note := strings.Join(strings.Fields(k.Comment), "_"); note != "" {
			h[ios.PubkeyNote] = note
		}
		hashes, _ := accounts[i][ios.PubkeyHash].([]conf.Tree)
		accounts[i][ios.PubkeyHash] = append(hashes, h)
	}
	edit := func(tree conf.Tree) (conf.Tree, error) {
		var err error
		if len(accounts) > 0 {
			tree, err = conf.Replace(s.Root(), tree, chainPath, conf.Tree{ios.PubkeyUser: accounts})
		} else {
			tree, err = conf.Delete(s.Root(), tree, chainPath)
		}
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "the client keys: %v", err)
		}
		return tree, nil
	}
	if _, err := s.Change(ctx, edit, func(context.Context) error { return nil }); err != nil {
		return err
	}
	s.LogOf(ctx).Warn("client keys replaced", "keys", len(keys))
	return nil
}
