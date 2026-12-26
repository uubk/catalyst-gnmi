package ios

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
)

// capturesGlob is the configurations in testdata: what a WS-C3560CX-8PC-S
// on 15.2(7)E9 printed, with its names, addresses and digests replaced.
const capturesGlob = "testdata/*.conf"

func captures(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(capturesGlob)
	if err != nil || len(files) == 0 {
		t.Fatalf("no configurations at %s: %v", capturesGlob, err)
	}
	return files
}

func read(t *testing.T, file string) string {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// body is a configuration without the lines the switch prints before it.
func body(text string) string {
	lines := strings.Split(text, "\n")
	for len(lines) > 0 && (strings.TrimSpace(lines[0]) == "" || Dialect().ConfigHeader(lines[0]) || lines[0] == "!") {
		lines = lines[1:]
	}
	return strings.Join(lines, "\n")
}

// own are the lines of text, numbered from 1, that are of a block the
// switch keeps for itself: the certificates of the web interface.
func own(text string) map[int]bool {
	out := map[int]bool{}
	in := false
	for i, l := range strings.Split(text, "\n") {
		if l != "" && l[0] != ' ' {
			in = strings.HasPrefix(l, "crypto pki ")
		}
		if in && l != "!" {
			out[i+1] = true
		}
	}
	return out
}

// denyPadded is how the switch prints "deny" in an access list, as wide
// as "permit"; the grammar prints one blank after it.
const denyPadded = " deny   "

// significant is the lines of a configuration that carry content, without
// the trailing blanks the switch prints after some lines, the blanks it
// pads "deny" with, and without the lines in skip, numbered from 1.
func significant(text string, skip map[int]bool) []string {
	var out []string
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \r")
		if rest, ok := strings.CutPrefix(line, denyPadded); ok {
			line = " deny " + rest
		}
		if line != "" && line != "!" && !skip[i+1] {
			out = append(out, line)
		}
	}
	return out
}

func TestConfigurationsRoundTrip(t *testing.T) {
	root := Grammar()
	for _, file := range captures(t) {
		t.Run(filepath.Base(file), func(t *testing.T) {
			raw := body(read(t, file))
			tree, unparsed := conf.Parse(root, raw)
			skip := own(raw)
			for _, u := range unparsed {
				t.Errorf("line %d in %s has no command: %q", u.Line, u.Mode, u.Text)
				skip[u.Line] = true
			}

			rendered := conf.Render(root, tree)
			want, got := significant(raw, skip), significant(rendered, nil)
			for i := 0; i < len(want) || i < len(got); i++ {
				var w, g string
				if i < len(want) {
					w = want[i]
				}
				if i < len(got) {
					g = got[i]
				}
				if w != g {
					t.Fatalf("content line %d:\n switch: %q\n render: %q", i+1, w, g)
				}
			}

			again, unparsed := conf.Parse(root, rendered)
			if len(unparsed) != 0 || !reflect.DeepEqual(tree, again) {
				t.Errorf("parsing the rendered text gives a different tree")
			}

			data, err := conf.MarshalJSON(YANGModule(), root, tree)
			if err != nil {
				t.Fatal(err)
			}
			fromJSON, err := conf.UnmarshalJSON(YANGModule(), root, data)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(tree, fromJSON) {
				t.Errorf("the tree does not survive JSON")
			}
		})
	}
}
