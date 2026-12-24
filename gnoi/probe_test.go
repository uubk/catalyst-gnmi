package gnoi

import (
	"testing"
	"time"

	spb "github.com/openconfig/gnoi/system"
	"github.com/openconfig/gnoi/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const msec = int64(time.Millisecond)

// The command of a ping names what the request names, in the order the
// switch takes it, and waits whole seconds.
func TestPingProbe(t *testing.T) {
	for _, c := range []struct {
		name    string
		req     *spb.PingRequest
		command string
		timeout time.Duration
		code    codes.Code
	}{
		{name: "the defaults", req: &spb.PingRequest{Destination: "192.0.2.1"}, command: "ping 192.0.2.1 repeat 5 timeout 2", timeout: 40 * time.Second},
		{name: "everything", req: &spb.PingRequest{Destination: "192.0.2.1", Count: 3, Wait: int64(1500 * time.Millisecond), Size: 200, DoNotFragment: true, Source: "192.0.2.2", NetworkInstance: "DEFAULT", DoNotResolve: true},
			command: "ping 192.0.2.1 repeat 3 timeout 2 size 200 df-bit source 192.0.2.2", timeout: 36 * time.Second},
		{name: "a host name", req: &spb.PingRequest{Destination: "host.example.org", Count: 1}, command: "ping host.example.org repeat 1 timeout 2", timeout: 32 * time.Second},
		{name: "a word", req: &spb.PingRequest{Destination: "ipv6"}, code: codes.InvalidArgument},
		{name: "IPv6", req: &spb.PingRequest{Destination: "192.0.2.1", L3Protocol: types.L3Protocol_IPV6}, code: codes.InvalidArgument},
		{name: "a VRF", req: &spb.PingRequest{Destination: "192.0.2.1", NetworkInstance: "red"}, code: codes.InvalidArgument},
		{name: "without end", req: &spb.PingRequest{Destination: "192.0.2.1", Count: -1}, code: codes.InvalidArgument},
		{name: "an interval", req: &spb.PingRequest{Destination: "192.0.2.1", Interval: 1}, code: codes.InvalidArgument},
		{name: "too small", req: &spb.PingRequest{Destination: "192.0.2.1", Size: 35}, code: codes.InvalidArgument},
		{name: "a source that is a name", req: &spb.PingRequest{Destination: "192.0.2.1", Source: "Vlan1"}, code: codes.InvalidArgument},
		{name: "too long", req: &spb.PingRequest{Destination: "192.0.2.1", Count: 1000}, code: codes.InvalidArgument},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := pingProbe(c.req)
			if status.Code(err) != c.code {
				t.Fatalf("pingProbe: %v; want %v", err, c.code)
			}
			if p.Command != c.command || p.Timeout != c.timeout {
				t.Errorf("pingProbe = %q within %v; want %q within %v", p.Command, p.Timeout, c.command, c.timeout)
			}
		})
	}
}

// What a 3560-CX on 15.2(7)E9 printed for a ping.
func TestParsePing(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       *spb.PingResponse
	}{
		{name: "answered", text: "Type escape sequence to abort.\nSending 3, 200-byte ICMP Echos to 192.0.2.1, timeout is 1 seconds:\nPacket sent with the DF bit set\n!!!\nSuccess rate is 100 percent (3/3), round-trip min/avg/max = 1/2/4 ms\n",
			want: &spb.PingResponse{Source: "192.0.2.1", Bytes: 200, Sent: 3, Received: 3, MinTime: msec, AvgTime: 2 * msec, MaxTime: 4 * msec}},
		{name: "from a source", text: "Type escape sequence to abort.\nSending 2, 100-byte ICMP Echos to 192.0.2.1, timeout is 2 seconds:\nPacket sent with a source address of 192.0.2.2 \n!.\nSuccess rate is 50 percent (1/2), round-trip min/avg/max = 1/1/1 ms\n",
			want: &spb.PingResponse{Source: "192.0.2.1", Bytes: 100, Sent: 2, Received: 1, MinTime: msec, AvgTime: msec, MaxTime: msec}},
		{name: "unanswered", text: "Type escape sequence to abort.\nSending 2, 100-byte ICMP Echos to 192.0.2.99, timeout is 1 seconds:\n..\nSuccess rate is 0 percent (0/2)\n",
			want: &spb.PingResponse{Source: "192.0.2.99", Bytes: 100, Sent: 2}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := parsePing(c.text)
			if err != nil || len(got) != 1 {
				t.Fatalf("parsePing = %v, %v; want one response", got, err)
			}
			if !proto.Equal(got[0], c.want) {
				t.Errorf("parsePing = %v; want %v", got[0], c.want)
			}
		})
	}
	for text, code := range map[string]codes.Code{
		"Type escape sequence to abort.\n": codes.Unknown,
		"Translating \"nosuch.example.org\"\n\nping nosuch.example.org repeat 1 timeout 2\n                         ^\n% Invalid input detected at '^' marker.\n": codes.NotFound,
		"% Unrecognized host or address, or protocol not running.\n": codes.InvalidArgument,
	} {
		if _, err := parsePing(text); status.Code(err) != code {
			t.Errorf("parsePing(%q): %v; want %v", text, err, code)
		}
	}
}

