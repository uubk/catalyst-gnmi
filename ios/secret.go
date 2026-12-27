package ios

import (
	"crypto/md5" //nolint:gosec // the digest of a type 5 password is MD5-crypt
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"

	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/crypto/scrypt"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
)

// The switch prints a password of an account or of enable as a digest
// after the digit of its kind: 9 for scrypt, which it makes of a password
// typed in clear text, 8 for PBKDF2 and 5 for MD5-crypt. A key it prints as
// typed, or encrypted after the digit 7 where "service password-encryption"
// is set. The digit 0 before a password or key tells that it is in clear
// text.
const (
	// secretMask and keyMask stand for a password and a key typed in clear
	// text where a model prints them: what the switch makes of them holds
	// a salt of its own choice.
	secretMask = "9 $9$....."
	keyMask    = "7 ....."

	clearForm     = "0 "
	encryptedForm = "7 "
	aesForm       = "6 "
	md5Form       = "5 $1$"
	pbkdf2Form    = "8 $8$"
	scryptForm    = "9 $9$"
)

var (
	// secret is the password of an account or of enable.
	secret = conf.Key.SameAs(sameSecret)
	// key is a key shared with a server. Under "password encryption aes"
	// the switch prints it after the digit 6, encrypted under a master key
	// it never prints, so no key in clear text compares with it.
	key = conf.Key.SameAs(sameSecret).Sealed(func(v string) bool { return strings.HasPrefix(v, aesForm) })
)

// sameSecret reports whether a and b, which differ, are one password or
// key: both in clear text, or one the digest of the other. Two digests
// that differ may be of one password; nothing tells.
func sameSecret(a, b string) bool {
	clearA, okA := clearText(a)
	clearB, okB := clearText(b)
	switch {
	case okA && okB:
		return clearA == clearB
	case okA:
		return digestOf(clearA, b)
	case okB:
		return digestOf(clearB, a)
	}
	return false
}

// SamePassword reports whether typed, a password in clear text, is the one
// the configuration holds as held.
func SamePassword(held, typed string) bool {
	clear, ok := clearText(held)
	if ok {
		return subtle.ConstantTimeCompare([]byte(clear), []byte(typed)) == 1
	}
	return digestOf(typed, held)
}

// ClearText is the password or key value states, where it is in clear text
// or encrypted so that the switch reads it back: no digest.
func ClearText(value string) (string, bool) {
	if value == secretMask || value == keyMask {
		return "", false
	}
	return clearText(value)
}

func clearText(v string) (string, bool) {
	switch {
	case strings.HasPrefix(v, clearForm):
		return v[len(clearForm):], true
	case strings.HasPrefix(v, encryptedForm):
		return decrypt7(v[len(encryptedForm):])
	case conf.Key.Encrypted(v):
		return "", false
	}
	return v, true
}

// xlat is the key of the encryption after the digit 7: the first two
// digits of an encrypted key tell where in it the key starts.
const xlat = "dsfd;kfoA,.iyewrkldJKDHSUBsgvca69834ncxv9873254k;fg87"

func decrypt7(s string) (string, bool) {
	if len(s) < 4 || len(s)%2 != 0 {
		return "", false
	}
	seed, err := strconv.Atoi(s[:2])
	raw, hexErr := hex.DecodeString(s[2:])
	if err != nil || hexErr != nil || seed >= len(xlat) {
		return "", false
	}
	for i := range raw {
		raw[i] ^= xlat[(seed+i)%len(xlat)]
	}
	return string(raw), true
}

// cisco64 is base64 in the alphabet of crypt, as the digests after the
// digits 8 and 9 are written, without padding.
var cisco64 = base64.NewEncoding("./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz").WithPadding(base64.NoPadding)

// The work a digest takes, as 15.2(7)E9 makes them.
const (
	scryptN          = 16384
	scryptR          = 1
	scryptP          = 1
	pbkdf2Iterations = 20000
	digestLen        = 32
)

// digestOf reports whether digest, in a form the switch prints, is that of
// password.
func digestOf(password, digest string) bool {
	var got string
	switch {
	case strings.HasPrefix(digest, scryptForm):
		salt, want, ok := strings.Cut(digest[len(scryptForm):], "$")
		sum, err := scrypt.Key([]byte(password), []byte(salt), scryptN, scryptR, scryptP, digestLen)
		if !ok || err != nil {
			return false
		}
		got, digest = cisco64.EncodeToString(sum), want
	case strings.HasPrefix(digest, pbkdf2Form):
		salt, want, ok := strings.Cut(digest[len(pbkdf2Form):], "$")
		if !ok {
			return false
		}
		got, digest = cisco64.EncodeToString(pbkdf2.Key([]byte(password), []byte(salt), pbkdf2Iterations, digestLen, sha256.New)), want
	case strings.HasPrefix(digest, md5Form):
		salt, want, ok := strings.Cut(digest[len(md5Form):], "$")
		if !ok {
			return false
		}
		got, digest = md5Crypt(password, salt), want
	default:
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(digest)) == 1
}

// md5Crypt is the digest of MD5-crypt for password and salt, without the
// "$1$" and the salt before it.
func md5Crypt(password, salt string) string {
	const magic = "$1$"
	pw := []byte(password)
	alt := md5.Sum([]byte(password + salt + password)) //nolint:gosec // see the import
	h := md5.New()                                     //nolint:gosec // see the import
	h.Write(pw)
	h.Write([]byte(magic + salt))
	for n := len(pw); n > 0; n -= md5.Size {
		h.Write(alt[:min(n, md5.Size)])
	}
	for n := len(pw); n > 0; n >>= 1 {
		if n&1 == 1 {
			h.Write([]byte{0})
		} else {
			h.Write(pw[:1])
		}
	}
	sum := h.Sum(nil)
	for i := range 1000 {
		h.Reset()
		if i&1 == 1 {
			h.Write(pw)
		} else {
			h.Write(sum)
		}
		if i%3 != 0 {
			h.Write([]byte(salt))
		}
		if i%7 != 0 {
			h.Write(pw)
		}
		if i&1 == 1 {
			h.Write(sum)
		} else {
			h.Write(pw)
		}
		sum = h.Sum(nil)
	}
	// crypt writes three bytes as four characters, the lowest bits first.
	const alphabet = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	var out strings.Builder
	write := func(v uint, n int) {
		for range n {
			out.WriteByte(alphabet[v&0x3f])
			v >>= 6
		}
	}
	for _, t := range [][3]int{{0, 6, 12}, {1, 7, 13}, {2, 8, 14}, {3, 9, 15}, {4, 10, 5}} {
		write(uint(sum[t[0]])<<16|uint(sum[t[1]])<<8|uint(sum[t[2]]), 4)
	}
	write(uint(sum[11]), 2)
	return out.String()
}

// Names of the nodes of password encryption.
const (
	nodePassword   = "password"
	nodeEncryption = "encryption"
	nodeAES        = "aes"
)

// AESEncryption tells whether tree holds keys in type 6.
func AESEncryption(tree conf.Tree) bool {
	password, _ := tree[nodePassword].(conf.Tree)
	encryption, _ := password[nodeEncryption].(conf.Tree)
	return encryption[nodeAES] == true
}
