package gnoi

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/openconfig/gnoi/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	"github.com/uubk/gnxi-kit/v2/cli/session"
)

// Probes are the ping and the traceroute of the switch.
type Probes struct{}

// defaultInstance names the network instance without a VRF.
const defaultInstance = "default"

// hostRE is a host name with a domain: one without could read as a
// keyword of the command.
var hostRE = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z][A-Za-z0-9-]*\.?$`)

// maxHostName is the length of the longest host name in DNS.
const maxHostName = 253

// destination is the destination dest of a probe as it is typed: an IPv4
// address, or a host name the switch resolves. A 3560-CX on 15.2(7)E9
// probes over IPv4 alone ("ping ipv6" is a host name to it) and has no
// VRF.
func destination(instance, dest string, l3 types.L3Protocol) (string, error) {
	switch {
	case l3 == types.L3Protocol_IPV6:
		return "", status.Error(codes.InvalidArgument, "IPv6 is not supported")
	case instance != "" && !strings.EqualFold(instance, defaultInstance):
		return "", status.Errorf(codes.InvalidArgument, "the switch probes in its default network instance only, not in %q", instance)
	}
	if v, err := conf.IPv4.Canonical(dest); err == nil {
		return v, nil
	}
	if len(dest) <= maxHostName && hostRE.MatchString(dest) {
		return dest, nil
	}
	return "", status.Errorf(codes.InvalidArgument, "the destination %q is neither an IPv4 address nor a host name with a domain", dest)
}

var (
	// translatingRE is what a probe prints of a destination it takes for a
	// host name: "Translating \"host.example.org\"", and then "% Invalid
	// input detected at '^' marker." where "no ip domain-lookup" keeps it
	// from asking, or "% Unrecognized host or address, or protocol not
	// running." where no server knows the name.
	translatingRE = regexp.MustCompile(`(?m)^Translating "`)
	refusalRE     = regexp.MustCompile(`(?m)^%.*$`)
)

// unparsed is the error of a probe whose output text is not understood:
// NotFound for a destination the switch cannot resolve, and
// InvalidArgument for another probe it refuses, each with what it says.
func unparsed(command, text string) error {
	refusals := refusalRE.FindAllString(text, -1)
	switch {
	case len(refusals) > 0 && translatingRE.MatchString(text):
		return status.Errorf(codes.NotFound, "the switch cannot resolve the destination: %s", strings.TrimSpace(refusals[len(refusals)-1]))
	case len(refusals) > 0:
		return status.Errorf(codes.InvalidArgument, "the switch refuses the probe: %s", strings.TrimSpace(refusals[len(refusals)-1]))
	}
	return status.Errorf(codes.Unknown, "%q: %v: %q", command, session.ErrUnknownOutput, strings.TrimSpace(text))
}

// atoi is the number of digits its regular expression matched; one too
// large for an int32 is the largest.
func atoi(digits string) int64 {
	n, err := strconv.ParseInt(digits, 10, 32)
	if err != nil {
		return math.MaxInt32
	}
	return n
}

// ms is a count of milliseconds in nanoseconds.
func ms(digits string) int64 { return atoi(digits) * int64(time.Millisecond) }