// The switch traces one way; a request that asks for another is refused.
func TestTracerouteProbe(t *testing.T) {
	for _, c := range []struct {
		name    string
		req     *spb.TracerouteRequest
		command string
		code    codes.Code
	}{
		{name: "the defaults", req: &spb.TracerouteRequest{Destination: "192.0.2.1"}, command: "traceroute 192.0.2.1"},
		{name: "what the switch does, said", req: &spb.TracerouteRequest{Destination: "192.0.2.1", InitialTtl: 1, MaxTtl: 30, Wait: int64(3 * time.Second), L4Protocol: spb.TracerouteRequest_UDP}, command: "traceroute 192.0.2.1"},
		{name: "another first TTL", req: &spb.TracerouteRequest{Destination: "192.0.2.1", InitialTtl: 2}, code: codes.InvalidArgument},
		{name: "another last TTL", req: &spb.TracerouteRequest{Destination: "192.0.2.1", MaxTtl: 5}, code: codes.InvalidArgument},
		{name: "another wait", req: &spb.TracerouteRequest{Destination: "192.0.2.1", Wait: int64(time.Second)}, code: codes.InvalidArgument},
		{name: "a source", req: &spb.TracerouteRequest{Destination: "192.0.2.1", Source: "192.0.2.2"}, code: codes.InvalidArgument},
		{name: "TCP", req: &spb.TracerouteRequest{Destination: "192.0.2.1", L4Protocol: spb.TracerouteRequest_TCP}, code: codes.InvalidArgument},
		{name: "no names", req: &spb.TracerouteRequest{Destination: "192.0.2.1", DoNotResolve: true}, code: codes.InvalidArgument},
		{name: "a word", req: &spb.TracerouteRequest{Destination: "numeric"}, code: codes.InvalidArgument},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := tracerouteProbe(c.req)
			if status.Code(err) != c.code {
				t.Fatalf("tracerouteProbe: %v; want %v", err, c.code)
			}
			if p.Command != c.command {
				t.Errorf("tracerouteProbe = %q; want %q", p.Command, c.command)
			}
			if err == nil && p.Timeout != 5*time.Minute {
				t.Errorf("tracerouteProbe may take %v; want the 30 TTLs of 3 probes of 3 s, and the slack", p.Timeout)
			}
		})
	}
}

func hop(n int32, addr, name string, rtt int64, state spb.TracerouteResponse_State) *spb.TracerouteResponse {
	return &spb.TracerouteResponse{Hop: n, Address: addr, Name: name, Rtt: rtt, State: state}
}

// The first two are what a 3560-CX on 15.2(7)E9 printed; the others are
// the forms Cisco documents.
func TestParseTraceroute(t *testing.T) {
	const none, ok, unknown = spb.TracerouteResponse_NONE, spb.TracerouteResponse_DEFAULT, spb.TracerouteResponse_UNKNOWN
	for _, c := range []struct {
		name, text string
		want       []*spb.TracerouteResponse
	}{
		{name: "one hop", text: "Type escape sequence to abort.\nTracing the route to 192.0.2.1\nVRF info: (vrf in name/id, vrf out name/id)\n  1 192.0.2.1 4 msec 0 msec 3 msec\n",
			want: []*spb.TracerouteResponse{{DestinationAddress: "192.0.2.1", Hops: 30},
				hop(1, "192.0.2.1", "", 4*msec, ok), hop(1, "192.0.2.1", "", 0, ok), hop(1, "192.0.2.1", "", 3*msec, ok)}},
		{name: "nobody answers", text: "Type escape sequence to abort.\nTracing the route to 192.0.2.99\nVRF info: (vrf in name/id, vrf out name/id)\n  1  *  *  * \n  2  *  * \n",
			want: []*spb.TracerouteResponse{{DestinationAddress: "192.0.2.99", Hops: 30},
				hop(1, "", "", 0, none), hop(1, "", "", 0, none), hop(1, "", "", 0, none), hop(2, "", "", 0, none), hop(2, "", "", 0, none)}},
		{name: "names, two routers at a hop and an error", text: "Tracing the route to host.example.org (198.51.100.7)\nVRF info: (vrf in name/id, vrf out name/id)\n" +
			"  1 gw.example.org (192.0.2.1) 4 msec 0 msec 3 msec\n  2 203.0.113.1 8 msec\n    203.0.113.2 9 msec *\n 10 198.51.100.1 12 msec !H *  16 msec !H\n",
			want: []*spb.TracerouteResponse{{DestinationName: "host.example.org", DestinationAddress: "198.51.100.7", Hops: 30},
				hop(1, "192.0.2.1", "gw.example.org", 4*msec, ok), hop(1, "192.0.2.1", "gw.example.org", 0, ok), hop(1, "192.0.2.1", "gw.example.org", 3*msec, ok),
				hop(2, "203.0.113.1", "", 8*msec, ok), hop(2, "203.0.113.2", "", 9*msec, ok), hop(2, "", "", 0, none),
				hop(10, "198.51.100.1", "", 12*msec, unknown), hop(10, "", "", 0, none), hop(10, "198.51.100.1", "", 16*msec, unknown)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseTraceroute(c.text)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("parseTraceroute = %v; want %v", got, c.want)
			}
			for i := range got {
				if !proto.Equal(got[i], c.want[i]) {
					t.Errorf("response %d is %v; want %v", i, got[i], c.want[i])
				}
			}
		})
	}
	if _, err := parseTraceroute("% Unrecognized host or address.\n"); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a traceroute the switch refuses: %v; want InvalidArgument", err)
	}
}
