package gnoi

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	spb "github.com/openconfig/gnoi/system"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/uubk/gnxi-kit/v2/cli/conf"
	kit "github.com/uubk/gnxi-kit/v2/cli/gnoi"
	"github.com/uubk/gnxi-kit/v2/cli/session"
)

// Ping as a 3560-CX on 15.2(7)E9 takes it: "ping address [repeat n]
// [timeout s] [size bytes] [df-bit] [source address]". It waits up to its
// timeout for each reply in turn, and prints no name of who answers, so
// that do_not_resolve changes nothing.
const (
	// pingCount is a count of 0: the count gNOI calls typical, and the
	// switch's own.
	pingCount = 5
	pingWait  = 2 * time.Second
	// The switch sends datagrams of 36 to 18024 bytes.
	pingMinSize = 36
	pingMaxSize = 18024
)

// Ping pings a destination from the switch. The switch prints a mark for
// each packet and a summary when it is done: the summary is the one
// response.
func (Probes) Ping(_ *kit.Target, req *spb.PingRequest) (kit.Probe, func(string) ([]*spb.PingResponse, error), error) {
	probe, err := pingProbe(req)
	if err != nil {
		return kit.Probe{}, nil, err
	}
	return probe, parsePing, nil
}

// pingProbe is the command of req.
func pingProbe(req *spb.PingRequest) (kit.Probe, error) {
	count, wait, size := req.GetCount(), time.Duration(req.GetWait()), req.GetSize()
	switch {
	case count < 0:
		return kit.Probe{}, status.Error(codes.InvalidArgument, "the switch pings a count of packets: a count of -1 is not supported")
	case req.GetInterval() != 0:
		return kit.Probe{}, status.Error(codes.InvalidArgument, "the switch sends each packet once the one before is answered: an interval is not supported")
	case wait < 0:
		return kit.Probe{}, status.Errorf(codes.InvalidArgument, "a wait of %v", wait)
	case size != 0 && (size < pingMinSize || size > pingMaxSize):
		return kit.Probe{}, status.Errorf(codes.InvalidArgument, "a size of %d bytes; the switch sends %d to %d", size, pingMinSize, pingMaxSize)
	}
	if count == 0 {
		count = pingCount
	}
	if wait == 0 {
		wait = pingWait
	}
	wait, timeout, err := kit.Bounded(int64(count), wait, time.Second)
	if err != nil {
		return kit.Probe{}, err
	}
	dest, err := destination(req.GetNetworkInstance(), req.GetDestination(), req.GetL3Protocol())
	if err != nil {
		return kit.Probe{}, err
	}
	words := []string{session.CmdPing, dest, "repeat", strconv.Itoa(int(count)), "timeout", strconv.FormatInt(int64(wait/time.Second), 10)}
	if size > 0 {
		words = append(words, "size", strconv.Itoa(int(size)))
	}
	if req.GetDoNotFragment() {
		words = append(words, "df-bit")
	}
	if source := req.GetSource(); source != "" {
		v, err := conf.IPv4.Canonical(source)
		if err != nil {
			return kit.Probe{}, status.Errorf(codes.InvalidArgument, "the source %q is no IPv4 address", source)
		}
		words = append(words, "source", v)
	}
	return kit.Probe{Command: strings.Join(words, " "), Timeout: timeout}, nil
}

var (
	// sendingRE is what ping starts with: "Sending 3, 200-byte ICMP Echos
	// to 192.0.2.1, timeout is 1 seconds:".
	sendingRE = regexp.MustCompile(`^Sending \d+, (\d+)-byte ICMP Echos to (\S+?),`)
	// successRE is its summary: "Success rate is 100 percent (3/3),
	// round-trip min/avg/max = 1/2/4 ms", without the times where nothing
	// answered: "Success rate is 0 percent (0/2)".
	successRE = regexp.MustCompile(`^Success rate is \d+ percent \((\d+)/(\d+)\)(?:, round-trip min/avg/max = (\d+)/(\d+)/(\d+) ms)?`)
)

// parsePing reads what ping prints as its one response, the summary.
func parsePing(text string) ([]*spb.PingResponse, error) {
	sum := &spb.PingResponse{}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if m := sendingRE.FindStringSubmatch(line); m != nil {
			sum.Bytes, sum.Source = int32(atoi(m[1])), m[2]
			continue
		}
		if m := successRE.FindStringSubmatch(line); m != nil {
			sum.Received, sum.Sent = int32(atoi(m[1])), int32(atoi(m[2]))
			if m[3] != "" {
				sum.MinTime, sum.AvgTime, sum.MaxTime = ms(m[3]), ms(m[4]), ms(m[5])
			}
			return []*spb.PingResponse{sum}, nil
		}
	}
	return nil, unparsed(session.CmdPing, text)
}
