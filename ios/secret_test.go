package ios

import "testing"

// The forms a 3560-CX on 15.2(7)E9 printed for passwords and a key made
// for this test.
func TestSameSecret(t *testing.T) {
	const password, other = "probe-pw-1", "probe-pw-2"
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{"scrypt", password, "9 $9$vjYEPqgugirB4X$4xv./LECuUk9lJHG.0699RSY0JDgruDdN3DbAImj/sg", true},
		{"scrypt of another", other, "9 $9$vjYEPqgugirB4X$4xv./LECuUk9lJHG.0699RSY0JDgruDdN3DbAImj/sg", false},
		{"scrypt typed after 0", "9 $9$yTZgOhSfihfi6H$ZpjrG0de/Ffg5KOrOLOSq2FDXcTnd4JGCXvHoCsZQCY", "0 " + other, true},
		{"PBKDF2", password, "8 $8$uFPyZ1K.Zh1WKH$/Lh2fYql0lWLOXMWswYWxd9Ar44ji256fmMrTvkjlKQ", true},
		{"PBKDF2 of another", other, "8 $8$uFPyZ1K.Zh1WKH$/Lh2fYql0lWLOXMWswYWxd9Ar44ji256fmMrTvkjlKQ", false},
		{"MD5-crypt", password, "5 $1$c35E$Ojd7KT4Ly/xVNmltYYvjz.", true},
		{"MD5-crypt of another", other, "5 $1$c35E$Ojd7KT4Ly/xVNmltYYvjz.", false},
		{"encrypted key", "probekey1", "7 08315E410B1C0E120B5A", true},
		{"encrypted key of another", "probekey2", "7 08315E410B1C0E120B5A", false},
		{"clear after 0", "0 probekey1", "probekey1", true},
		{"two digests", "5 $1$c35E$Ojd7KT4Ly/xVNmltYYvjz.", "8 $8$uFPyZ1K.Zh1WKH$/Lh2fYql0lWLOXMWswYWxd9Ar44ji256fmMrTvkjlKQ", false},
		{"a digest of no known kind", password, "4 abcdef", false},
	}
	user := Grammar().Child("username").Child("secret")
	for _, c := range cases {
		if got := user.SameSecret(c.a, c.b); got != c.want {
			t.Errorf("%s: SameSecret(%q, %q) = %v, want %v", c.name, c.a, c.b, got, c.want)
		}
		if got := user.SameSecret(c.b, c.a); got != c.want {
			t.Errorf("%s: SameSecret(%q, %q) = %v, want %v", c.name, c.b, c.a, got, c.want)
		}
	}
}

func TestClearText(t *testing.T) {
	cases := []struct {
		value, want string
		ok          bool
	}{
		{"probekey1", "probekey1", true},
		{"0 probekey1", "probekey1", true},
		{"7 08315E410B1C0E120B5A", "probekey1", true},
		{"7 08315E410B1C0E120B5", "", false},
		{"9 $9$vjYEPqgugirB4X$4xv./LECuUk9lJHG.0699RSY0JDgruDdN3DbAImj/sg", "", false},
		{secretMask, "", false},
		{keyMask, "", false},
	}
	for _, c := range cases {
		if got, ok := ClearText(c.value); got != c.want || ok != c.ok {
			t.Errorf("ClearText(%q) = %q, %v; want %q, %v", c.value, got, ok, c.want, c.ok)
		}
	}
}
