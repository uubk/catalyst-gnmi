package state

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/oper"
)

const (
	showVersion = "show version"
	showEnv     = "show env all"
	showCPU     = "show processes cpu | include CPU"
	showMemory  = "show memory statistics"
)

const (
	nodeCPU         = "cpu"
	nodeUnit        = "unit"
	nodeMemory      = "memory"
	nodePowerSupply = "power-supply"
	nodeFan         = "fan"
	nodeTemperature = "temperature"
)

// unitAlone is the id of the unit of a switch that does not stack.
const unitAlone = "1"

// statusOK is the status of a part the switch calls good.
const statusOK = "ok"

var hardwareModule, hardwareRoot = module("hardware",
	"The hardware of a Catalyst switch running IOS: its software, power supplies, fans, temperature and memory, and the load of its processor, as the switch reports them.",
	oper.Leaf("model", oper.Str),
	oper.Leaf("started", oper.Str, "When the system started, as the switch prints it"),
	oper.Leaf("restart-reason", oper.Str, "Why the system started last, as the switch prints it"),
	oper.Leaf("boot", oper.Str, "The file of the software the system runs"),
	oper.Container(nodeCPU, oper.Join([]any{"How busy the processor was, in percent"},
		oper.Leaves(oper.Percent, "busy-5-sec", "busy-60-sec", "busy-300-sec"))...),
	oper.List(nodeUnit, leafID, "The switch as the one unit it is",
		oper.Leaf(leafID, oper.Uint32),
		oper.Leaf("model", oper.Str),
		oper.Leaf("mac", oper.MAC),
		oper.Leaf("image", oper.Str, "The software the unit runs, like C3560CX-UNIVERSALK9-M"),
		oper.Leaf("version", oper.Str),
		oper.Leaf("serial", oper.Str),
		oper.Leaf("license", oper.Str, "The level of the licence"),
		oper.Leaf("uptime", oper.Uint32, "Seconds since the unit started, to the minute"),
		oper.Container(nodeMemory,
			oper.Leaf("total", oper.Gauge64, "Bytes of memory"),
			oper.Leaf("dynamic-total", oper.Gauge64, "Bytes of the memory of the processor"),
			oper.Leaf("dynamic-free", oper.Gauge64, "Bytes of the memory of the processor that are free"),
			oper.Leaf("used", oper.Percent, "Memory of the processor in use, in percent"),
		),
		oper.List(nodePowerSupply, leafID, "Power supplies",
			oper.Leaf(leafID, oper.Uint32),
			oper.Leaf("status", oper.Str, "ok, or as printed in lower case"),
			oper.Leaf("type", oper.Str)),
		oper.List(nodeFan, leafID, "Fans; a switch without one has none",
			oper.Leaf(leafID, oper.Uint32),
			oper.Leaf("status", oper.Str, "ok, or as printed in lower case")),
		oper.List(nodeTemperature, "sensor", "Temperature sensors, in degrees Celsius",
			oper.Leaf("sensor", oper.Str),
			oper.Leaf("current", oper.Degrees),
			oper.Leaf("state", oper.Str, "green, yellow or red, as printed in lower case"),
			oper.Leaf("warning", oper.Degrees, "The yellow threshold"),
			oper.Leaf("shutdown", oper.Degrees, "The red threshold")),
	),
)

func hardware() oper.Area {
	return oper.Area{Name: "hardware", Schema: hardwareModule, Every: time.Minute, Read: readHardware}
}

func readHardware(ctx context.Context, q oper.Shower, _ conf.Tree) (conf.Tree, []string, error) {
	var b builder
	tree, unit := conf.Tree{}, conf.Tree{leafID: unitAlone}
	err := b.parts(ctx, q,
		oper.Part{Command: showVersion, Read: func(text string) { b.version(tree, unit, text) }},
		oper.Part{Command: showEnv, Read: func(text string) { b.environment(unit, text) }},
		oper.Part{Command: showCPU, Read: func(text string) { b.cpu(tree, text) }},
		oper.Part{Command: showMemory, Read: func(text string) { b.memory(unit, text) }},
	)
	if err != nil {
		return nil, nil, err
	}
	tree[nodeUnit] = []conf.Tree{unit}
	return tree, b.Skipped, nil
}

