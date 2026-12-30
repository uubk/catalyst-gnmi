# Changelog

## [1.9.0](https://github.com/uubk/catalyst-gnmi/compare/v1.8.0...v1.9.0) (2026-12-30)


### Features

* **ios:** model snmp ifmib ifindex persist ([9d560d2](https://github.com/uubk/catalyst-gnmi/commit/9d560d2e8c0bff3fee10326312fc652eb6a51fa7))
* **ios:** model snmp ifmib ifindex persist ([b915a9e](https://github.com/uubk/catalyst-gnmi/commit/b915a9edda29d5a7172c1d316ee8771027d29e52))

## [1.8.0](https://github.com/uubk/catalyst-gnmi/compare/v1.7.0...v1.8.0) (2026-12-29)


### Features

* **state:** serve the ifIndex of each interface ([41dde1b](https://github.com/uubk/catalyst-gnmi/commit/41dde1b4018ce371407027342dfcf555b38ca388))
* **state:** serve the ifIndex of each interface ([b48aacd](https://github.com/uubk/catalyst-gnmi/commit/b48aacdfd98bfa5a111eaaec6f600c35b8f5fa48))

## [1.7.0](https://github.com/uubk/catalyst-gnmi/compare/v1.6.0...v1.7.0) (2026-12-29)


### Features

* model NetFlow Lite, remote SPAN VLANs and SPAN sessions ([fbf52ee](https://github.com/uubk/catalyst-gnmi/commit/fbf52eee5267cab41540898d7d8914ec397a6240))
* model NetFlow Lite, remote SPAN VLANs and SPAN sessions ([4f4ba3a](https://github.com/uubk/catalyst-gnmi/commit/4f4ba3afc61ab10ad2960c3cc6ca303a726065d6))


### Bug Fixes

* place NetFlow and SPAN lines where a 3560-CX prints them ([a543916](https://github.com/uubk/catalyst-gnmi/commit/a5439160af4cf121dfa355162d08b38878025d51))
* print a monitor session's lines together, and NetFlow defaults as a 3560-CX does ([70b0718](https://github.com/uubk/catalyst-gnmi/commit/70b07184d3d458db4ceac06caf8a4075c996f931))

## [1.6.0](https://github.com/uubk/catalyst-gnmi/compare/v1.5.0...v1.6.0) (2026-12-28)


### Features

* turn IGMP snooping off and on again per VLAN ([7403361](https://github.com/uubk/catalyst-gnmi/commit/7403361f4769bbc4772f8a0dd9278c36d776132a))


### Bug Fixes

* **deps:** build on gnxi-kit 2.7.1, which tells no restart from a minute-resolution uptime ([cb526f4](https://github.com/uubk/catalyst-gnmi/commit/cb526f462224d8028dcc6e6569d277a851ac1d81))

## [1.5.0](https://github.com/uubk/catalyst-gnmi/compare/v1.4.3...v1.5.0) (2026-12-28)


### Features

* log in by key in the simulator and refuse passwords as the switch does ([de577d8](https://github.com/uubk/catalyst-gnmi/commit/de577d8193416cc0bfafcd624bd40cfd681a0de1))
* prove the gateway's SSH key login on the Catalyst ([b4854c3](https://github.com/uubk/catalyst-gnmi/commit/b4854c3df74a5ccc96b28afd1d3c8b3773458584))


### Bug Fixes

* **deps:** build on gnxi-kit 2.7.0, which proves key logins ([199c919](https://github.com/uubk/catalyst-gnmi/commit/199c919078b5d4d20f28f6736dc350693be597f6))

## [1.4.3](https://github.com/uubk/catalyst-gnmi/compare/v1.4.2...v1.4.3) (2026-12-27)


### Bug Fixes

* **deps:** update gnxi-kit to v2.6.1 ([0e4c5a6](https://github.com/uubk/catalyst-gnmi/commit/0e4c5a6a7bdae119a5042f138ac86f9aab84c86d))

## [1.4.2](https://github.com/uubk/catalyst-gnmi/compare/v1.4.1...v1.4.2) (2026-12-27)


### Bug Fixes

* **deps:** update gnxi-kit to v2.6.0 ([6df8327](https://github.com/uubk/catalyst-gnmi/commit/6df832772d046379a357a4513c5466fe8ef4affb))
* list type 6 keys the gateway did not write as typed again ([a53739a](https://github.com/uubk/catalyst-gnmi/commit/a53739a1a21fb43ed347b6485093817623ae9523))

## [1.4.1](https://github.com/uubk/catalyst-gnmi/compare/v1.4.0...v1.4.1) (2026-12-27)


### Bug Fixes

* delete the kept configuration once a change is confirmed or rolled back ([76bb74c](https://github.com/uubk/catalyst-gnmi/commit/76bb74c7472a58aacba36595932bea743ac8d87d))
* **deps:** update gnxi-kit to v2.5.0 ([8756d90](https://github.com/uubk/catalyst-gnmi/commit/8756d900f92d3c1dd13cadb3a72c9fea29a6488a))

## [1.4.0](https://github.com/uubk/catalyst-gnmi/compare/v1.3.2...v1.4.0) (2026-12-27)


### Features

* Catalyst hardening: password recovery, type 6 keys, key login, SNMP key changes ([980fff5](https://github.com/uubk/catalyst-gnmi/commit/980fff5cfc9cf574bf9829acd669c50ab95d325a))
* keep type 6 keys from being typed again and show keys changed beside the gateway ([fbe1a5b](https://github.com/uubk/catalyst-gnmi/commit/fbe1a5b9658e3775d1f20427b4ee849a38df8889))
* model password recovery, AES password encryption and SSH login methods ([763b0ea](https://github.com/uubk/catalyst-gnmi/commit/763b0ea8ebfe804bcc52de6bf6394790af933275))


### Bug Fixes

* **deps:** update gnxi-kit to v2.3.0 ([231aa6a](https://github.com/uubk/catalyst-gnmi/commit/231aa6a73912b7982b1ddb56edf48ad69150902d))
* type a user of SNMP again when its keys change ([9725f0a](https://github.com/uubk/catalyst-gnmi/commit/9725f0a47ea5465337856f11fd21295d833a7be6))

## [1.3.2](https://github.com/uubk/catalyst-gnmi/compare/v1.3.1...v1.3.2) (2026-12-27)


### Bug Fixes

* take the wrapped last line of a port's portfast warning as a note ([bed1b95](https://github.com/uubk/catalyst-gnmi/commit/bed1b954429696a4ea3f62991f294f0a8d488639))

## [1.3.1](https://github.com/uubk/catalyst-gnmi/compare/v1.3.0...v1.3.1) (2026-12-26)


### Bug Fixes

* **deps:** update gnxi-kit to v2.2.1 ([17c5e8d](https://github.com/uubk/catalyst-gnmi/commit/17c5e8d1a83ee69e48d88d31bb07ac680a69b057))
* leave privileged EXEC with disable to prove a new enable password ([6f78c6f](https://github.com/uubk/catalyst-gnmi/commit/6f78c6fa6aef36606ca02fcfb9dc016f084ebca0))

## [1.3.0](https://github.com/uubk/catalyst-gnmi/compare/v1.2.0...v1.3.0) (2026-12-26)


### Features

* a port that is open before a device signs in ([fa31bdc](https://github.com/uubk/catalyst-gnmi/commit/fa31bdc39ea5c7d69f29a54b5fb18ad61164b5d2))
* a port that sends no CDP ([7aa30f2](https://github.com/uubk/catalyst-gnmi/commit/7aa30f2438f69f5e917db76be703b7463147786d))
* CDP of the switch, device tracking, loop guard, access class of the VTY lines ([c44b19f](https://github.com/uubk/catalyst-gnmi/commit/c44b19fb32e71ecaac16f0b29c99148e60401c8a))
* ports while no RADIUS server answers, option 82, attribute 8 ([fd334f6](https://github.com/uubk/catalyst-gnmi/commit/fd334f6465e9fa4434ef03520b36c5bcabea2d7b))
* session end by RADIUS, accounting updates, DHCP snooping, BPDU filter ([78a8d2d](https://github.com/uubk/catalyst-gnmi/commit/78a8d2d147d93f55b9998d69c7fee6e74dd924ed))
* the description of a MACsec key chain ([9558919](https://github.com/uubk/catalyst-gnmi/commit/9558919b9651ef0f36f9a1c9c726d685c06356dd))
* the lines of an access port, templates in full, access lists, server groups ([8e2f038](https://github.com/uubk/catalyst-gnmi/commit/8e2f038d187d40346828a479d8a9d0349cfcb5c0))
* the location and the contact of SNMP ([5c78d6f](https://github.com/uubk/catalyst-gnmi/commit/5c78d6f578c6fd181501070a786f1cc73b2cf993))

## [1.2.0](https://github.com/uubk/catalyst-gnmi/compare/v1.1.0...v1.2.0) (2026-12-26)


### Features

* interface templates ([4de6a60](https://github.com/uubk/catalyst-gnmi/commit/4de6a60be0228af7d5520035e4bdd76cacb3d356))


### Bug Fixes

* name of a MACsec key ends at 32 hex digits ([11453a8](https://github.com/uubk/catalyst-gnmi/commit/11453a8ce5074d9fcbb834e672f3c5ef85b9abaa))

## [1.1.0](https://github.com/uubk/catalyst-gnmi/compare/v1.0.0...v1.1.0) (2026-12-25)


### Features

* MACsec between switches ([467762f](https://github.com/uubk/catalyst-gnmi/commit/467762fc7be1639cf377b844955d6e6bc397818c))
* RA guard policies and IGMP querier ([9937852](https://github.com/uubk/catalyst-gnmi/commit/993785238e8ec7c6311b35c62fbbdd7ac6d6e218))
* RA guard policy of a VLAN ([188579d](https://github.com/uubk/catalyst-gnmi/commit/188579d7e54224546e1969a9a6c07c884ee5c751))
* sizes of frames ([4b548a8](https://github.com/uubk/catalyst-gnmi/commit/4b548a83ff8447ebe3d6d39b52a6d84b5cb4be1c))
* SNMP version 3 ([5f17362](https://github.com/uubk/catalyst-gnmi/commit/5f17362f45611dbcf20fcfbb575db37a32e9715f))


### Bug Fixes

* **deps:** update gnxi-kit to v2.2.0 ([2ae3cfd](https://github.com/uubk/catalyst-gnmi/commit/2ae3cfd9f40e18e0431cb4be8ec19c82e60631b9))

## 1.0.0 (2026-12-24)


### Features

* add catalyst-gnmi, a gNMI gateway for Cisco Catalyst switches running IOS 15.2(7)E ([0b7c012](https://github.com/uubk/catalyst-gnmi/commit/0b7c012f6cb24719b2da39b69237a9a30d42dde9))
