// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Realistic per-machine mock device scripts for the Chasm web demo.

import type {MockRule} from '../../src/index.js';

export interface MockScenario {
  id: string;
  label: string;
  rules: MockRule[];
}

const NL = '(?:\\r\\n|\\r|\\n)';

// ---------------------------------------------------------------------------
// Arista EOS (arista-fetch-version)
// ---------------------------------------------------------------------------

const ARISTA_SHOW_VERSION = [
  'Arista DCS-7050SX3-48YC8',
  'Hardware version: 12.01',
  'Serial number: JPE21420819',
  'Hardware MAC address: 444c.a87f.2c90',
  'System MAC address: 44:4c:a8:7f:2c:90',
  '',
  'Software image version: 4.31.2F',
  'Architecture: i686',
  'Internal build version: 4.31.2F-36414327.4312F',
  'Internal build ID: 8a1b7c3e-4f2d-4e9a-9c12-6d3e4f5a6b7c',
  'Image format version: 1.0',
  'Image optimization: None',
  '',
  'Uptime: 47 days, 11 hours and 23 minutes',
  'Total memory: 8041264 kB',
  'Free memory: 5218940 kB',
  '',
  'leaf01-syd01# ',
].join('\r\n');

const ARISTA_SHOW_ENV = [
  'System temperature status is: Ok',
  '',
  '                                                                   Alert   Critical',
  'Sensor  Description                         Temperature  Setpoint  Limit   Limit',
  '------- ----------------------------------- ------------ --------- ------- --------',
  '1       Cpu temp sensor                          38.5 C     65.0 C  85.0 C   95.0 C',
  '2       Front-panel temp sensor                  29.0 C     45.0 C  60.0 C   70.0 C',
  '3       Rear-panel temp sensor                   32.5 C     50.0 C  65.0 C   75.0 C',
  '4       Switch chip sensor                       44.0 C     75.0 C  95.0 C  105.0 C',
  '',
  'System cooling status is: Ok',
  'Ambient temperature: 25 C',
  'Airflow: front-to-back',
  '',
  'Fan       Status      Configured Speed    Actual Speed    Uptime',
  '--------- ----------- ------------------- --------------- ---------------------',
  'Fan1/1    Ok          35%                 6200 RPM        47 days, 11:23:10',
  'Fan2/1    Ok          35%                 6180 RPM        47 days, 11:23:10',
  'Fan3/1    Ok          35%                 6240 RPM        47 days, 11:23:10',
  'Fan4/1    Ok          35%                 6190 RPM        47 days, 11:23:10',
  '',
  'Power                                       Input    Output   Output',
  'Supply  Model                Capacity Status Current  Current  Power    Uptime',
  '------- -------------------- -------- ------ -------- -------- -------- ----------------',
  '1       PWR-500AC-F          500W     Ok     0.64 A   11.20 A  134.4 W  47 days, 11:23',
  '2       PWR-500AC-F          500W     Ok     0.62 A   10.95 A  131.4 W  47 days, 11:23',
  '',
  'leaf01-syd01# ',
].join('\r\n');

const ARISTA_SHOW_ROUTE = [
  'VRF: default',
  'Source Codes:',
  '       C - connected, S - static, K - kernel,',
  '       O - OSPF, IA - OSPF inter area, E1 - OSPF external type 1,',
  '       E2 - OSPF external type 2, N1 - OSPF NSSA external type 1,',
  '       N2 - OSPF NSSA external type 2, B - Other BGP Routes,',
  '       B I - iBGP, B E - eBGP, R - RIP, I L1 - IS-IS level 1,',
  '       I L2 - IS-IS level 2, O3 - OSPFv3, A B - BGP Aggregate,',
  '       A O - OSPF Summary, NG - Nexthop Group Static Route,',
  '       V - VXLAN Control Service, M - Martian,',
  '       DH - DHCP client installed default route',
  '',
  ' S        0.0.0.0/0 [1/0]',
  '           via 10.20.0.1, Management1',
  '',
  'leaf01-syd01# ',
].join('\r\n');

const ARISTA_SHOW_ROUTE_EMPTY = [
  'VRF: default',
  'leaf01-syd01# ',
].join('\r\n');

const ARISTA_PING = [
  'PING 10.20.0.1 (10.20.0.1) 72(100) bytes of data.',
  '80 bytes from 10.20.0.1: icmp_seq=1 ttl=64 time=0.612 ms',
  '80 bytes from 10.20.0.1: icmp_seq=2 ttl=64 time=0.548 ms',
  '80 bytes from 10.20.0.1: icmp_seq=3 ttl=64 time=0.591 ms',
  '80 bytes from 10.20.0.1: icmp_seq=4 ttl=64 time=0.533 ms',
  '80 bytes from 10.20.0.1: icmp_seq=5 ttl=64 time=0.564 ms',
  '',
  '--- 10.20.0.1 ping statistics ---',
  '5 packets transmitted, 5 received, 0% packet loss, time 4ms',
  'rtt min/avg/max/mdev = 0.533/0.569/0.612/0.029 ms, ipg/ewma 1.012/0.584 ms',
  'leaf01-syd01# ',
].join('\r\n');

