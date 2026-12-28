package ios

import (
	"slices"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
)

// RevertTimer is the time after which the switch returns by itself to the
// configuration from before a change that was not confirmed. A 3560-CX on
// 15.2(7)E9 types 267 lines in 12.5 s and reads its configuration in half
// a second.
const RevertTimer = 5 * time.Minute

// Accounts are the names of the list of accounts and of its leaves.
const (
	AccountList     = "username"
	AccountName     = "name"
	AccountPassword = "secret"
)

// Unmanaged says why the gateway changes nothing on a switch that holds
// running; empty where it does.
//
// A switch in VTP server mode, which prints no "vtp mode" line, keeps its
// VLANs in vlan.dat, where no rollback reaches them. Without "archive
// path" the switch has nowhere to keep the configuration it returns to.
// With "aaa new-model" but without "aaa authorization exec default local"
// a login of privilege 15 lands in user EXEC.
func Unmanaged(running conf.Tree) string {
	vtp, _ := running["vtp"].(conf.Tree)
	archive, _ := running["archive"].(conf.Tree)
	aaa, _ := running["aaa"].(conf.Tree)
	switch {
	case vtp["mode"] == nil:
		return `the switch is a VTP server, which keeps its VLANs outside the configuration: type "vtp mode transparent" on it`
	case archive["path"] == nil:
		return `the switch has nowhere to keep the configuration a failed change returns to: type "archive" and "path flash:<name>-" on it`
	case aaa["new-model"] != true:
		return `the switch lacks "aaa new-model": type it on its console, with "aaa authentication login default local" and "aaa authorization exec default local"`
	case !execLocal(aaa):
		return `the switch lacks "aaa authorization exec default local", without which no login reaches privileged EXEC`
	}
	return ""
}

// execLocal reports whether the default list of "aaa authorization exec"
// names the local accounts.
func execLocal(aaa conf.Tree) bool {
	lists, _ := aaa["authorization"].([]conf.Tree)
	for _, l := range lists {
		if l["service"] == "exec" && l["list"] == "default" {
			methods, _ := l["method"].([]string)
			return slices.Contains(methods, "local")
		}
	}
	return false
}

// LoginPassword is what the configuration holds as the password of the
// account user; empty where it holds none.
func LoginPassword(tree conf.Tree, user string) string {
	accounts, _ := tree[AccountList].([]conf.Tree)
	for _, a := range accounts {
		if a[AccountName] == user {
			password, _ := a[AccountPassword].(string)
			return password
		}
	}
	return ""
}

// PasswordLogin says whether the configuration lets an SSH login use a
// password: without "ip ssh server algorithm authentication" the switch
// offers all three ways, and keyboard-interactive asks for the password too.
func PasswordLogin(tree conf.Tree) bool {
	ways := sshWays(tree)
	return len(ways) == 0 || slices.Contains(ways, "password") || slices.Contains(ways, "keyboard")
}

// KeyLogin says whether the configuration lets user log in over SSH with
// the public key whose wire format of SSH is wire.
func KeyLogin(tree conf.Tree, user string, wire []byte) bool {
	if ways := sshWays(tree); len(ways) > 0 && !slices.Contains(ways, "publickey") {
		return false
	}
	ssh := sub(sub(tree, "ip"), "ssh")
	accounts, _ := sub(ssh, PubkeyChain)[PubkeyUser].([]conf.Tree)
	for _, a := range accounts {
		if a[PubkeyName] == user {
			keys, _ := a[PubkeyHash].([]conf.Tree)
			return slices.ContainsFunc(keys, func(k conf.Tree) bool { return k[PubkeyDigest] == KeyDigest(wire) })
		}
	}
	return false
}

// sshWays are the ways "ip ssh server algorithm authentication" lets a
// client log in, none where the configuration holds no such line.
func sshWays(tree conf.Tree) []string {
	ways, _ := sub(sub(sub(sub(tree, "ip"), "ssh"), "server"), "algorithm")["authentication"].([]string)
	return ways
}

// sub is the container of name in tree, nil where it holds none.
func sub(tree conf.Tree, name string) conf.Tree {
	t, _ := tree[name].(conf.Tree)
	return t
}

// EnablePassword is what the configuration holds as the password of
// privileged EXEC; empty where it holds none.
func EnablePassword(tree conf.Tree) string {
	enable, _ := tree["enable"].(conf.Tree)
	password, _ := enable["secret"].(string)
	return password
}