var (
	// verSoftware: "Cisco IOS Software, C3560CX Software
	// (C3560CX-UNIVERSALK9-M), Version 15.2(7)E9, RELEASE SOFTWARE (fc1)".
	verSoftware = regexp.MustCompile(`^Cisco IOS Software.*\(([^)]+)\), Version ([^, ]+)`)
	verUptime   = regexp.MustCompile(`^\S+ uptime is (.+)$`)
	verImage    = regexp.MustCompile(`^System image file is "([^"]+)"`)
	// verMemory: "cisco WS-C3560CX-8PC-S (APM86XXX) processor (revision Q0)
	// with 524288K bytes of memory."
	verMemory = regexp.MustCompile(`^cisco (\S+) .* with ([0-9]+)K(?:/[0-9]+K)? bytes of memory`)
	verItem   = regexp.MustCompile(`^([A-Za-z][A-Za-z ]+?)\s*: (.+)$`)
)

// Running reads the software the switch runs from "show version": the
// name of its image, like C3560CX-UNIVERSALK9-M, its version, and the file
// it was loaded from; each empty where the output does not tell.
func Running(showVersion string) (image, version, file string) {
	for _, l := range oper.Lines(showVersion) {
		if m := verSoftware.FindStringSubmatch(l); m != nil {
			image, version = m[1], m[2]
		}
		if m := verImage.FindStringSubmatch(l); m != nil {
			file = m[1]
		}
	}
	return image, version, file
}

func (b *builder) version(tree, unit conf.Tree, text string) {
	s := hardwareRoot.Child(nodeUnit)
	memory := conf.Tree{}
	unit[nodeMemory] = memory
	for _, l := range oper.Lines(text) {
		if m := verSoftware.FindStringSubmatch(l); m != nil {
			unit["image"], unit["version"] = m[1], m[2]
			continue
		}
		if m := verUptime.FindStringSubmatch(l); m != nil {
			if d, ok := seconds(m[1]); ok {
				b.Put(unit, s, "uptime", strconv.FormatInt(int64(d/time.Second), 10))
			}
			continue
		}
		if m := verImage.FindStringSubmatch(l); m != nil {
			tree["boot"] = m[1]
			continue
		}
		if m := verMemory.FindStringSubmatch(l); m != nil {
			tree["model"], unit["model"] = m[1], m[1]
			if kb, err := strconv.ParseUint(m[2], 10, 64); err == nil {
				b.Put(memory, s.Child(nodeMemory), "total", strconv.FormatUint(kb*1024, 10))
			}
			continue
		}
		if v, ok := strings.CutPrefix(l, "System restarted at "); ok {
			tree["started"] = v
			continue
		}
		m := verItem.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		switch m[1] {
		case "Last reload reason":
			tree["restart-reason"] = m[2]
		case "License Level":
			unit["license"] = m[2]
		case "Base ethernet MAC Address":
			b.Put(unit, s, "mac", dotted(m[2]))
		case "System serial number":
			unit["serial"] = m[2]
		}
	}
}

var (
	envTemperature = regexp.MustCompile(`^System Temperature Value: (-?[0-9]+) Degree Celsius`)
	envState       = regexp.MustCompile(`^System Temperature State: (\S+)`)
	envThreshold   = regexp.MustCompile(`^(Yellow|Red) Threshold\s*: (-?[0-9]+) Degree Celsius`)
	// envFan: "FAN is OK", and "FAN 1 is OK" where the switch has several.
	envFan = regexp.MustCompile(`^FAN(?: ([0-9]+))? is (.+)$`)
	// envSupply: " 1  Built-in                                         Good".
	envSupply = regexp.MustCompile(`^\s*([0-9]+)\s+(\S+)\s+(?:\S+\s+)?(Good|Bad|Not Present|No Input Power|Disabled|Not Responding)\b`)
)