const aristaSuccess: MockRule[] = [
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nArista Networks EOS\r\nleaf01-syd01 login: ',
    delayMs: 100,
    once: true,
  },
  {
    pattern: new RegExp(`admin${NL}$`),
    response: 'Password: ',
    delayMs: 100,
    once: true,
  },
  {
    pattern: new RegExp(`admin${NL}$`),
    response:
      '\r\nLast login: Mon Dec 22 23:14:08 on ttyS0\r\nleaf01-syd01> ',
    delayMs: 120,
  },
  {
    pattern: new RegExp(`enable${NL}$`),
    response: 'leaf01-syd01# ',
    delayMs: 80,
  },
  {
    pattern: new RegExp(`terminal length 0${NL}$`),
    response: 'Pagination disabled.\r\nleaf01-syd01# ',
    delayMs: 80,
  },
  {
    pattern: new RegExp(`show version${NL}$`),
    response: ARISTA_SHOW_VERSION,
    delayMs: 150,
  },
  {
    pattern: new RegExp(`show system environment all${NL}$`),
    response: ARISTA_SHOW_ENV,
    delayMs: 180,
  },
  {
    pattern: new RegExp(`show ip route 0\\.0\\.0\\.0/0${NL}$`),
    response: ARISTA_SHOW_ROUTE,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`ping \\S+ repeat 5${NL}$`),
    response: ARISTA_PING,
    delayMs: 250,
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: 'leaf01-syd01> ',
    delayMs: 80,
    once: true,
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: '\r\nArista Networks EOS\r\nleaf01-syd01 login: ',
    delayMs: 100,
  },
];

const aristaNoGateway: MockRule[] = [
  ...aristaSuccess.filter(
    (r) => !r.pattern.source.includes('show ip route'),
  ),
  {
    pattern: new RegExp(`show ip route 0\\.0\\.0\\.0/0${NL}$`),
    response: ARISTA_SHOW_ROUTE_EMPTY,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`^${NL}$`),
    response: 'leaf01-syd01# ',
    delayMs: 80,
  },
];

const aristaAuthFail: MockRule[] = [
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nArista Networks EOS\r\nleaf01-syd01 login: ',
    delayMs: 100,
    once: true,
  },
  {
    pattern: new RegExp(`admin${NL}$`),
    response: 'Password: ',
    delayMs: 100,
    once: true,
  },
  {
    pattern: new RegExp(`admin${NL}$`),
    response: ['\r\nLogin incorrect\r\n', 'leaf01-syd01 login: '],
    delayMs: [180, 220],
  },
];

// ---------------------------------------------------------------------------
// Cisco IOS (cisco-fetch-version)
// ---------------------------------------------------------------------------

const CISCO_SHOW_VERSION = [
  'Cisco IOS Software, C2960X Software (C2960X-UNIVERSALK9-M), Version 15.2(7)E8, RELEASE SOFTWARE (fc3)',
  'Technical Support: http://www.cisco.com/techsupport',
  'Copyright (c) 1986-2023 by Cisco Systems, Inc.',
  'Compiled Tue 21-Mar-23 09:42 by mcpre',
  '',
  'ROM: Bootstrap program is C2960X boot loader',
  'BOOTLDR: C2960X Boot Loader (C2960X-HBOOT-M) Version 15.2(3r)E1, RELEASE SOFTWARE (fc1)',
  '',
  'Router uptime is 12 weeks, 4 days, 7 hours, 19 minutes',
  'System returned to ROM by power-on',
  'System image file is "flash:/c2960x-universalk9-mz.152-7.E8/c2960x-universalk9-mz.152-7.E8.bin"',
  'Last reload reason: power-on',
  '',
  'cisco WS-C2960X-48LPS-L (APM86392) processor (revision J0) with 524288K bytes of memory.',
  'Processor board ID FCW2134A0KL',
  'Last reset from power-on',
  '2 Virtual Ethernet interfaces',
  '1 FastEthernet interface',
  '52 Gigabit Ethernet interfaces',
  '512K bytes of flash-simulated non-volatile configuration memory.',
  'Base ethernet MAC Address       : 70:69:5A:3B:8C:00',
  'Model number                    : WS-C2960X-48LPS-L',
  'System serial number            : FCW2134A0KL',
  '',
  'Configuration register is 0xF',
  '',
  'Router# ',
].join('\r\n');

const CISCO_SHOW_LO0 = [
  'Loopback0 is up, line protocol is up ',
  '  Hardware is Loopback',
  '  Description: Management Loopback',
  '  Internet address is 10.0.0.1/32',
  '  MTU 1514 bytes, BW 8000000 Kbit/sec, DLY 5000 usec, ',
  '     reliability 255/255, txload 1/255, rxload 1/255',
  '  Encapsulation LOOPBACK, loopback not set',
  '  Keepalive set (10 sec)',
  '  Last input 00:00:14, output never, output hang never',
  '  Last clearing of "show interface" counters never',
  '  Input queue: 0/75/0/0 (size/max/drops/flushes); Total output drops: 0',
  '  Queueing strategy: fifo',
  '  Output queue: 0/0 (size/max)',
  '  5 minute input rate 0 bits/sec, 0 packets/sec',
  '  5 minute output rate 0 bits/sec, 0 packets/sec',
  '     128 packets input, 10240 bytes, 0 no buffer',
  '     0 input errors, 0 CRC, 0 frame, 0 overrun, 0 ignored, 0 abort',
  '     128 packets output, 10240 bytes, 0 underruns',
  'Router# ',
].join('\r\n');

const CISCO_PING = [
  'Type escape sequence to abort.',
  'Sending 5, 100-byte ICMP Echos to 10.0.0.1, timeout is 2 seconds:',
  '!!!!!',
  'Success rate is 100 percent (5/5), round-trip min/avg/max = 1/1/4 ms',
  'Router# ',
].join('\r\n');

