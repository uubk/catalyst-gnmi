package device

import (
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestParseImage(t *testing.T) {
	for _, c := range []struct {
		name string
		want Image
	}{
		{"c3560cx-universalk9-mz.152-7.E9.bin", Image{File: "c3560cx-universalk9-mz.152-7.E9.bin", Family: "c3560cx", Version: "15.2(7)E9"}},
		{"flash:/c3560cx-universalk9-mz.152-7.E5", Image{File: "c3560cx-universalk9-mz.152-7.E5.bin", Family: "c3560cx", Version: "15.2(7)E5"}},
		{"images/c2960x-universalk9-mz.150-2.EX5.bin", Image{File: "c2960x-universalk9-mz.150-2.EX5.bin", Family: "c2960x", Version: "15.0(2)EX5"}},
		{"c3560-ipservicesk9-mz.122-55.SE12.bin", Image{File: "c3560-ipservicesk9-mz.122-55.SE12.bin", Family: "c3560", Version: "12.2(55)SE12"}},
	} {
		if got, err := ParseImage(c.name); err != nil || got != c.want {
			t.Errorf("ParseImage(%q) = %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
	for _, name := range []string{"", "15.2(7)E9", "config.text", "c3560cx-universalk9-mz.152-7.E9.tar", "c3560cx-universalk9-mz.bin"} {
		if got, err := ParseImage(name); err == nil {
			t.Errorf("ParseImage(%q) = %+v; want an error", name, got)
		}
	}
}

// An image says its family and its version in clear; a file that says
// others than its name is refused, and so is one that says none.
func TestImageHolds(t *testing.T) {
	img := Image{File: "c3560cx-universalk9-mz.152-7.E5.bin", Family: "c3560cx", Version: "15.2(7)E5"}
	described := func(family, version string) []byte {
		return []byte("MZIP\x00\x01CW_BEGIN$$\x00CW_IMAGE$C3560CX-UNIVERSALK9-M$\x00CW_FAMILY$" + family + "$\x00CW_VERSION$" + version + "$\x00rest")
	}
	if err := img.holds(described("C3560CX", "15.2(7)E5")); err != nil {
		t.Errorf("the image its name says: %v", err)
	}
	for name, data := range map[string][]byte{
		"another version": described("C3560CX", "15.2(7)E9"),
		"another family":  described("C2960X", "15.2(7)E5"),
		"no image":        []byte("hostname sw\n"),
	} {
		if err := img.holds(data); !errors.Is(err, ErrIncompatible) {
			t.Errorf("%s: %v; want ErrIncompatible", name, err)
		}
	}
}

// What a 3560-CX on 15.2(7)E9 prints for "dir flash:" and "show boot".
func TestTakeSoftware(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile("../state/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	var sw Software
	if !sw.takeDir(read("c3560cx-base-dir-flash.txt")) || !sw.takeBoot(read("c3560cx-base-show-boot.txt")) {
		t.Fatal("the captures are not read")
	}
	want := Software{
		Files: map[string]int64{"config.text": 1409, "c3560cx-universalk9-mz.152-7.E5.bin": 22962176, "c3560cx-universalk9-mz.152-7.E9.bin": 22968320,
			"private-config.text": 1921, "multiple-fs": 3096, "vlan.dat": 556},
		Free: 75582464,
		Boot: []string{"c3560cx-universalk9-mz.152-7.E9.bin"},
	}
	if !reflect.DeepEqual(sw, want) {
		t.Errorf("the software read:\n%+v\nwant\n%+v", sw, want)
	}
	if sw.takeDir("%Error opening flash:/ (No such device)\n") {
		t.Error("a listing without its last line is taken")
	}
	if !sw.takeBoot("BOOT path-list      : flash:/a.bin;flash:/b.bin\n") || !reflect.DeepEqual(sw.Boot, []string{"a.bin", "b.bin"}) {
		t.Errorf("two images to boot: %v", sw.Boot)
	}
	if !sw.takeBoot("BOOT path-list      : \nConfig file         : flash:/config.text\n") || sw.Boot != nil {
		t.Errorf("no image to boot: %v", sw.Boot)
	}
}

// The activation is judged by the file the switch restarted from.
func TestActivationSettle(t *testing.T) {
	a := activation{file: "new.bin", pending: true}
	a.settle(running{file: "old.bin"})
	if a.pending || a.failure == "" {
		t.Errorf("restarted into another image: %+v", a)
	}
	a = activation{file: "new.bin", pending: true}
	a.settle(running{file: "new.bin"})
	if a.pending || a.failure != "" {
		t.Errorf("restarted into the image: %+v", a)
	}
}
