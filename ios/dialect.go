package ios

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/uubk/gnxi-kit/v2/cli/session"
)

// MaxReload is the longest time "reload in" is asked for. A 3560-CX on
// 15.2(7)E9 takes "mmm or hhh:mm"; a day is far beyond what a guard needs.
const MaxReload = 24 * time.Hour

// MaxRevert is the longest "configure terminal revert timer" takes.
const MaxRevert = 120 * time.Minute

var (
	keptRE = regexp.MustCompile(`Backing up current running config to (\S+)`)
	// errorRE matches a line the switch prints for a refusal. A 3560-CX on
	// 15.2(7)E9 prints "% Invalid input detected at '^' marker.", "%
	// Incomplete command.", "%Default VLAN 1 may not be deleted.", "%
	// 192.0.2.0 overlaps with Vlan1", "Command rejected: conflicts with
	// Voice vlan", "Error: Could not open file flash:x for reading" and
	// "Rejecting: AES-256 requires a key of 64 hex digits".
	errorRE = regexp.MustCompile(`^(%|Command rejected|Error:|Rejecting:)`)
	// warningRE matches a line it prints beside doing what it was told: "
	// WARNING: Command has been added to the configuration using a type 0
	// password."
	warningRE = regexp.MustCompile(`(?i)^warning\b`)
	// headerRE matches the lines before a configuration: "Building
	// configuration...", "Current configuration : 3077 bytes", "Using 1409
	// out of 524288 bytes", and the comments that tell when it changed.
	headerRE = regexp.MustCompile(`^(Building configuration\.\.\.|Current configuration : [0-9]+ bytes|Using [0-9]+ out of [0-9]+ bytes.*|! (Last configuration change|NVRAM config last updated|No configuration change since last restart).*)$`)
)

// notices are the lines with a "%" that refuse nothing. The switch prints
// them for lines of its own rollback as well, whose last "no key" takes the
// key chain away before its "no key chain" finds none: "% No such
// key-chain".
var notices = slices.Concat(policyOpenNote.Lines[:1], suiteNote.Lines, chainRemoveNote.Lines, directionNote.Lines,
	[]*regexp.Regexp{regexp.MustCompile(`^% No such key-chain$`)})

// refusal reports whether the switch refuses a command with line.
func refusal(line string) bool {
	return errorRE.MatchString(line) && !slices.ContainsFunc(notices, func(n *regexp.Regexp) bool { return n.MatchString(line) })
}

var dialect = &session.Dialect{
	Enable: "enable",
	Exit:   "exit",
	// "exit" in privileged EXEC ends the session; "disable" leaves it for
	// user EXEC, where "enable" asks "Password: ".
	Disable:   "disable",
	Configure: "configure terminal",
	End:       "end",
	// At the width of a terminal the switch scrolls the echo of a long
	// line sideways, and prints the caret of a refusal without the line.
	Setup:       []string{"terminal length 0", "terminal width 0"},
	ShowRunning: "show running-config",
	ShowStartup: "show startup-config",
	ShowVersion: "show version",
	ShowReload:  "show reload",
	WriteMemory: "write memory",
	Reload:      "reload",
	// "reload cancel" prints "*** --- SHUTDOWN ABORTED ---" after the
	// prompt.
	CancelReload:   "reload cancel",
	ScheduleReload: func(minutes int, _ string) string { return fmt.Sprintf("reload in %d:%02d", minutes/60, minutes%60) },
	MaxReload:      MaxReload,
	// A banner without a line end stands before the first prompt:
	// "Authorized access onlysw#".
	Nudge:        true,
	ErrorLine:    refusal,
	WarningLine:  warningRE.MatchString,
	ConfigHeader: func(l string) bool { return headerRE.MatchString(strings.TrimRight(l, " ")) },
	ConfigEnd:    "end",
	Questions: []session.Question{
		// "System configuration has been modified. Save? [yes/no]: " takes
		// a word and a line end, and Ctrl-C to leave.
		{Match: regexp.MustCompile(`\[yes/no\]:$`), About: regexp.MustCompile(`(?i)configuration has been modified`), Proceed: "no\r", Abort: "\x03", Unsaved: true},
		// "Proceed with reload? [confirm]" and "Continue?[confirm]" take
		// one key without a line end.
		{Match: regexp.MustCompile(`\[confirm\]$`), Proceed: "y", Abort: "n"},
	},
	// Ping and traceroute print "Type escape sequence to abort.", which is
	// Ctrl-^.
	Interrupt: "\x1e",
	// A 3560-CX on 15.2(7)E9 offers "diffie-hellman-group-exchange-sha1"
	// and "diffie-hellman-group14-sha1", and an RSA host key signed with
	// SHA-1 alone.
	KeyExchanges:      []string{ssh.InsecureKeyExchangeDH14SHA1},
	HostKeyAlgorithms: []string{ssh.KeyAlgoRSA},
	Timed: &session.Timed{
		// The switch answers "Rollback Confirmed Change: Backing up current
		// running config to flash:infra--Dec-23-16-19-34.484-1": the path
		// of "archive", a dash, the time and a count.
		Configure: func(minutes int) string { return fmt.Sprintf("configure terminal revert timer %d", minutes) },
		Confirm:   "configure confirm",
		// The switch prints the lines it types, pass by pass, then "Total
		// number of passes: 1" and "Rollback Done".
		Revert: "configure revert now",
		Max:    MaxRevert,
		Kept: func(output string) string {
			if m := keptRE.FindStringSubmatch(output); m != nil {
				return m[1]
			}
			return ""
		},
		// "force" before "list" is "% Invalid input".
		Restore: func(kept string) string { return "configure replace " + kept + " list force" },
		// The kept file holds the keys as the change found them, and
		// outlasts the reset that a switch without password recovery
		// offers. On a WS-C3560CX-8PC-S on 15.2(7)E9, "delete /force
		// flash:infra--Dec-27-14-01-45.770-88" prints nothing.
		Delete: func(kept string) string { return "delete /force " + kept },
		None:   func(output string) bool { return strings.Contains(output, "%No Rollback Confirmed Change pending") },
		// A rollback gives up with "Rollback aborted after 5 passes" and
		// lists what it could not type under "The following commands are
		// failed to apply to the IOS image."
		Failed: func(output string) bool {
			return strings.Contains(output, "Rollback aborted") || strings.Contains(output, "failed to apply")
		},
	},
}

// Dialect is the CLI of IOS 15.2(7)E.
func Dialect() *session.Dialect { return dialect }
