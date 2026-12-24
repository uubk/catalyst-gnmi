package state

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/uubk/gnxi-kit/v2/cli/oper"
)

// fixtures answers show commands from the captures of testdata: the file
// of the first of sets that has one for the command, named after the
// command with "-" for blanks and without its filter. A command without a
// file is answered as the switch answers one it does not know.
type fixtures struct {
	sets  []string
	asked []string
}

func (f *fixtures) Show(_ context.Context, command string) (string, error) {
	f.asked = append(f.asked, command)
	name, _, _ := strings.Cut(command, " | ")
	name = strings.ReplaceAll(name, " ", "-")
	for _, set := range f.sets {
		data, err := os.ReadFile("testdata/c3560cx-" + set + "-" + name + ".txt")
		if err == nil {
			return string(data), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
	}
	return command + "\n   ^\n% Invalid input detected at '^' marker.\n\n", nil
}

// configured is the switch with the access configuration, base the one
// with what the gateway needs alone; live are captures of single commands.
func configured() *fixtures { return &fixtures{sets: []string{"configured", "live", "base"}} }
func base() *fixtures       { return &fixtures{sets: []string{"base"}} }

// areaNamed is the area called name.
func areaNamed(t *testing.T, name string) oper.Area {
	t.Helper()
	for _, a := range Areas(Options{MaxMACs: DefaultMaxMACs}) {
		if a.Name == name {
			return a
		}
	}
	t.Fatalf("no area %q", name)
	return oper.Area{}
}
