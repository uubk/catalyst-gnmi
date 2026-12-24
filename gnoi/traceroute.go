package gnoi

import (
	"regexp"
	"strings"
	"time"

	spb "github.com/openconfig/gnoi/system"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	kit "github.com/uubk/gnxi-kit/v2/cli/gnoi"
	"github.com/uubk/gnxi-kit/v2/cli/session"
)

// Traceroute as a 3560-CX on 15.2(7)E9 takes it on one line: "traceroute
// address" and nothing else ("numeric", "timeout", "probe", "ttl" and
// "source" are each "% Invalid input"). It sends three probes to each TTL
// from 1 to 30, waits three seconds for each, and stops at the destination.
const (
	tracerouteMinTTL = 1
	tracerouteMaxTTL = 30
	tracerouteWait   = 3 * time.Second
	tracerouteProbes = 3
)

// Traceroute traces the route to a destination from the switch, as the
// switch does it and no other way: a request that asks for other TTLs,
// another wait or a source is refused. The switch prints the hops when it
// is done; they are sent then, after a response that names the destination:
// one response for each probe of a hop.
func (Probes) Traceroute(_ *kit.Target, req *spb.TracerouteRequest) (kit.Probe, func(string) ([]*spb.TracerouteResponse, error), error) {
	probe, err := tracerouteProbe(req)
	if err != nil {
		return kit.Probe{}, nil, err
	}
	return probe, parseTraceroute, nil
}

// tracerouteProbe is the command of req.
func tracerouteProbe(req *spb.TracerouteRequest) (kit.Probe, error) {
	fixed := func(what string) (kit.Probe, error) {
		return kit.Probe{}, status.Errorf(codes.InvalidArgument, "the switch traces from TTL %d to %d and waits %v for each of %d probes: %s is not supported",
			tracerouteMinTTL, tracerouteMaxTTL, tracerouteWait, tracerouteProbes, what)
	}
	switch first, last, wait := req.GetInitialTtl(), req.GetMaxTtl(), time.Duration(req.GetWait()); {
	case first != 0 && first != tracerouteMinTTL:
		return fixed("another initial_ttl")
	case last != 0 && last != tracerouteMaxTTL:
		return fixed("another max_ttl")
	case wait != 0 && wait != tracerouteWait:
		return fixed("another wait")
	case req.GetSource() != "":
		return fixed("a source")
	case req.GetDoNotFragment():
		return fixed("do_not_fragment")
	case req.GetDoNotResolve():
		// The switch looks up the names of hops where "ip domain-lookup"
		// has it do so.
		return fixed("do_not_resolve")
	case req.GetL4Protocol() == spb.TracerouteRequest_TCP:
		// The switch sends probes of its own kind; ICMP, the default of
		// the request, is taken for it, and so is UDP.
		return fixed("TCP")
	}
	_, timeout, err := kit.Bounded((tracerouteMaxTTL-tracerouteMinTTL+1)*tracerouteProbes, tracerouteWait, time.Second)
	if err != nil {
		return kit.Probe{}, err
	}
	dest, err := destination(req.GetNetworkInstance(), req.GetDestination(), req.GetL3Protocol())
	if err != nil {
		return kit.Probe{}, err
	}
	return kit.Probe{Command: session.CmdTraceroute + " " + dest, Timeout: timeout}, nil
}

var (
	// tracingRE is the line traceroute starts with: "Tracing the route to
	// 192.0.2.1", and with a name "Tracing the route to host.example
	// (192.0.2.1)" as Cisco documents it.
	tracingRE = regexp.MustCompile(`^Tracing the route to (\S+)(?: \((\S+)\))?$`)
	// hopRE is a hop: "  1 192.0.2.1 4 msec 0 msec 3 msec", "  1  *  *  * "
	// for probes nobody answered.
	hopRE = regexp.MustCompile(`^\s*(\d+)\s+(\S.*)$`)
	// answerRE is one probe of a hop: who answered, where the line names
	// it, by address or by name and address, and its time, or "*". Cisco
	// documents that another router that answers a later probe of the hop
	// stands before its time, and a "!H" or the like after the time of an
	// answer that is an error.
	answerRE = regexp.MustCompile(`(?:(\S+) \((\S+)\) |([0-9a-fA-F.:]+) )?(?:(\d+) msec( ![A-Z])?|\*)`)
)

// parseTraceroute reads what traceroute prints as its responses: the
// destination, then one per probe of each hop. A probe nobody answered is
// in state NONE without an address.
func parseTraceroute(text string) ([]*spb.TracerouteResponse, error) {
	var resps []*spb.TracerouteResponse
	var hop int32
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \r\n")
		if m := tracingRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil && resps == nil {
			first := &spb.TracerouteResponse{DestinationAddress: m[1], Hops: tracerouteMaxTTL}
			if m[2] != "" {
				first.DestinationName, first.DestinationAddress = m[1], m[2]
			}
			resps = append(resps, first)
			continue
		}
		if resps == nil {
			continue
		}
		// A line without a number goes on with the hop of the line before.
		rest := strings.TrimSpace(line)
		if m := hopRE.FindStringSubmatch(line); m != nil {
			hop, rest = int32(atoi(m[1])), m[2]
		}
		if hop == 0 {
			continue
		}
		var name, addr string
		for _, a := range answerRE.FindAllStringSubmatch(rest, -1) {
			switch {
			case a[2] != "":
				name, addr = a[1], a[2]
			case a[3] != "":
				name, addr = "", a[3]
			}
			r := &spb.TracerouteResponse{Hop: hop, State: spb.TracerouteResponse_NONE}
			if a[4] != "" {
				r.Address, r.Name, r.Rtt, r.State = addr, name, ms(a[4]), spb.TracerouteResponse_DEFAULT
				if a[5] != "" {
					r.State = spb.TracerouteResponse_UNKNOWN
				}
			}
			resps = append(resps, r)
		}
	}
	if resps == nil {
		return nil, unparsed(session.CmdTraceroute, text)
	}
	return resps, nil
}