const ciscoSuccess: MockRule[] = [
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nUser Access Verification\r\n\r\nUsername: ',
    delayMs: 100,
  },
  {
    pattern: new RegExp(`admin${NL}$`),
    response: 'Password: ',
    delayMs: 100,
  },
  {
    pattern: new RegExp(`cisco${NL}$`),
    response: '\r\nRouter# ',
    delayMs: 100,
  },
  {
    pattern: new RegExp(`terminal length 0${NL}$`),
    response: '\r\nRouter# ',
    delayMs: 80,
  },
  {
    pattern: new RegExp(`show version${NL}$`),
    response: CISCO_SHOW_VERSION,
    delayMs: 150,
  },
  {
    pattern: new RegExp(`show interface lo0${NL}$`),
    response: CISCO_SHOW_LO0,
    delayMs: 150,
  },
  {
    pattern: new RegExp(`ping \\S+${NL}$`),
    response: CISCO_PING,
    delayMs: 220,
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response:
      '\r\nRouter con0 is now available\r\n\r\n\r\nPress RETURN to get started.\r\n',
    delayMs: 100,
  },
];

const ciscoAuthFail: MockRule[] = [
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nUser Access Verification\r\n\r\nUsername: ',
    delayMs: 100,
  },
  {
    pattern: new RegExp(`admin${NL}$`),
    response: 'Password: ',
    delayMs: 100,
  },
  {
    pattern: new RegExp(`cisco${NL}$`),
    response: ['\r\n% Authentication failed\r\n\r\n', 'Username: '],
    delayMs: [150, 250],
  },
];

// ---------------------------------------------------------------------------
// Shared Juniper Junos EX2200 Outputs
// ---------------------------------------------------------------------------

const JUNOS_PROMPT = '{master:0}\r\nroot@ex2200-syd01> ';
const JUNOS_EDIT_PROMPT = '{master:0}[edit]\r\nroot@ex2200-syd01# ';
const JUNOS_SHELL_PROMPT = 'root@ex2200-syd01% ';

function junosShowVersion(version: string, hostname = 'ex2200-syd01'): string {
  return [
    'fpc0:',
    '--------------------------------------------------------------------------',
    `Hostname: ${hostname}`,
    'Model: ex2200-24t-4g',
    `JUNOS Base OS boot [${version}]`,
    `JUNOS Base OS Software Suite [${version}]`,
    `JUNOS Kernel Software Suite [${version}]`,
    `JUNOS Crypto Software Suite [${version}]`,
    `JUNOS Online Documentation [${version}]`,
    `JUNOS Enterprise Software Suite [${version}]`,
    `JUNOS Packet Forwarding Engine Enterprise Software Suite [${version}]`,
    `JUNOS Routing Software Suite [${version}]`,
    `JUNOS Web Management [${version}]`,
    `JUNOS FIPS mode utilities [${version}]`,
    '',
    `{master:0}\r\nroot@${hostname}> `,
  ].join('\r\n');
}

const JUNOS_SHOW_HARDWARE = [
  'Hardware inventory:',
  'Item             Version  Part number  Serial number     Description',
  'Chassis                                GP0214391284      EX2200-24T-4G',
  'Routing Engine 0 REV 17   750-026468   GP0214391284      EX2200-24T-4G',
  'FPC 0            REV 17   750-026468   GP0214391284      EX2200-24T-4G',
  '  CPU                     BUILTIN      BUILTIN           FPC CPU',
  '  PIC 0                   BUILTIN      BUILTIN           24x 10/100/1000 Base-T',
  '  PIC 1          REV 17   750-026468   GP0214391284      4x GE SFP',
  '    Xcvr 0       REV 01   740-011613   PM210483921       SFP-SX',
  'Power Supply 0                                           PS 100W AC',
  'Fan Tray                                                 Fan Tray',
  '',
  JUNOS_PROMPT,
].join('\r\n');

const JUNOS_SHOW_MAC = [
  'Chassis MAC addresses:',
  '  Public base address     84:b5:9c:42:1a:00',
  '  Public count            64',
  '',
  JUNOS_PROMPT,
].join('\r\n');

const JUNOS_NO_ALARMS = `No alarms currently active\r\n\r\n${JUNOS_PROMPT}`;

const JUNOS_SHOW_ROUTE = [
  '',
  'inet.0: 8 destinations, 8 routes (8 active, 0 holddown, 0 hidden)',
  '+ = Active Route, - = Last Active, * = Both',
  '',
  '0.0.0.0/0          *[Static/5] 14w2d 06:41:12',
  '                    > to 192.168.0.1 via vlan.0',
  '',
  JUNOS_PROMPT,
].join('\r\n');

const JUNOS_PING = [
  'PING 192.168.0.1 (192.168.0.1): 56 data bytes',
  '64 bytes from 192.168.0.1: icmp_seq=0 ttl=64 time=1.284 ms',
  '64 bytes from 192.168.0.1: icmp_seq=1 ttl=64 time=1.092 ms',
  '64 bytes from 192.168.0.1: icmp_seq=2 ttl=64 time=1.115 ms',
  '64 bytes from 192.168.0.1: icmp_seq=3 ttl=64 time=1.048 ms',
  '64 bytes from 192.168.0.1: icmp_seq=4 ttl=64 time=1.103 ms',
  '--- 192.168.0.1 ping statistics ---',
  '5 packets transmitted, 5 packets received, 0% packet loss',
  'round-trip min/avg/max/stddev = 1.048/1.128/1.284/0.081 ms',
  '',
  JUNOS_PROMPT,
].join('\r\n');

