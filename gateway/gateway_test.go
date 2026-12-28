package gateway

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	ospb "github.com/openconfig/gnoi/os"
	spb "github.com/openconfig/gnoi/system"
	crpb "github.com/openconfig/gnsi/credentialz"
	"golang.org/x/crypto/ssh"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kitaccess "github.com/uubk/gnxi-kit/v2/access"
	"github.com/uubk/gnxi-kit/v2/auth"
	kit "github.com/uubk/gnxi-kit/v2/cli/gateway"
	"github.com/uubk/gnxi-kit/v2/cli/reach"
	"github.com/uubk/gnxi-kit/v2/gnmitest"
	"github.com/uubk/gnxi-kit/v2/testkit"

	"github.com/uubk/catalyst-gnmi/ios"
	"github.com/uubk/catalyst-gnmi/sim"
)

const (
	captureFile = "../ios/testdata/c3560cx-base.conf"
	targetName  = "lab"
	user        = "infra"
	passwordKey = "password"
	e7          = "c3560cx-universalk9-mz.152-7.E7.bin"
	e9          = "c3560cx-universalk9-mz.152-7.E9.bin"
	pingCommand = "ping 192.0.2.1 repeat 5 timeout 2"
	pingOutput  = "Type escape sequence to abort.\nSending 5, 100-byte ICMP Echos to 192.0.2.1, timeout is 2 seconds:\n!!!!!\nSuccess rate is 100 percent (5/5), round-trip min/avg/max = 1/2/4 ms\n"
)

// served is a gateway for one fake switch, and its clients.
type served struct {
	sw     *sim.Switch
	gnmi   gpb.GNMIClient
	system spb.SystemClient
	os     ospb.OSClient
	creds  crpb.CredentialzClient
	// own reaches the gateway's own model.
	own gpb.GNMIClient
}

// serve serves a fake switch that holds the capture as a switch the
// gateway manages does, with "ip scp server enable", runs the E9 image and
// answers one ping.
func serve(t *testing.T) served {
	t.Helper()
	return serveSwitch(t, managed(t), false)
}

// managed is the capture as a switch the gateway manages holds it.
func managed(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile(captureFile)
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer(
		"ip ssh version 2\n", "ip ssh version 2\nip scp server enable\n",
		"no aaa new-model\n", "aaa new-model\n!\n!\naaa authentication login default local\naaa authorization exec default local\n",
	).Replace(string(text))
}

