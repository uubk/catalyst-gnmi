# Known issues

- The grammar leaves the `crypto pki` blocks out: the certificate of the web interface is the switch's own.
- Blanks around a line of a banner are dropped, as the engine holds a text of several lines.
- A trunk that allows no VLAN or all but some (`switchport trunk allowed vlan none`, `except`) has no node; such a line counts as one without a command.
- MACsec covers a link between two switches with pre-shared keys. The description and the lifetimes of a key chain, a policy without replay protection (`no replay-protection`), `macsec` for a host that signs in with 802.1X and `macsec replay-protection` of a port have no nodes.
- The RA guard has no node for a policy of a VLAN (`vlan configuration`), which the switch prints for VLANs of equal content as one block, for `match` of a policy, nor for the VLANs of a port's policy.
- IGMP snooping has nodes for the querier and the wait after a leave; the lines of one VLAN, the robustness, the query count, report suppression and `no ip igmp snooping` have none.
- The sizes of frames (`system mtu`) are the ones that hold from the next start; the state tree has no leaf for the sizes in use, and a size that waits for a reload when the gateway starts is not listed as waiting.
- Nothing shows a key of a user of SNMP, so the gateway types the keys with a user that is new or whose group or protocols change: other keys alone change nothing, and a user that a change that failed removed is not made again. SNMP has nodes for version 3 alone: users, groups, views and hosts of traps; communities, informs, the location, the contact and users of another engine have none, and several hosts print in an order the grammar does not know.
- Routed ports (`no switchport`) and their addresses have no nodes.
- `power inline auto` without a limit is how a port is without the line, so the model refuses it rather than hold a value the switch does not print.
- The switch's rollback cannot take back `exec-timeout` of a line (it types `no exec-timeout`, which is `exec-timeout 0 0`); the gateway reads the configuration after a rollback and reports what differs.
- No capture shows a fan, a second power supply, a spanning tree port in another role or state than designated and forwarding, or a switch without a spanning tree; `state` reads those as Cisco documents them.
- The gateway generates no host key: `crypto key generate rsa modulus 2048 label <name>` and `ip ssh rsa keypair-name <name>` replace it without ending a session, but the gateway would have to learn the key it then checks the switch against.
- `traceroute` takes nothing but its destination on one line, so a request for other TTLs, another wait, a source or no names is refused, and a trace nobody answers takes 270 s.
- `ping` prints no line per reply; the one response is its summary.
- Install deletes no image. A flash without room refuses the image (`TOO_LARGE`), and an old one is deleted on the CLI.
- The switch takes an image over SCP at about 35 KB/s: 11 minutes for the 23 MB of a 3560-CX image.
- The fake switch of `sim` has no serial console, no pager and no line width.