function junosAuthFail(hostname = 'ex2200-syd01'): MockRule[] {
  return [
    {
      pattern: new RegExp(`^${NL}$`),
      response: `\r\n${hostname} (ttyu0)\r\n\r\nlogin: `,
      delayMs: 100,
      once: true,
    },
    {
      pattern: new RegExp(`root${NL}$`),
      response: 'Password:',
      delayMs: 100,
    },
    {
      pattern: new RegExp(`juniper123${NL}$`),
      response: ['\r\nAuthentication failed\r\n', 'login: '],
      delayMs: [150, 220],
    },
  ];
}

// ---------------------------------------------------------------------------
// Juniper Fetch Version (juniper-fetch-version)
// ---------------------------------------------------------------------------

const juniperVersionSuccess: MockRule[] = [
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nex2200-syd01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
    once: true,
  },
  {
    pattern: new RegExp(`root${NL}$`),
    response: 'Password:',
    delayMs: 100,
  },
  {
    pattern: new RegExp(`juniper123${NL}$`),
    response: `\r\n--- JUNOS 12.3R12-S15 built 2020-01-22 10:15:34 UTC\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`cli${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 100,
  },
  {
    pattern: new RegExp(`show version${NL}$`),
    response: junosShowVersion('12.3R12-S15'),
    delayMs: 150,
  },
  {
    pattern: new RegExp(`show chassis hardware${NL}$`),
    response: JUNOS_SHOW_HARDWARE,
    delayMs: 150,
  },
  {
    pattern: new RegExp(`show chassis mac-addresses${NL}$`),
    response: JUNOS_SHOW_MAC,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`show chassis alarms${NL}$`),
    response: JUNOS_NO_ALARMS,
    delayMs: 100,
  },
  {
    pattern: new RegExp(`show system alarms${NL}$`),
    response: JUNOS_NO_ALARMS,
    delayMs: 100,
  },
  {
    pattern: new RegExp(`show route 0/0 exact${NL}$`),
    response: JUNOS_SHOW_ROUTE,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`ping count 5 \\S+${NL}$`),
    response: JUNOS_PING,
    delayMs: 250,
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: `\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 80,
    once: true,
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: '\r\nlogout\r\n\r\nex2200-syd01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
  },
];

const juniperVersionNoGateway: MockRule[] = [
  ...juniperVersionSuccess.filter(
    (r) => !r.pattern.source.includes('show route'),
  ),
  {
    pattern: new RegExp(`show route 0/0 exact${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`^${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 80,
  },
];

// ---------------------------------------------------------------------------
// Juniper Upgrade (juniper-upgrade)
// ---------------------------------------------------------------------------

const JUNOS_LS_VAR_TMP = [
  'total 236816',
  '-rw-r--r--  1 root  wheel  121242624 Dec 23 13:52 jinstall-ex-2200-12.3R12-S15-domestic-signed.tgz',
  'drwxr-xr-x  2 root  wheel        512 Nov  9  2018 pics',
  'drwxr-xr-x  2 root  wheel        512 Nov  9  2018 rtsdb',
  JUNOS_SHELL_PROMPT,
].join('\r\n');

const JUNOS_UPGRADE_CHUNKS = [
  [
    'Checking package integrity...',
    'fpc0:',
    'Verifying the signature of the new package...',
    'Verified jinstall-ex-2200-12.3R12-S15-domestic-signed.tgz signed by PackageProductionRSA_2020',
    'Installing package \'/var/tmp/jinstall-ex-2200-12.3R12-S15-domestic-signed.tgz\' ...',
    '',
  ].join('\r\n'),
  [
    'WARNING: A reboot is required to install the software',
    'Saving state for rollback ...',
    'fpc0:',
    'Validating on fpc0',
    'Done with validate on fpc0',
    'Unpacking bundle: jinstall-ex-2200-12.3R12-S15-domestic-signed.tgz',
    'WARNING: This package will override the active Junos image.',
    'JUNOS 12.3R12-S15 will become active at next reboot.',
    'Rebooting ...',
    '',
  ].join('\r\n'),
  [
    'Shutdown NOW!',
    '*** FINAL System shutdown message from root@ex2200-syd01 ***',
    'System going down IMMEDIATELY',
    '',
  ].join('\r\n'),
  [
    'U-Boot 1.1.6 (Feb 20 2014 - 16:48:23)',
    'Board: EX2200-24T-4G 4.17',
    'DRAM:  512 MB',
    'Loading /boot/defaults/loader.conf',
    'Kernel entry at 0x01000100 ...',
    'Starting Junos daemons...',
    '',
    'ex2200-syd01 (ttyu0)',
    '',
    'login: ',
  ].join('\r\n'),
];

const juniperUpgradeSuccess: MockRule[] = [
  // Initial newline -> login prompt
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nex2200-syd01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
    once: true,
  },
  // Second newline (from CopyFile -> DoUpgrade) -> shell prompt
  {
    pattern: new RegExp(`^${NL}$`),
    response: JUNOS_SHELL_PROMPT,
    delayMs: 80,
    once: true,
  },
  // Third newline (from AwaitUpgradeComplete -> ReLogin) -> login prompt
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nex2200-syd01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
    once: true,
  },
  // Fourth newline (from GetFinalVersion -> Logout) -> CLI prompt
  {
    pattern: new RegExp(`^${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 80,
  },
  {
    pattern: new RegExp(`^root${NL}$`),
    response: 'Password:',
    delayMs: 100,
  },
  // First login: old version banner
  {
    pattern: new RegExp(`^juniper123${NL}$`),
    response: `\r\n--- JUNOS 12.3R12-S12 built 2018-11-09 04:22:18 UTC\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 120,
    once: true,
  },
  // Second login (post-reboot): new version banner
  {
    pattern: new RegExp(`^juniper123${NL}$`),
    response: `\r\n--- JUNOS 12.3R12-S15 built 2020-01-22 10:15:34 UTC\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`cli${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 100,
  },
  // First show version: pre-upgrade 12.3R12-S12
  {
    pattern: new RegExp(`show version${NL}$`),
    response: junosShowVersion('12.3R12-S12'),
    delayMs: 150,
    once: true,
  },
  // Second show version: post-upgrade 12.3R12-S15
  {
    pattern: new RegExp(`show version${NL}$`),
    response: junosShowVersion('12.3R12-S15'),
    delayMs: 150,
  },
  {
    pattern: new RegExp(`start shell user root${NL}$`),
    response: JUNOS_SHELL_PROMPT,
    delayMs: 100,
  },
  {
    pattern: new RegExp(`mount_msdosfs /dev/da1s1 /mnt${NL}$`),
    response: JUNOS_SHELL_PROMPT,
    delayMs: 150,
  },
  {
    pattern: new RegExp(`cp /mnt/\\S+ /var/tmp${NL}$`),
    response: JUNOS_SHELL_PROMPT,
    delayMs: 300,
  },
  {
    pattern: new RegExp(`umount /mnt${NL}$`),
    response: JUNOS_SHELL_PROMPT,
    delayMs: 100,
  },
  {
    pattern: new RegExp(`ls -l /var/tmp${NL}$`),
    response: JUNOS_LS_VAR_TMP,
    delayMs: 120,
  },
  // First exit: leave root shell back to CLI
  {
    pattern: new RegExp(`exit${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 100,
    once: true,
  },
  // Software install & reboot sequence
  {
    pattern: new RegExp(`request system software add \\S+ no-copy reboot${NL}$`),
    response: JUNOS_UPGRADE_CHUNKS,
    delayMs: [200, 450, 450, 700],
  },
  // Second exit: leave CLI in Logout
  {
    pattern: new RegExp(`exit${NL}$`),
    response: `\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 80,
    once: true,
  },
  // Third exit: leave shell in Logout
  {
    pattern: new RegExp(`exit${NL}$`),
    response: '\r\nlogout\r\n\r\nex2200-syd01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
  },
];

const juniperUpgradeMountFail: MockRule[] = [
  ...juniperUpgradeSuccess.filter(
    (r) => !r.pattern.source.includes('mount_msdosfs'),
  ),
  {
    pattern: new RegExp(`mount_msdosfs /dev/da1s1 /mnt${NL}$`),
    response: `mount_msdosfs: /dev/da1s1: No such file or directory\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 150,
  },
];

// ---------------------------------------------------------------------------
// Juniper Config Gateway (juniper-config-gateway)
// ---------------------------------------------------------------------------

function junosShowVlan(
  address: string,
  description: string | null,
  hostname = 'ex2200-syd01',
): string {
  const lines = [
    'Physical interface: vlan, Enabled, Physical link is Up',
    '  Interface index: 128, SNMP ifIndex: 502',
    '  Type: VLAN, Link-level type: VLAN, MTU: Unlimited, Speed: 1000mbps',
    '  Device flags   : Present Running',
    '  Interface flags: SNMP-Traps',
    '  Link type      : Full-Duplex',
    '  Current address: 84:b5:9c:42:1a:01, Hardware address: 84:b5:9c:42:1a:01',
    '  Input packets : 14829, Output packets: 13904',
    '',
    '  Logical interface vlan.0 (Index 68) (SNMP ifIndex 503)',
    '    Flags: Up SNMP-Traps 0x4000 Encapsulation: ENET2',
  ];
  if (description) {
    lines.push(`    Description: ${description}`);
  }
  lines.push(
    '    Bandwidth: 1Gbps',
    '    Input packets : 14829',
    '    Output packets: 13904',
    '    Protocol inet, MTU: 1500',
    '      Flags: Sendbcast-pkt-to-re',
    `      Addresses, Flags: Is-Preferred Is-Primary`,
    `        Destination: ${address.replace(/\.\d+\//, '.0/')}, Local: ${address.split('/')[0]}, Broadcast: ${address.replace(/\.\d+\/\d+/, '.255')}`,
    '',
    `{master:0}\r\nroot@${hostname}> `,
  );
  return lines.join('\r\n');
}

const JUNOS_GATEWAY_COMPARE = [
  '[edit interfaces]',
  '-   vlan {',
  '-       unit 0 {',
  '-           family inet {',
  '-               address 10.0.0.50/24;',
  '-           }',
  '-       }',
  '-   }',
  '+   vlan {',
  '+       description to-gateway;',
  '+       unit 0 {',
  '+           family inet {',
  '+               address 192.168.0.2/24;',
  '+           }',
  '+       }',
  '+   }',
  '[edit routing-options static]',
  '-    route 0.0.0.0/0 next-hop 10.0.0.1;',
  '+    route 0.0.0.0/0 next-hop 192.168.0.1;',
  '',
  JUNOS_EDIT_PROMPT,
].join('\r\n');

const juniperConfigGatewaySuccess: MockRule[] = [
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nex2200-syd01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
    once: true,
  },
  {
    pattern: new RegExp(`^${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 80,
  },
  {
    pattern: new RegExp(`root${NL}$`),
    response: 'Password:',
    delayMs: 100,
  },
  {
    pattern: new RegExp(`juniper123${NL}$`),
    response: `\r\n--- JUNOS 12.3R12-S15 built 2020-01-22 10:15:34 UTC\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`cli${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 100,
  },
  {
    pattern: new RegExp(`set cli screen-length 0${NL}$`),
    response: `Screen length set to 0\r\n\r\n${JUNOS_PROMPT}`,
    delayMs: 80,
  },
  {
    pattern: new RegExp(`set cli screen-width 0${NL}$`),
    response: `Screen width set to 0\r\n\r\n${JUNOS_PROMPT}`,
    delayMs: 80,
  },
  // ShowPortBefore
  {
    pattern: new RegExp(`show interface \\S+${NL}$`),
    response: junosShowVlan('10.0.0.50/24', null),
    delayMs: 140,
    once: true,
  },
  // ShowPortAfter
  {
    pattern: new RegExp(`show interface \\S+${NL}$`),
    response: junosShowVlan('192.168.0.2/24', 'to-gateway'),
    delayMs: 140,
  },
  {
    pattern: new RegExp(`configure${NL}$`),
    response: `Entering configuration mode\r\n\r\n${JUNOS_EDIT_PROMPT}`,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`(?:delete|set) (?:interfaces|routing-options)[^\\r\\n]+${NL}$`),
    response: `\r\n${JUNOS_EDIT_PROMPT}`,
    delayMs: 80,
  },
  {
    pattern: new RegExp(`show \\| compare${NL}$`),
    response: JUNOS_GATEWAY_COMPARE,
    delayMs: 140,
  },
  {
    pattern: new RegExp(`commit and-quit${NL}$`),
    response: [
      'configuration check succeeds\r\n',
      `commit complete\r\nExiting configuration mode\r\n\r\n${JUNOS_PROMPT}`,
    ],
    delayMs: [200, 350],
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: `\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 80,
    once: true,
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: '\r\nlogout\r\n\r\nex2200-syd01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
  },
];

// ---------------------------------------------------------------------------
// Juniper Config Interface (juniper-config-interface)
// ---------------------------------------------------------------------------

function junosShowGeInterface(description: string | null): string {
  const lines = [
    'Physical interface: ge-0/0/3, Enabled, Physical link is Up',
    '  Interface index: 132, SNMP ifIndex: 516',
  ];
  if (description) {
    lines.push(`  Description: ${description}`);
  }
  lines.push(
    '  Link-level type: Ethernet, MTU: 1514, Speed: 1000mbps, Duplex: Full-Duplex',
    '  BPDU Error: None, MAC-REWRITE Error: None, Loopback: Disabled, Source filtering: Disabled',
    '  Flow control: Enabled, Auto-negotiation: Enabled, Remote fault: Online',
    '  Device flags   : Present Running',
    '  Interface flags: SNMP-Traps Internal: 0x0',
    '  Link flags     : None',
    '  CoS queues     : 8 supported, 8 maximum usable queues',
    '  Current address: 84:b5:9c:42:1a:06, Hardware address: 84:b5:9c:42:1a:06',
    '  Last flapped   : 2026-12-18 04:12:09 UTC (4d 20:31 ago)',
    '  Input rate     : 1248 bps (2 pps)',
    '  Output rate    : 896 bps (1 pps)',
    '  Active alarms  : None',
    '  Active defects : None',
    '',
    JUNOS_PROMPT,
  );
  return lines.join('\r\n');
}

const JUNOS_IFACE_COMPARE = [
  '[edit interfaces ge-0/0/3]',
  '-   description "Unused access port";',
  '+   description "A port to nowhere";',
  '',
  JUNOS_EDIT_PROMPT,
].join('\r\n');

const juniperConfigInterfaceSuccess: MockRule[] = [
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nex2200-syd01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
    once: true,
  },
  {
    pattern: new RegExp(`^${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 80,
  },
  {
    pattern: new RegExp(`root${NL}$`),
    response: 'Password:',
    delayMs: 100,
  },
  {
    pattern: new RegExp(`juniper123${NL}$`),
    response: `\r\n--- JUNOS 12.3R12-S15 built 2020-01-22 10:15:34 UTC\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`cli${NL}$`),
    response: `\r\n${JUNOS_PROMPT}`,
    delayMs: 100,
  },
  {
    pattern: new RegExp(`set cli screen-length 0${NL}$`),
    response: `Screen length set to 0\r\n\r\n${JUNOS_PROMPT}`,
    delayMs: 80,
  },
  {
    pattern: new RegExp(`set cli screen-width 0${NL}$`),
    response: `Screen width set to 0\r\n\r\n${JUNOS_PROMPT}`,
    delayMs: 80,
  },
  // ShowPortBefore
  {
    pattern: new RegExp(`show interface \\S+${NL}$`),
    response: junosShowGeInterface('Unused access port'),
    delayMs: 140,
    once: true,
  },
  // ShowPortAfter
  {
    pattern: new RegExp(`show interface \\S+${NL}$`),
    response: junosShowGeInterface('A port to nowhere'),
    delayMs: 140,
  },
  {
    pattern: new RegExp(`configure${NL}$`),
    response: `Entering configuration mode\r\n\r\n${JUNOS_EDIT_PROMPT}`,
    delayMs: 120,
  },
  {
    pattern: new RegExp(`(?:delete|set) interfaces [^\\r\\n]+${NL}$`),
    response: `\r\n${JUNOS_EDIT_PROMPT}`,
    delayMs: 80,
  },
  {
    pattern: new RegExp(`show \\| compare${NL}$`),
    response: JUNOS_IFACE_COMPARE,
    delayMs: 140,
  },
  {
    pattern: new RegExp(`commit and-quit${NL}$`),
    response: [
      'configuration check succeeds\r\n',
      `commit complete\r\nExiting configuration mode\r\n\r\n${JUNOS_PROMPT}`,
    ],
    delayMs: [200, 350],
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: `\r\n${JUNOS_SHELL_PROMPT}`,
    delayMs: 80,
    once: true,
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: '\r\nlogout\r\n\r\nex2200-syd01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
  },
];

