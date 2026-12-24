# catalyst-gnmi

A gNMI gateway (with gNOI and gNSI) for Cisco Catalyst switches running classic IOS 15.2(7)E, measured on a
WS-C3560CX-8PC-S. These switches only have a CLI, so the gateway presents their configuration and operational
state as YANG-modelled trees and turns gNMI Set requests into CLI commands over SSH. Every change runs under the
switch's own rollback timer and is confirmed only once it is in place.

The switch must already have `aaa new-model` set, which the gateway never adds or removes, and an `archive`
path, and must not be in VTP server mode. The gateway names what a switch lacks.

Build with `bazel build //:catalyst-gnmi`, or use `ghcr.io/uubk/catalyst-gnmi`. Run `catalyst-gnmi -h` for its flags.

Status: pre-alpha. Not affiliated with Cisco. Cisco, Catalyst and IOS are trademarks of Cisco Systems, Inc.
