package sim

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"io"

	"golang.org/x/crypto/ssh"

	"github.com/uubk/gnxi-kit/v2/cli/fake"

	"github.com/uubk/catalyst-gnmi/ios"
)

// SSHOptions configure a Server.
type SSHOptions struct {
	// User and Password are the one account. Once the configuration holds
	// a clear text password for the account, that one logs in. The account
	// also logs in with a key of its pubkey-chain, and with no password
	// where "ip ssh server algorithm authentication" leaves passwords out.
	User     string
	Password string
}

// ListenSSH serves the switch over SSH on a free port of 127.0.0.1, as a
// 3560-CX on 15.2(7)E9 does: with an RSA host key and the key exchanges
// of the dialect alone. Close stops it.
func (s *Switch) ListenSSH(opts SSHOptions) (*fake.Server, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("host key: %w", err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return nil, fmt.Errorf("host key: %w", err)
	}
	return fake.Listen(fake.Options{
		Login:        func(user, password string) error { return s.check(opts, user, password) },
		PublicKey:    func(user string, key ssh.PublicKey) error { return s.checkKey(opts, user, key) },
		Shell:        func(rw io.ReadWriteCloser) error { return s.serve(rw) },
		Exec:         s.exec,
		HostKey:      signer,
		KeyExchanges: ios.Dialect().KeyExchanges,
	})
}

func (s *Switch) check(opts SSHOptions, user, password string) error {
	if user != opts.User {
		return fake.ErrBadLogin
	}
	want := opts.Password
	s.mu.Lock()
	tree := s.config().Tree()
	s.mu.Unlock()
	if !ios.PasswordLogin(tree) {
		return fake.ErrBadLogin
	}
	held := ios.LoginPassword(tree, user)
	if clear, ok := ios.ClearText(held); ok && held != "" {
		want = clear
	}
	if password != want {
		return fake.ErrBadLogin
	}
	return nil
}

func (s *Switch) checkKey(opts SSHOptions, user string, key ssh.PublicKey) error {
	s.mu.Lock()
	tree := s.config().Tree()
	s.mu.Unlock()
	if user != opts.User || !ios.KeyLogin(tree, user, key.Marshal()) {
		return fake.ErrBadLogin
	}
	return nil
}