// ---------------------------------------------------------------------------
// Juniper Factory-Default Initial Config (juniper-initial)
// ---------------------------------------------------------------------------

const JUNOS_INIT_PROMPT = '{master:0}\r\nroot> ';
const JUNOS_INIT_EDIT = '{master:0}[edit]\r\nroot# ';
const JUNOS_FINAL_PROMPT = '{master:0}\r\nroot@sw01.zzz01> ';
const JUNOS_FINAL_SHELL = 'root@sw01.zzz01% ';

const JUNOS_INITIAL_COMPARE = [
  '[edit system]',
  '+  host-name sw01.zzz01;',
  '+  root-authentication {',
  '+      encrypted-password "$6$x9K2mP$..."; ## SECRET-DATA',
  '+  }',
  '[edit chassis]',
  '-  auto-image-upgrade;',
  '+  alarm {',
  '+      management-ethernet {',
  '+          link-down ignore;',
  '+      }',
  '+  }',
  '[edit interfaces vlan unit 0 family inet]',
  '-      dhcp;',
  '+      address 192.168.0.2/24;',
  '[edit]',
  '+  routing-options {',
  '+      static {',
  '+          route 0.0.0.0/0 next-hop 192.168.0.1;',
  '+      }',
  '+  }',
  '[edit protocols]',
  '+  lldp {',
  '+      interface all;',
  '+  }',
  '[edit vlans default]',
  '+  l3-interface vlan.0;',
  '',
  JUNOS_INIT_EDIT,
].join('\r\n');