// serveSwitch serves a fake switch that holds running. With targets, the
// gateway reads its switch from the targets of its settings, as it does for
// several, and keeps the passwords of the switch itself.
func serveSwitch(t *testing.T, running string, targets bool) served {
	t.Helper()
	sw := &sim.Switch{Hostname: "sw", RunningConfig: running,
		Responses: map[string]sim.Response{pingCommand: {Output: pingOutput}},
		Flash:     &sim.Flash{Files: map[string][]byte{e9: sim.Image(e9)}, Total: 1 << 20, Boot: []string{e9}, Running: e9}}
	const password = "pw-4d1e"
	srv, err := sw.ListenSSH(sim.SSHOptions{User: user, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	dir, secrets, settings := t.TempDir(), t.TempDir(), t.TempDir()
	host, port, _ := net.SplitHostPort(srv.Addr())
	knownHosts := filepath.Join(dir, "known_hosts")
	for file, data := range map[string]string{
		knownHosts:                          "[" + host + "]:" + port + " " + string(ssh.MarshalAuthorizedKey(srv.HostKey())),
		filepath.Join(secrets, passwordKey): password + "\n",
		filepath.Join(secrets, passwordKey+"."+targetName): password,
		filepath.Join(settings, "gateway.json"): `{"gateway":{"target":[{"name":"` + targetName + `","switch":"` + srv.Addr() +
			`","user":"` + user + `","known-hosts":"` + knownHosts + `","save":true,"state":"none"}]}}`,
	} {
		if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := testkit.NewPKI(t)
	var o kit.Options
	if targets {
		o, err = kit.ParseFlags(t.Context(), Kind(), []string{"-settings", settings, "-secrets", secrets, "-tls", p.TLS}, io.Discard)
	} else {
		o, err = kit.Options{
			Kind:   Kind(),
			Name:   targetName,
			Places: kitaccess.Flags{TLS: p.TLS, Secrets: secrets, Settings: t.TempDir()},
			Reach: reach.Flags{
				Target:         reach.Hop{Addr: srv.Addr(), User: user, Password: passwordKey, KnownHosts: knownHosts},
				CommandTimeout: 5 * time.Second,
			},
			Reread:       time.Hour,
			Save:         true,
			State:        kit.AllAreas(Kind()),
			StateTimeout: 5 * time.Second,
		}.Alone(targetName)
	}
	if err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	o.Places.Listen = lis.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- kit.Serve(ctx, kit.Listeners{GNMI: lis}, o, slog.New(slog.DiscardHandler)) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("serve does not stop")
		}
	})
	conn, err := grpc.NewClient(lis.Addr().String(), append(gnmitest.Targeted(targetName, auth.TargetKey), testkit.TLSDial(p.CA.Pool()))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	own, err := grpc.NewClient(lis.Addr().String(), testkit.TLSDial(p.CA.Pool()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { own.Close() })
	return served{sw: sw, gnmi: gpb.NewGNMIClient(conn), system: spb.NewSystemClient(conn), os: ospb.NewOSClient(conn), creds: crpb.NewCredentialzClient(conn),
		own: gpb.NewGNMIClient(own)}
}

// get waits for the configuration to be served and returns the JSON at
// path.
func (g served) get(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := g.gnmi.Get(t.Context(), &gpb.GetRequest{Path: []*gpb.Path{gnmitest.Path(path)}, Encoding: gpb.Encoding_JSON_IETF})
		if err == nil {
			return string(resp.GetNotification()[0].GetUpdate()[0].GetVal().GetJsonIetfVal())
		}
		if status.Code(err) != codes.Unavailable || time.Now().After(deadline) {
			t.Fatalf("Get %s: %v", path, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func setString(path, value string) *gpb.SetRequest {
	return &gpb.SetRequest{Update: []*gpb.Update{{Path: gnmitest.Path(path), Val: &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: value}}}}}
}

// The gateway announces the models of the kind under its names.
func TestCapabilities(t *testing.T) {
	g := serve(t)
	g.get(t, "/ios/hostname")
	resp, err := g.gnmi.Capabilities(t.Context(), &gpb.CapabilityRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range resp.GetSupportedModels() {
		names = append(names, m.GetName())
	}
	for _, want := range []string{ios.YANGModule().Name, "catalyst-gnmi-gateway", "catalyst-gnmi-gateway-oper", "catalyst-gnmi-state",
		"catalyst-interfaces-oper", "catalyst-lldp-oper", "catalyst-mac-oper", "catalyst-poe-oper", "catalyst-hardware-oper",
		"catalyst-vlans-oper", "catalyst-stp-oper", "catalyst-system-oper"} {
		if !slices.Contains(names, want) {
			t.Errorf("the models lack %s: %v", want, names)
		}
	}
}

// A Set is typed under the rollback of the switch, confirmed and saved; a
// line the switch refuses fails it as Aborted, in the words of the switch,
// and the switch holds what it held.
func TestSet(t *testing.T) {
	g := serve(t)
	if got := g.get(t, "/ios/hostname"); got != `"sw-exampleCo-access"` {
		t.Fatalf("hostname %s", got)
	}
	if _, err := g.gnmi.Set(t.Context(), setString("/ios/hostname", "core-1")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(g.sw.Running(), "hostname core-1\n") || g.sw.Saves() != 1 || g.sw.Pending() {
		t.Errorf("after the Set: %d saves, pending %v, running\n%s", g.sw.Saves(), g.sw.Pending(), g.sw.Running())
	}
	for _, want := range []string{"configure terminal revert timer 5", "configure confirm", "write memory"} {
		if !slices.Contains(g.sw.Commands(), want) {
			t.Errorf("the commands lack %q: %q", want, g.sw.Commands())
		}
	}

	const refusal = "Command rejected: conflicts with what the switch holds"
	g.sw.Refuse = map[string]string{"ip domain-name example.org": refusal + "\n"}
	before := g.sw.Running()
	_, err := g.gnmi.Set(t.Context(), &gpb.SetRequest{Update: []*gpb.Update{
		setString("/ios/hostname", "core-2").Update[0], setString("/ios/ip/domain-name", "example.org").Update[0]}})
	if status.Code(err) != codes.Aborted || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("Set: %v; want Aborted with %q", err, refusal)
	}
	if got := g.sw.Running(); got != before || g.sw.Saves() != 1 || g.sw.Pending() {
		t.Errorf("after the refused Set: %d saves, pending %v, running\n%s\nwant\n%s", g.sw.Saves(), g.sw.Pending(), got, before)
	}
	if got := g.get(t, "/ios/hostname"); got != `"core-1"` {
		t.Errorf("hostname %s after the refused Set", got)
	}
}

// Ping runs on the switch and tells its summary; Time reads its clock.
func TestSystem(t *testing.T) {
	g := serve(t)
	g.get(t, "/ios/hostname")
	stream, err := g.system.Ping(t.Context(), &spb.PingRequest{Destination: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	sum, err := stream.Recv()
	if err != nil || sum.GetSent() != 5 || sum.GetReceived() != 5 || sum.GetMaxTime() != int64(4*time.Millisecond) {
		t.Fatalf("Ping = %v, %v", sum, err)
	}
	if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
		t.Errorf("after the summary: %v", err)
	}
	now := time.Now()
	resp, err := g.system.Time(t.Context(), &spb.TimeRequest{})
	if got := time.Unix(0, int64(resp.GetTime())); err != nil || got.Sub(now).Abs() > time.Minute {
		t.Errorf("Time = %v, %v; want about %v", got, err, now)
	}
}

// An image is installed into the flash, activated and booted, and is then
// the software Verify tells of.
func TestOSInstallActivate(t *testing.T) {
	g := serve(t)
	g.get(t, "/ios/hostname")
	ctx := t.Context()
	stream, err := g.os.Install(ctx)
	if err != nil {
		t.Fatal(err)
	}
	image := sim.Image(e7)
	send := func(req *ospb.InstallRequest) {
		if err := stream.Send(req); err != nil && !errors.Is(err, io.EOF) {
			t.Fatalf("Send: %v", err)
		}
	}
	send(&ospb.InstallRequest{Request: &ospb.InstallRequest_TransferRequest{TransferRequest: &ospb.TransferRequest{Version: e7, PackageSize: uint64(len(image))}}})
	var last *ospb.InstallResponse
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Install: %v after %v", err, last)
		}
		last = resp
		if resp.GetTransferReady() != nil {
			send(&ospb.InstallRequest{Request: &ospb.InstallRequest_TransferContent{TransferContent: image}})
			send(&ospb.InstallRequest{Request: &ospb.InstallRequest_TransferEnd{TransferEnd: &ospb.TransferEnd{}}})
		}
	}
	if v := last.GetValidated(); v.GetVersion() != e7 || !strings.Contains(v.GetDescription(), "15.2(7)E7") {
		t.Fatalf("Install ended with %v; want Validated", last)
	}
	if got := g.sw.Held()[e7]; string(got) != string(image) {
		t.Fatalf("the flash holds %d bytes of the image", len(got))
	}
	if v, err := g.os.Verify(ctx, &ospb.VerifyRequest{}); err != nil || v.GetVersion() != e9 {
		t.Fatalf("Verify = %v, %v; want %s", v, err, e9)
	}

	resp, err := g.os.Activate(ctx, &ospb.ActivateRequest{Version: e7})
	if err != nil || resp.GetActivateOk() == nil {
		t.Fatalf("Activate = %v, %v", resp, err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		v, err := g.os.Verify(ctx, &ospb.VerifyRequest{})
		if err == nil && v.GetVersion() == e7 {
			if v.GetActivationFailMessage() != "" || g.sw.Boots() != 1 {
				t.Errorf("after %d reloads: %v", g.sw.Boots(), v)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Verify = %v, %v; want %s", v, err, e7)
		}
		time.Sleep(20 * time.Millisecond)
	}

	missing, err := g.os.Activate(ctx, &ospb.ActivateRequest{Version: "c3560cx-universalk9-mz.152-7.E8.bin", NoReboot: true})
	if err != nil || missing.GetActivateError().GetType() != ospb.ActivateError_NON_EXISTENT_VERSION {
		t.Errorf("Activate of an image the flash lacks = %v, %v", missing, err)
	}
}

// A rotation makes the keys of its accounts those the switch holds, by
// their digests; one that ends without a Finalize takes them back.
func TestCredentialz(t *testing.T) {
	g := serve(t)
	g.get(t, "/ios/hostname")
	key := func() (*crpb.AccountCredentials_AuthorizedKey, string) {
		private, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		pub, err := ssh.NewPublicKey(&private.PublicKey)
		if err != nil {
			t.Fatal(err)
		}
		return &crpb.AccountCredentials_AuthorizedKey{AuthorizedKey: []byte(base64.StdEncoding.EncodeToString(pub.Marshal())),
			KeyType: crpb.KeyType_KEY_TYPE_RSA_2048, Description: "a laptop"}, ios.KeyDigest(pub.Marshal())
	}
	rotate := func(finalize bool, keys ...*crpb.AccountCredentials_AuthorizedKey) error {
		stream, err := g.creds.RotateAccountCredentials(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		req := &crpb.AuthorizedKeysRequest{Credentials: []*crpb.AccountCredentials{{Account: user, AuthorizedKeys: keys}}}
		if err := stream.Send(&crpb.RotateAccountCredentialsRequest{Request: &crpb.RotateAccountCredentialsRequest_Credential{Credential: req}}); err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Recv(); err != nil {
			return err
		}
		if finalize {
			if err := stream.Send(&crpb.RotateAccountCredentialsRequest{Request: &crpb.RotateAccountCredentialsRequest_Finalize{Finalize: &crpb.FinalizeRequest{}}}); err != nil {
				t.Fatal(err)
			}
		}
		if err := stream.CloseSend(); err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
			return err
		}
		return nil
	}
	first, firstDigest := key()
	second, secondDigest := key()
	third, _ := key()
	if err := rotate(true, first); err != nil {
		t.Fatal(err)
	}
	line := "   key-hash ssh-rsa " + firstDigest + " a_laptop\n"
	if !strings.Contains(g.sw.Running(), "ip ssh pubkey-chain\n  username "+user+"\n"+line) {
		t.Fatalf("the switch lacks the key:\n%s", g.sw.Running())
	}
	if err := rotate(false, second); status.Code(err) != codes.Aborted {
		t.Fatalf("a rotation without Finalize: %v; want Aborted", err)
	}
	if got := g.sw.Running(); !strings.Contains(got, line) || strings.Contains(got, secondDigest) {
		t.Errorf("after a rotation without Finalize the switch holds:\n%s", got)
	}
	if err := rotate(true, first, second, third); status.Code(err) != codes.InvalidArgument {
		t.Errorf("three keys of an account: %v; want InvalidArgument", err)
	}
	can, err := g.creds.CanGenerateKey(t.Context(), &crpb.CanGenerateKeyRequest{KeyParams: crpb.KeyGen_KEY_GEN_SSH_KEY_TYPE_RSA_2048})
	if err != nil || can.GetCanGenerate() {
		t.Errorf("CanGenerateKey = %v, %v; want false", can, err)
	}
}

// A password the switch holds already is no new password, in whatever form
// a Set states it; a new enable password is proven with a fresh login that
// leaves privileged EXEC and enters it again, before the change is
// confirmed.
func TestSetConfirmsPasswords(t *testing.T) {
	// What a 3560-CX on 15.2(7)E9 printed for the password "probe-pw-2".
	const (
		held   = "probe-pw-2"
		digest = "9 $9$yTZgOhSfihfi6H$ZpjrG0de/Ffg5KOrOLOSq2FDXcTnd4JGCXvHoCsZQCY"
		leave  = "disable"
	)
	running := managed(t)
	start := strings.Index(running, "enable secret ")
	running = running[:start] + "enable secret " + digest + running[start+strings.Index(running[start:], "\n"):]
	for _, tc := range []struct {
		name, secret string
		proven       bool
	}{
		{"the password the switch holds, in clear text", held, false},
		{"the password the switch holds, after the digit of clear text", "0 " + held, false},
		{"the digest the switch holds", digest, false},
		{"a new password", "0 another-enable-pw", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := serveSwitch(t, running, true)
			g.get(t, "/ios/hostname")
			if _, err := g.gnmi.Set(t.Context(), &gpb.SetRequest{Update: []*gpb.Update{
				setString("/ios/hostname", "core-1").Update[0], setString("/ios/enable/secret", tc.secret).Update[0]}}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(g.sw.Running(), "hostname core-1\n") || g.sw.Saves() != 1 || g.sw.Pending() {
				t.Errorf("after the Set: %d saves, pending %v, running\n%s", g.sw.Saves(), g.sw.Pending(), g.sw.Running())
			}
			if kept := strings.Contains(g.sw.Running(), "enable secret "+digest+"\n"); kept == tc.proven {
				t.Errorf("the switch keeps its enable secret: %v", kept)
			}
			commands := g.sw.Commands()
			left, confirmed := slices.Index(commands, leave), slices.Index(commands, "configure confirm")
			if proven := left >= 0 && left < confirmed; proven != tc.proven || confirmed < 0 {
				t.Errorf("the password proven before the change is confirmed: %v; commands %q", proven, commands)
			}
		})
	}
}

// The gateway keeps a new private key only once the switch takes a login
// by that key alone, and confirms a change that leaves the switch refusing
// passwords only with such a login; one that would lock it out is not kept.
func TestKeyLogin(t *testing.T) {
	newKey := func() (string, string) {
		private, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		block, err := ssh.MarshalPrivateKey(private, "")
		if err != nil {
			t.Fatal(err)
		}
		pub, err := ssh.NewPublicKey(&private.PublicKey)
		if err != nil {
			t.Fatal(err)
		}
		return string(pem.EncodeToMemory(block)), ios.KeyDigest(pub.Marshal())
	}
	taken, digest := newKey()
	refused, _ := newKey()
	chain := "ip ssh pubkey-chain\n  username " + user + "\n   key-hash ssh-rsa " + digest + " infra\n"
	keyOnly := &gpb.SetRequest{Update: []*gpb.Update{{Path: gnmitest.Path("/ios/ip/ssh/server/algorithm/authentication"),
		Val: &gpb.TypedValue{Value: &gpb.TypedValue_JsonIetfVal{JsonIetfVal: []byte(`["publickey"]`)}}}}}
	const line = "ip ssh server algorithm authentication publickey\n"
	setKey := func(g served, key string) error {
		_, err := g.own.Set(t.Context(), setString("/gateway/target[name="+targetName+"]/private-key", key))
		return err
	}

	g := serveSwitch(t, strings.Replace(managed(t), "ip ssh version 2\n", "ip ssh version 2\n"+chain, 1), true)
	g.get(t, "/ios/hostname")
	if err := setKey(g, refused); status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "new private key alone") {
		t.Fatalf("a key the switch refuses: %v; want FailedPrecondition", err)
	}
	if err := setKey(g, taken); err != nil {
		t.Fatalf("a key the switch takes: %v", err)
	}
	g.get(t, "/ios/hostname")
	if _, err := g.gnmi.Set(t.Context(), keyOnly); err != nil {
		t.Fatalf("public-key only with the key on the switch: %v", err)
	}
	if !strings.Contains(g.sw.Running(), line) || g.sw.Pending() {
		t.Errorf("after public-key only: pending %v, running\n%s", g.sw.Pending(), g.sw.Running())
	}

	locked := serveSwitch(t, managed(t), true)
	locked.get(t, "/ios/hostname")
	before := locked.sw.Running()
	if _, err := locked.gnmi.Set(t.Context(), keyOnly); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("public-key only without a key: %v; want FailedPrecondition", err)
	}
	if !locked.sw.Pending() || slices.Contains(locked.sw.Commands(), "configure confirm") {
		t.Fatalf("the lockout is confirmed: pending %v, commands %q", locked.sw.Pending(), locked.sw.Commands())
	}
	locked.sw.Expire()
	if got := locked.sw.Running(); got != before {
		t.Errorf("after the switch's rollback:\n%s\nwant\n%s", got, before)
	}
}