// environment reads "show env all".
//
//	SYSTEM TEMPERATURE is OK
//	System Temperature Value: 42 Degree Celsius
//	System Temperature State: GREEN
//	Yellow Threshold : 89 Degree Celsius
//	Red Threshold    : 96 Degree Celsius
//	SW  PID                 Serial#     Status           Sys Pwr  PoE Pwr  Watts
//	--  ------------------  ----------  ---------------  -------  -------  -----
//	 1  Built-in                                         Good
func (b *builder) environment(unit conf.Tree, text string) {
	s := hardwareRoot.Child(nodeUnit)
	sensor := conf.Tree{"sensor": "system"}
	var fans, supplies []conf.Tree
	table := false
	for _, l := range oper.Lines(text) {
		if m := envTemperature.FindStringSubmatch(l); m != nil {
			b.Put(sensor, s.Child(nodeTemperature), "current", m[1])
		} else if m := envState.FindStringSubmatch(l); m != nil {
			sensor["state"] = strings.ToLower(m[1])
		} else if m := envThreshold.FindStringSubmatch(l); m != nil {
			leaf := "warning"
			if m[1] == "Red" {
				leaf = "shutdown"
			}
			b.Put(sensor, s.Child(nodeTemperature), leaf, m[2])
		} else if m := envFan.FindStringSubmatch(l); m != nil {
			id := m[1]
			if id == "" {
				id = strconv.Itoa(len(fans) + 1)
			}
			fans = append(fans, conf.Tree{leafID: id, "status": partStatus(m[2])})
		} else if strings.HasPrefix(l, "--  ") {
			table = true
		} else if m := envSupply.FindStringSubmatch(l); table && m != nil {
			supplies = append(supplies, conf.Tree{leafID: strconv.Itoa(len(supplies) + 1), "type": m[2], "status": partStatus(m[3])})
		}
	}
	if sensor["current"] != nil {
		unit[nodeTemperature] = []conf.Tree{sensor}
	}
	if len(fans) > 0 {
		unit[nodeFan] = fans
	}
	if len(supplies) > 0 {
		unit[nodePowerSupply] = supplies
	}
}

// partStatus is ok for a part the switch calls good, else what it prints,
// in lower case.
func partStatus(printed string) string {
	switch p := strings.ToLower(strings.TrimSpace(printed)); p {
	case "ok", "good":
		return statusOK
	default:
		return p
	}
}

// cpuLoad: "CPU utilization for five seconds: 43%/0%; one minute: 25%;
// five minutes: 23%", the share of interrupts after the slash.
var cpuLoad = regexp.MustCompile(`five seconds: ([0-9]+)%(?:/[0-9]+%)?; one minute: ([0-9]+)%; five minutes: ([0-9]+)%`)

func (b *builder) cpu(tree conf.Tree, text string) {
	m := cpuLoad.FindStringSubmatch(text)
	if m == nil {
		b.Skip(showCPU + ": " + strings.TrimSpace(text))
		return
	}
	cpu := conf.Tree{}
	for i, leaf := range []string{"busy-5-sec", "busy-60-sec", "busy-300-sec"} {
		b.Put(cpu, hardwareRoot.Child(nodeCPU), leaf, m[i+1])
	}
	tree[nodeCPU] = cpu
}

// memProcessor is the pool of the processor: "Processor    91B3C9C
// 368446100    55789648   312656452   266435972   246901508", the total,
// used and free bytes after the address.
var memProcessor = regexp.MustCompile(`(?m)^\s*Processor\s+[0-9A-F]+\s+([0-9]+)\s+([0-9]+)\s+([0-9]+)`)

func (b *builder) memory(unit conf.Tree, text string) {
	m := memProcessor.FindStringSubmatch(text)
	if m == nil {
		b.Skip(showMemory + ": no pool of the processor")
		return
	}
	memory, _ := unit[nodeMemory].(conf.Tree)
	if memory == nil {
		memory = conf.Tree{}
		unit[nodeMemory] = memory
	}
	s := hardwareRoot.Child(nodeUnit).Child(nodeMemory)
	b.Put(memory, s, "dynamic-total", m[1])
	b.Put(memory, s, "dynamic-free", m[3])
	total, _ := strconv.ParseUint(m[1], 10, 64)
	used, _ := strconv.ParseUint(m[2], 10, 64)
	if total > 0 {
		b.Put(memory, s, "used", strconv.FormatUint(used*100/total, 10))
	}
}

// dotted is a MAC address the switch prints with colons, as
// "00:00:5E:00:53:0F", in the form it prints everywhere else:
// "0000.5e00.530f".
func dotted(mac string) string {
	hex := strings.ToLower(strings.ReplaceAll(mac, ":", ""))
	if len(hex) != 12 {
		return mac
	}
	return hex[:4] + "." + hex[4:8] + "." + hex[8:]
}