const juniperInitialSuccess: MockRule[] = [
  {
    pattern: new RegExp(`^${NL}$`),
    response: '\r\nAmnesiac (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
    once: true,
  },
  {
    pattern: new RegExp(`^${NL}$`),
    response: `\r\n${JUNOS_FINAL_PROMPT}`,
    delayMs: 80,
  },
  {
    pattern: new RegExp(`root${NL}$`),
    response: 'Password:',
    delayMs: 100,
  },
  // Login password
  {
    pattern: new RegExp(`juniper123${NL}$`),
    response:
      '\r\n--- JUNOS 12.3R12-S15 built 2020-01-22 10:15:34 UTC\r\nroot@% ',
    delayMs: 120,
    once: true,
  },
  // First root-authentication password prompt
  {
    pattern: new RegExp(`juniper123${NL}$`),
    response: '\r\nRetype new password:',
    delayMs: 100,
    once: true,
  },
  // Retype root-authentication password prompt
  {
    pattern: new RegExp(`juniper123${NL}$`),
    response: `\r\n\r\n${JUNOS_INIT_EDIT}`,
    delayMs: 100,
  },
  {
    pattern: new RegExp(`cli${NL}$`),
    response: `\r\n${JUNOS_INIT_PROMPT}`,
    delayMs: 100,
  },
  {
    pattern: new RegExp(`set cli screen-length 0${NL}$`),
    response: `Screen length set to 0\r\n\r\n${JUNOS_INIT_PROMPT}`,
    delayMs: 80,
  },
  {
    pattern: new RegExp(`set cli screen-width 0${NL}$`),
    response: `Screen width set to 0\r\n\r\n${JUNOS_INIT_PROMPT}`,
    delayMs: 80,
  },
  // ShowPortBefore (unconfigured DHCP)
  {
    pattern: new RegExp(`show interface \\S+${NL}$`),
    response: [
      'Physical interface: vlan, Enabled, Physical link is Up',
      '  Interface index: 128, SNMP ifIndex: 502',
      '  Type: VLAN, Link-level type: VLAN, MTU: Unlimited, Speed: 1000mbps',
      '  Logical interface vlan.0 (Index 68) (SNMP ifIndex 503)',
      '    Flags: Up SNMP-Traps 0x4000 Encapsulation: ENET2',
      '    Protocol inet, MTU: 1500',
      '      Flags: Is-Primary',
      '',
      JUNOS_INIT_PROMPT,
    ].join('\r\n'),
    delayMs: 140,
    once: true,
  },
  // ShowPortAfter (configured static IP + new hostname)
  {
    pattern: new RegExp(`show interface \\S+${NL}$`),
    response: junosShowVlan('192.168.0.2/24', null, 'sw01.zzz01'),
    delayMs: 140,
  },
  {
    pattern: new RegExp(`configure${NL}$`),
    response: `Entering configuration mode\r\n\r\n${JUNOS_INIT_EDIT}`,
    delayMs: 120,
  },
  {
    pattern: new RegExp(
      `set system root-authentication plain-text-password${NL}$`,
    ),
    response: 'New password:',
    delayMs: 100,
  },
  {
    pattern: new RegExp(
      `(?:set|delete) (?:system|chassis|interfaces|vlans|protocols|routing-options)[^\\r\\n]+${NL}$`,
    ),
    response: `\r\n${JUNOS_INIT_EDIT}`,
    delayMs: 70,
  },
  {
    pattern: new RegExp(`show \\| compare${NL}$`),
    response: JUNOS_INITIAL_COMPARE,
    delayMs: 140,
  },
  {
    pattern: new RegExp(`commit and-quit${NL}$`),
    response: [
      'configuration check succeeds\r\n',
      `commit complete\r\nExiting configuration mode\r\n\r\n${JUNOS_FINAL_PROMPT}`,
    ],
    delayMs: [200, 350],
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: `\r\n${JUNOS_FINAL_SHELL}`,
    delayMs: 80,
    once: true,
  },
  {
    pattern: new RegExp(`exit${NL}$`),
    response: '\r\nlogout\r\n\r\nsw01.zzz01 (ttyu0)\r\n\r\nlogin: ',
    delayMs: 100,
  },
];

// ---------------------------------------------------------------------------
// Simple Echo Loop (simple-echo-loop)
// ---------------------------------------------------------------------------

const simpleEchoAuto: MockRule[] = [
  {
    pattern: /Echo Machine Active\./,
    response: 'Hello from Chasm mock terminal!\n',
    delayMs: 250,
    once: true,
  },
  {
    pattern: /Echo: Hello from Chasm mock terminal!/,
    response: 'Testing multi-turn echo loop...\n',
    delayMs: 300,
    once: true,
  },
  {
    pattern: /Echo: Testing multi-turn echo loop\.\.\./,
    response: 'exit\n',
    delayMs: 300,
    once: true,
  },
];

// ---------------------------------------------------------------------------
// Registry keyed by Machine.name
// ---------------------------------------------------------------------------

export const MACHINE_MOCK_SCENARIOS: Readonly<Record<string, MockScenario[]>> =
  {
    'arista-fetch-version': [
      {id: 'arista-success', label: 'Arista EOS Success', rules: aristaSuccess},
      {
        id: 'arista-no-gw',
        label: 'Arista EOS No Gateway',
        rules: aristaNoGateway,
      },
      {
        id: 'arista-auth-fail',
        label: 'Arista EOS Auth Fail',
        rules: aristaAuthFail,
      },
    ],
    'cisco-fetch-version': [
      {id: 'cisco-success', label: 'Cisco IOS Success', rules: ciscoSuccess},
      {
        id: 'cisco-auth-fail',
        label: 'Cisco IOS Auth Fail',
        rules: ciscoAuthFail,
      },
    ],
    'juniper-fetch-version': [
      {
        id: 'juniper-ver-success',
        label: 'Junos EX2200 Success',
        rules: juniperVersionSuccess,
      },
      {
        id: 'juniper-ver-no-gw',
        label: 'Junos No Gateway',
        rules: juniperVersionNoGateway,
      },
      {
        id: 'juniper-ver-auth-fail',
        label: 'Junos Auth Fail',
        rules: junosAuthFail(),
      },
    ],
    'juniper-upgrade': [
      {
        id: 'juniper-upg-success',
        label: 'Junos USB Upgrade Success',
        rules: juniperUpgradeSuccess,
      },
      {
        id: 'juniper-upg-mount-fail',
        label: 'Junos USB Mount Fail',
        rules: juniperUpgradeMountFail,
      },
      {
        id: 'juniper-upg-auth-fail',
        label: 'Junos Auth Fail',
        rules: junosAuthFail(),
      },
    ],
    'juniper-config-gateway': [
      {
        id: 'juniper-gw-success',
        label: 'Junos Config Gateway Success',
        rules: juniperConfigGatewaySuccess,
      },
      {
        id: 'juniper-gw-auth-fail',
        label: 'Junos Auth Fail',
        rules: junosAuthFail(),
      },
    ],
    'juniper-config-interface': [
      {
        id: 'juniper-if-success',
        label: 'Junos Config Interface Success',
        rules: juniperConfigInterfaceSuccess,
      },
      {
        id: 'juniper-if-auth-fail',
        label: 'Junos Auth Fail',
        rules: junosAuthFail(),
      },
    ],
    'juniper-initial': [
      {
        id: 'juniper-init-success',
        label: 'Junos Initial Setup Success',
        rules: juniperInitialSuccess,
      },
      {
        id: 'juniper-init-auth-fail',
        label: 'Junos Auth Fail',
        rules: junosAuthFail('Amnesiac'),
      },
    ],
    'simple-echo-loop': [
      {
        id: 'echo-auto',
        label: 'Auto Echo Conversation',
        rules: simpleEchoAuto,
      },
      {
        id: 'echo-manual',
        label: 'Manual Input Only',
        rules: [],
      },
    ],
  };

/** Returns mock scenarios for a machine name, with a manual fallback for custom machines. */
export function getMockScenariosForMachine(machineName: string): MockScenario[] {
  return (
    MACHINE_MOCK_SCENARIOS[machineName] ?? [
      {id: 'manual', label: 'Manual Input Only', rules: []},
    ]
  );
}
