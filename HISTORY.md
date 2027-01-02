Changelog
=========


(unreleased)
------------

Added
~~~~~
- Internal panel: people share this device's connection, on its network or from the internet, each with a password, a traffic count and one link
  (Hysteria2, VLESS encryption, Shadowsocks, IKEv2, SOCKS). The LAN sharing port no longer answers a public address. The links are the same in
  every mode: the settings carry their keys (`panel.keys`, from `PanelUsers`). `PanelStatus` tells when the port of the share pages is taken, and a
  free one. `PanelMergeTraffic` has the app's core count the traffic of every mode together. The Windows firewall lets the local network in, and everyone only to what is for the internet.
- `HiddifyCli export <config>` writes the proxies of a profile (share links, sing-box, Clash or Xray) as share links, and `--xray` as an Xray config
  (`config.ExportLinks` and `config.ExportXray`). Each link is read again and compared first: what a link has no place for is told, and a proxy
  that its link would not connect to has none. Encrypted profiles are refused. The app asks for them with the new RPC `ExportLinks`; its stubs
  have to be generated again.
- `http` outbounds of Xray configs are read.
- The `downloadSettings.xhttpSettings` of an XHTTP link or Xray config are read in full; only the path, host and headers were.
- Hysteria2 with the obfuscation `webrtc`, which looks like a browser's video call: from links (`obfs=webrtc&obfs-password=`), Clash configs and
  sing-box JSON, for servers of mihomo, Aetheria and Hiddify (hiddify-sing-box/docs/hiddify/features/protocols/hysteria2-webrtc.en.md).
- Xray-core 26.12.31. The new finalmask `tsudoku` hides the traffic of Hysteria2 and other protocols; a server needs the same mask, Xray's or
  Hiddify's. `sudoku`, which Xray took out, still works with older servers. XDRIVE can keep its data in a database (MySQL, PostgreSQL, Redis), and
  reads the new form of its S3 settings next to the old one.
- With a Firefox or Safari fingerprint XHTTP looks like that browser inside the TLS too, as in Xray 26.12.31. It looked like Chrome.
- The finalmask `decoy222` is that of patterniha's Xray-core 26.12.30: it measures the distance to a server better, `embed` looks for a TTL that
  works and tries again, and a connection that the filter stopped is closed after some seconds, so that the app can open a new one.
- `spoof-method` can be `embed`: the SNI spoof's fake ClientHello is inside the real one, so it needs no root and works on every
  system, iOS too. It is the finalmask `decoy222` with `embed` (hiddify-app #3212).
- Xray configs with GFW-knocker's `tlsSettings.sniSpoof` (methods `ghost` and `decoy`) or `sockopt.tcpReset` are read: they become the
  finalmasks `ghost`, `decoy222` and `tcp-reset`, which a link can have in `fm=` too. `tcp-reset` works on Linux and Android only and is slow
  to open (hiddify-sing-box/docs/hiddify/features/transports/finalmask.en.md) (#316).
- The finalmask `noise` of GFW-knocker's Xray configs is read in full: `gen` (`stun`, `sip`, `rtp`, `srtp`, `quicinit`, `quic`, `quicv1`) makes the start of
  a UDP flow look like a call or QUIC, and `count` sends several packets. `wireguard://` links take every `wnoise` of it, and `masque://` links too.
  A `sniSpoof` method that is not known is told in the proxy's details; the proxy used its real server name and nothing told it (#317).
- WireGuard `port_rotation` (`wrotation` in GFW-knocker's Xray-core and in links): after that many packets the tunnel goes on from a new local
  port, for filters that cut long UDP flows (hiddify-sing-box/docs/hiddify/features/protocols/wireguard-hiddify.en.md) (#317).
- MASQUE over HTTP/2 can send the ClientHello of a browser (`fp=` of a `masque://` link), and hides its server name with the finalmask `ghost` or
  `decoy222` (#317).
- A `masque-server` endpoint takes the clients made for WARP, known by their key: `private_key` and `users[].public_key`
  (hiddify-sing-box/docs/hiddify/features/protocols/warp-masque.en.md) (#317).
- The finalmask `tcp-reset` works on Windows, when Npcap is installed (#317).
- The finalmask `fakehost2` for servers over plain HTTP (WebSocket, HTTPUpgrade or XHTTP without TLS): a filter reads an allowed `Host`. Xray
  configs that dial through a freedom outbound with GFW-knocker's `"packets": "fakehost2"` are read; the setting was dropped
  (hiddify-sing-box/docs/hiddify/features/transports/finalmask.en.md) (#318).
- The finalmask `udphop` has the mode `packetLocal` of GFW-knocker's Xray-core, with `packets`, `packetsReceived` and `resendAfter`: a new local port every
  few packets, for filters that cut a UDP flow. Hysteria2, XHTTP over HTTP/3 and WireGuard work with it on a usual server. A config or link with it
  gave an error (hiddify-sing-box/docs/hiddify/features/transports/finalmask.en.md) (#319).
- WARP over MASQUE with HTTP/2 connects again at once when it meets a server of Cloudflare that refuses the TLS handshake (#318).
- WireGuard and MASQUE outbounds of an Xray JSON config are read. They were left out (#317).
- `HiddifyCli srun` applies a changed config on `SIGHUP` without a restart where it can. A change of only the users of an inbound
  or an OpenVPN server, or of the peers of a WireGuard or AmneziaWG server, cuts nobody else: a removed user is disconnected, a new
  one can connect, and the others keep their connections. What cannot be changed that way restarts as before
  (hiddify-sing-box/docs/hiddify/features/live-users.en.md).
- `HiddifyCli srun --state-file FILE` writes how often the service started, applied a config without a restart, and refused one, and
  why, so the program that sends `SIGHUP` knows what it did.
- The users of an SSTP, IKEv2 or MASQUE server change that way too: the tunnel of a removed user ends, also in the middle of a download, and the others
  keep theirs, with their addresses.
- `HiddifyCli scheck -c FILE` checks a config of `srun` without running it.
- `fragment-packets` can be `sni`: the TLS ClientHello goes out in small pieces up to the end of the server name and the rest in
  one write, with pauses of at most `fragment-max-delay` milliseconds together (150 when unset). A proxy can have it for itself
  with the finalmask `sni-fragment` (#304).
- `keep-top-ports`: only the profile's proxies whose server is on one of these ports run. One with no single port (WARP,
  port hopping) stays only when `keep-top-protocols` names its protocol. The hop's `profile.filter` has it too.
- A domain rule with a proxy filter can set `proxy_dns` to an IP-based resolver such as `https://192.0.2.1:7443/dns-query`.
  Only that resolver answers the rule's names for the apps, through the filtered proxy. An unavailable filter blocks the
  rule and refuses its DNS queries. A rule with any other condition, or fake DNS, makes it an error at start (#303).
- Set `strict-proxy-filter` to block traffic when a nonempty proxy filter is invalid, matches no proxy or cannot
  apply under the extra security chain. Matching DNS rules return REFUSED. By default these rules still use the main proxy (#303).
- `openconnect://` links take `secret` (the camouflage secret of an ocserv) and `bmtu` (the MTU of the network under the tunnel); the
  endpoint has `camouflage_secret` (hiddify-app #3175).
- `keep-top-max`: with `keep-top` -2 (the working proxies), no more than this many run: the first that answer, and the test
  stops there. The hop's `profile.filter` has it too (hiddify-app #3169).
- The extra security and unblocker hop has a filter of its own for the profile it takes its proxies from:
  `profile.filter`, with the keys of a profile's filter (`keep-top`, `keep-top-max-ping`, `keep-tags`, `keep-names`, ...).
  The main profile's filter and keep top no longer touch the hop's proxies when it is sent (hiddify-app #3166).
- `OutboundInfo.transfer_check` tells what the automatic transfer check last found of a proxy, how long its transfers
  took and when it ran (hiddify-app #3157).
- The proxies that worked in a profile are remembered while another one is used, and tested first when it is used
  again, also those whose last test failed (hiddify-app #3149).
- Links with patterniha's `dialMode=Decoy222.<mode>` are read: a decoy ClientHello that names an allowed site goes first and is
  lost before the server (hiddify-sing-box/docs/hiddify/features/transports/finalmask.en.md). On iOS and macOS the decoy is
  inside the ClientHello.
- `Parse` tells the name of every link left out too (`SkippedLink.name`), not only its number and reason.
- `TagInProfile` tells the tag a running proxy has in its profile as saved, which an update may have renamed
  (hiddify-app #3154).
- `keep-top-same-country` (off by default): keep top keeps only the proxies whose server is in the country of
  their exit, and the automatic modes choose among those (hiddify-app #3092).
- `mend` on a proxy and on its server repairs what the line loses, over UDP and TCP. Off unless it is set
  (hiddify-sing-box/docs/hiddify/features/transports/mend.en.md).
- `aether://` links take `ifpm`, `ifp`, `ifps` and `ifpd`, as `warp://` ones do: the noise of the WireGuard hop
  that the network sees (hiddify-app #3069).
- `disable-connection-id` for a WARP over MASQUE hop: WARP sends a QUIC connection ID now, as Cloudflare's
  own client does, and this turns it off.
- `remote-dns-only` (off by default): only the user's remote DNS server answers the names of what goes
  through the proxy, with no fallback server (hiddify-app #3058).
- `default-outbound`: `block` refuses the traffic no routing rule matches, so only what the rules send to
  the proxy or direct connects (hiddify-app #3079).
- `openconnect://` links (Cisco AnyConnect, ocserv, GlobalProtect, Fortinet, F5, Pulse, Juniper), and an OpenConnect server
  tells why it cannot sign in: a wrong or missing password, a group or a one-time code, an untrusted certificate (hiddify-app #3102).
- A VPN server that asks for a one-time code, a group or another choice during the login (OpenConnect, OpenVPN) shows its
  form to the app (`OutboundInfo.auth_challenge`), which answers with `AnswerAuthChallenge` (hiddify-app #3119).
- A VPN server with single sign-on (AnyConnect, GlobalProtect, Fortinet, F5) gives the app the page to sign in on
  (`AuthChallenge.browser`); `SignInProxy` is the way out for that page while the VPN waits for it (hiddify-app #3132).
- `zedsecure://` links of an IKEv2 server are imported (user name and password, pre-shared key, or a
  certificate that is in the link), and `ssh://user,password,@host:port` ones (hiddify-core #256).
- The service check asks Amazon Web Services too: whether aws.amazon.com and the console's sign-in page open
  through the proxy; only one of them is partly (#282).
- The service check asks LinkedIn too: whether www.linkedin.com opens through the proxy or turns its address away (#300).
- `SetConnectionListener` in the native API: the packet tunnel hears the running connection's state, ping and
  proxy as they change, so the iOS widget follows them with the app closed (hiddify-app #3110).
- The full proxies list names the members each group uses now (`OutboundGroup.in_use`), so the app marks the servers in use
  behind the automatic modes (hiddify-app #3150).

Fixed
~~~~~
- A Tor outbound was refused in every config, also in that of a server's own owner. `srun --allow-programs` and `scheck --allow-programs` let a config that you wrote
  yourself run `tor`, and the reason of the refusal says so. Without it, and in the apps, a config still runs no program.
- After a reload (`SIGHUP`) that replaced an SSTP or IKEv2 server nobody got into it any more, and `srun` said that all went well. The old one closes its port
  first now. A server that does not start makes `srun` restart and say why, and what cannot be created from its options is in the state file.
- With the first test URL blocked, a proxy that works could be shown as failed: it got the result of the blocked one.
- An upload over Hysteria2 or another QUIC protocol could take up to four times the memory it had use for, on iOS and routers, after a short stall.
- Closing a QUIC connection that goes through another proxy could hang, and a multiplexed connection that ended at once could end the core.
- Behind Hiddify Gate, connections of the device itself could be counted as those of a client.
- A subscription whose server the device's DNS does not find, or answers with the address of a filter's page (10.10.34.x), is looked up with an encrypted DNS (the user's direct DNS when it is an `https://` one
  with an IP, Cloudflare, Google, AliDNS) before the update fails with DNS_NOT_FOUND. Not with the direct DNS `local`, nor for names of the local
  network (hiddify-app #3226).
- The debug log had the settings with the passwords in them each time the core was set up. It never has them now, and `data/current-config.json` can be read
  by its user alone.
- An error with bytes that are no UTF-8 no longer ends the list of the proxies or the log in the app.
- More proxies have a share link: with a WebSocket path that has no slash, other letters or an ordered query, and HTTP with several hosts. Options that are
  the usual ones are no longer told as lost.
- `github.com/pkg/sftp` 1.13.13: a client of Tailscale's SSH server could end the core (GO-2026-7077).
- Kaspersky took the Linux and Android builds for a backdoor (`HEUR:Backdoor.Linux.Supershell.gen`), for Xray's own WebSocket code. Our fork of Xray has
  `gorilla/websocket` again.
- Windows: AhnLab took `HiddifyCore.exe` of the portable zip for a trojan; it is built with a wide entry point, as the other launchers. Installed outside
  Program Files, the VPN service's files are put in place by Setup, and no longer by `HiddifyAdmin.exe` copying itself (hiddify-app #3221).
- The list of the proxies takes a fraction of the memory: 2,000 proxies took 4 MB each second while they were tested, now 1 MB. iOS ends
  the VPN when the servers of a long profile are opened; with 2,255 of them that now takes longer, but still happens. The full list (`OutboundsInfo`) had every proxy three times; now one that a
  selector has is only in that one. The automatic groups still tell their selected proxy, `selected` and `in_use` (hiddify-app #3198).
- A sleeping phone is no longer woken by the server of a QUIC proxy whose last connection is closed, before the sleep or during it (hiddify-app #3198, #3176).
- No share link is given for a proxy that would take any server without its certificate pin, lose its login, or reach its handshake helper another way. An
  `http` outbound of an Xray config inside REALITY or a transport is left out, as it was before; its login would have gone out in the clear.
- Windows, proxy mode: when Windows shuts down or the user signs out, the core stops the connection and restores the system proxy. Windows ended it
  without a word, and the next start could tell of a crash.
- Hysteria2 with the obfuscation `webrtc` takes about half the processor time and is two to four times as fast. Masks over UDP no longer lose packets in
  fast downloads for lack of a large socket buffer.
- A Hysteria2 server gets UDP packets of all sizes from Xray clients of v26.3.27 to v26.7.28. Large ones were lost. Behind a mask, such as `salamander`,
  the client gets them from such servers too.
- Hysteria2: a UDP packet above 4,096 bytes, the most that Hysteria2 carries, is lost alone. It ended the UDP session of the application.
- MASQUE outbounds of XTLS's own Xray-core (v26.12.31) in an Xray JSON config are read, with a user and a password, with a key, and to WARP. Only
  GFW-knocker's form was.
- VMess without TLS downloads about 60 % faster from an Xray server, close to Xray's own client.
- A `socks` proxy whose server is Xray 26.12 carries UDP to private addresses, such as the DNS server of the network behind it.
- WireGuard with a `listen_port` that another program has on IPv4 or IPv6 tells it in the log and tries again. It listened on the other one alone,
  and peers reached the wrong program.
- A server with the obfuscation `webrtc` (Hysteria2, or the finalmask) sends a client that connects again from the same port what it can read. After
  80 MB to the connection before, it could not.
- MASQUE to a server that is not Cloudflare's (a `masque://` link or an Xray config) connects to that server over HTTP/2 too, and
  over IPv6 when it has only such an address. HTTP/2 went to Cloudflare's address and never connected. The WARP scanner is off for it (#317).
- A finalmask `ghost`, `decoy222` or `tcp-reset` that can not be used, such as a strict `tcp-reset` outside Linux and Android, is
  left out alone and named in `field_errors`. It took the other masks of the `fm` along, and the proxy connected with the real
  server name that a `ghost` hides (#316).
- Android: "Memory limit" holds the VPN also after the app opened when the tile or always-on had started it, and a large
  footprint is logged once a minute (hiddify-app #3214).
- A Go memory limit of 128 MB or more no longer shrinks the windows of yamux, smux and h2mux (hiddify-app #3214).
- A link with an optional field that can not be read (`fm`, `dialMode`, `quicParams`) is no longer left out of the profile: its
  server runs without the field. `OutboundInfo.field_errors` names each such field, also the XHTTP `extra`, with the reason
  (hiddify-app #3201).
- A proxy that a subscription or an added profile lists again (the same name, options and hops) is read once. The same server
  under another name stays; `drop-duplicates` leaves it out. A profile saved before loses its repeats at its next update.
  An answer that only repeats its servers is no longer taken for having more of them, when the answers to different clients
  are compared (hiddify-app #3197).
- The lines of the core's log file (`data/box.log`) have their time, so a report can be read next to the app's own logs
  (hiddify-app #3198).
- iOS: a VPN that runs is not reported as crashed when an old run of the other mode (with or without mTLS) had ended.
- A start does not hang on a lazy WireGuard endpoint that is named by its peer and goes through a peer of another one.
- A database that fails while the last start request is saved does not end the core and its connection.
- A `warp` endpoint in mode `Auto`, in any case, keeps the port of its WireGuard peer and searches MASQUE's own ports.
- A WARP endpoint is not shown as ready after a restart before data came through its new tunnel.
- Nobody in a call can fill the memory with the parts of one unfinished message.
- A wrong setting of an inbound's `finalmask` fails the start, instead of closing the port at the first connection.
- A dial through `mend` that is cancelled as it connects leaves no connection open.
- Building profiles at the same time could give one the other profile's extra security hop or crash the core when a connection test address had no usable DNS result.
- DNSTT works with VayDNS servers v0.4.0 for every record type, also the new `private`, `https`, `ptr` and numbers: with any but
  `txt`, every resolver failed its test. The client is VayDNS v0.4.0, whose tunnel connects again by itself.
- Hiddify Manager's XHTTP links connect when the panel's mux setting is on: they are for an Xray server (`core=xray`), which has
  no sing-box multiplex. `muxpad=True` in a link turns the padding on (hiddify-app #3100). Update the subscription, or add the link again.
- Canceling an HTTPS subscription download or a service check no longer races with the TLS handshake.
- The "highest speed" goal no longer stops videos on a weak line: its speed check leaves the line to the user between its downloads, and
  ends when the network changes or the device sleeps. It downloaded without a pause after every test, since 6.2.2.b4 twice as often (hiddify-app #3178).
- The automatic modes go back to the fastest server 30 seconds after a network change. They could stay on a slow one until the next
  test, 10 minutes by default (found with hiddify-app #3178).
- A sleeping phone no longer tests every server each time its network changes, which on a poor mobile line could keep its radio on. They
  are tested once after it wakes, also when none worked before it slept (found with hiddify-app #3176).
- An XHTTP link whose download server uses REALITY with the newer Xray name of the public key (`password` in place of
  `publicKey`) is imported. It was refused with "invalid public_key".
- With a subscription of thousands of proxies and a rule with a proxy filter, a start and a stop no longer hang for minutes,
  and the app no longer tells of a crash for it (hiddify-app #3163).
- The first connections of the automatic modes go through another server when the first one is down. They failed until the
  first test ended (hiddify-app #3145).
- `TagInProfile` finds the proxies of a chain hop too, after an update of the hop's profile (hiddify-app #3154).
- The saved test results no longer tell the names and addresses of the servers of deleted and encrypted profiles, and fewer
  are kept on iOS, where memory is short.
- A start does not wait until the disk has saved what was started, which took seconds on a slow disk and held a Stop back too.
- A profile shared with an opening password is read as the body of a subscription link too, bare or disguised: `Parse` opens it
  with the HWID or `password`, and answers `need_password` without them. It was refused as "not a link" (hiddify-app #3185).
- A profile shared with "Lock: All" and no opening password is read again when it was disguised, and as the body of a
  subscription link, bare or disguised. It was refused as "not a link" (hiddify-app #3155).
- The Unblocker no longer shows as not connected for up to 10 minutes after one lost ping, while the servers behind it answer
  through it: it is tested a second time before it counts as failed, and again once something is answered through it
  (hiddify-app #3152).
- After the internet was gone and came back, the automatic modes find a working server within seconds. When the one in use did not
  come back, nothing went through for up to 10 minutes, or until the user connected again (hiddify-app #3145).
- The automatic modes no longer start on a message of the subscription (the traffic and days left, as a proxy on port 1 or
  0.0.0.0): the first connections were lost to it. It stays in the list (hiddify-app #3145).
- A server that answers nothing is found, and a site goes through another one, also when the app gives up before 6 seconds
  (hiddify-app #3145).
- Soar connected with a good ping, and Telegram and most sites did not open, where the network passes only short DNS names:
  its confirmations of what had arrived left no room for data. It also finds the longest names that pass now, so it
  carries more, and new connections and the lookups of names no longer wait behind all others.
- A Soar profile that connected opened no site (hiddify-app #3136). Each lookup asked up to seven DNS servers half a second
  apart, most on ports a Soar server refuses, which filled the tunnel; now DoH is asked right after the user's own server, and the
  others only when these stay silent (DNSTT and MasterDNS too). And names resolve as soon as the tunnel is up: they waited half a
  minute when no app connected by address.
- One DNS over HTTPS query that ran out of time no longer interrupts the others on its connection.
- An encrypted text that needs no password no longer asks for one now and then.
- The core crashed, and the VPN with it, when an XHTTP connection was made while another one was dialled: an XHTTP
  server with ECH whose key came from the remote DNS server, or one XHTTP server behind another (hiddify-app #3123).
- The automatic modes no longer leave a server, or show it as lost, because five connections or sites failed through it: it
  is tested in the background with those sites, stays in use meanwhile, and is left only if that test fails.
- The automatic modes leave a server that loses a part of its connections and carries the others, 5 of the last 20. Its
  ping looked good and it stayed in use for minutes, while each connection it lost waited 4 seconds for another server
  (hiddify-app #3128).
- Failed connections no longer have a server pinged again and again: such tests are at least 30 seconds apart. And a server is
  shown as not responding only when its test has failed, not while a slow one still runs.
- Psiphon as the Unblocker searches for a new way when its tunnel is lost and does not come back within 30 seconds. It
  stayed dead until the Unblocker, or the connection, was turned off and on.
- One link whose settings cannot be stored, such as `hysteria2://` with an unknown `obfs`, no longer makes the whole
  subscription fail: it is left out, and `Parse` tells the number and reason of every link left out (#284).
- The reason a link is left out shows no value of the link but the kind that is not known.
- OpenConnect: a server the user trusts that changed its key says the new fingerprint, so the user can be asked again.
- An update of a profile no longer takes two proxies with one server for each other when they connect through different
  ones: the chosen one went through the wrong country.
- A link with very many parameters, or a Clash config with a thousand proxies through one group, no longer holds up the
  reading for minutes.
- Clash: a `dialer-proxy` may name a relay group, or one with `include-all` and a filter; names such as `lowest`, `balance` or
  `direct` no longer break the profile.
- The route test no longer says that UDP to a port other than 443 is stopped by Block QUIC.
- A Clash proxy of any type connects through its `dialer-proxy`: only WireGuard did, and the others connected straight
  to their server, which saw the user's address. A group there stands for its first proxy that can be used. A relay
  group goes through its proxies in their order, not turned around.
- A server of an Xray JSON connects through its `dialerProxy` or `proxySettings` proxy, which was dropped: it connected
  straight, and saw the user's address. One whose hop is not there is left out, and told.
- A Clash proxy that can not be read (an unknown type, a wrong value) no longer refuses the whole profile: it
  is left out, with what connects through it, and the app tells how many and why. The servers of an Xray JSON
  that can not be read, which were dropped silently, are told too (#287).
- `keep-top-protocols` with `keep-top-transports` or `keep-top-security`: a chosen protocol that has no
  transport or security of its own (Shadowsocks, Hysteria2, WireGuard, ...) is kept, not dropped
  (hiddify-app #3087).
- The system resolver, the last one of the direct DNS group, stays the last one after it answered, and its
  answers are asked for again after 5 minutes, not kept for the whole run. That is done in the background: on a
  network that blocks the public DNS servers the connections do not wait for it (hiddify-app #3128).
- `default-outbound` `block` no longer refuses the app's own downloads: what comes in by `app-proxy-port`
  goes to the proxy.
- The servers behind the Unblocker's WARP that failed while it was away are tested again as soon as it is back; they
  stayed failed until the next regular test (hiddify-app #3089).
- iOS: an update of a long subscription that brought nothing new no longer restarts the VPN.
- `tls-tricks.fragment-packets`: `1-1` to `1-5` fragment the first packets of a connection; only the TLS
  ClientHello was fragmented, whatever was chosen (hiddify-core #288).
- The TLS fragment and the mixed-case SNI also apply to VLESS, VMess, Trojan, AnyTLS and HTTP proxies with
  TLS right on TCP; they were left out of every proxy without a transport (hiddify-core #288).

Security
~~~~~~~~
- A profile or a config can not run a program on the device any more. It could name one, with its arguments, as the
  Tor program or as an OpenConnect wrapper, and the core started it: as root in the desktop's VPN service.
  Such a proxy, every Tor one (it runs the `tor` program of the system), is shown with the reason and carries
  nothing; the SSH server of a Tailscale endpoint is turned off.
- A profile chooses no folder of the device: the files its Tailscale network sends, Tailscale's state and Psiphon's data
  stay in the core's own folder. They could go to any, as root in the desktop's VPN service.
- A profile reads no file of the device: the fields that name one (`certificate_path`, `key_path`, `private_key_path`,
  ...) are left out, and the log says so. The certificate or the key goes in the config itself (`certificate`,
  `private_key`).
- `HiddifyCli grpcweb` (a tool for developers) listens on this machine alone by default, and refuses other websites
  open in the browser: it has no password, and gave its core and files to the whole network.

Changed
~~~~~~~
- BBR is used for everything that is sent, on systems that have it and in every QUIC protocol, unless a config says otherwise.
- The core runs on sing-box v1.15.0-beta.8 (was v1.15.0-beta.6). Traffic through WireGuard, OpenVPN and the other tunnels is faster on lines that are
  slow to answer or lose packets, Tailscale reaches its peers through relays and keeps its connections in more networks, WireGuard works where one of
  IPv4 and IPv6 is missing, and DNS rules know `ip_match_ptr`. NetBird, new in sing-box, is not in the builds.
- The core library is smaller with the same features: 102 MB instead of 135 MB on Android
  arm64, 38 MB instead of 47 MB compressed, and as fast as before (docs/small-core.md)
- The app key pair is new. Configs and links encrypted for the old public key do not
  open any more: providers encrypt them again, with the key of this version
  (`HiddifyCli config pubkey`).

Fixed
~~~~~
- Service check, Gemini, Antigravity and NotebookLM: an address Google takes for a country where the app
  is not offered is unknown, not available (hiddify-core #279).
- The FilterNet report is made by FilterNet 3.0.2: it finds the router on Windows and macOS too, asks it on more ports and
  with a ping before it calls the Wi-Fi weak, marks an unknown router as not measured without blaming the operator's access
  network, gives Hiddify's own setting names in its snippet, and has a logo.
- The FilterNet report no longer blames the user's Wi-Fi where it cannot find the router (Windows, macOS, phones).
- The FilterNet report is made by FilterNet 2.6.0: a dark and light page that fits a phone, a score for each layer
  (DNS, encrypted DNS, transport, DPI, CDN, speed), more tests of the operator's filtering, and no more report of
  blocked ports when only one did not answer (hiddify-core #292).
- AnyTLS without an ALPN in its profile connects to servers that insist on `h2`, `http/1.1` or `h3`; an ALPN that is set is
  used as it is, now from `anytls://` links too, and `h3` no longer costs the browser fingerprint (hiddify-core #285).
- The user's stop releases the kill switch's firewall also when no engine runs any more; the computer stayed offline.
- The kill switch's firewall stays when the app or the command line stops the service's engine to start it again.
- A reload (SIGHUP) that came while `srun` still started ended it. The start is given up for the new config now.
- WARP over WireGuard and AmneziaWG works on lines that cut each connection to it off after some 100 KB: the session moves
  between many of WARP's addresses.
- gRPC and KCP need half of the memory in fast transfers, KCP with xdns a third, and VLESS encryption over XHTTP 40 % less in uploads.
- REALITY has ML-DSA-65 keys, as Xray's; links carry them as `pqv`.
- WARP connects by itself in about 10 seconds on lines that cut its tunnels, and downloads there several times as fast.
- iOS: many fast uploads at once no longer break off, and KCP and XHTTP over HTTP/1.1 no longer use up the VPN's memory.
- iOS 15: Hysteria2, TUIC, Juicity and HTTP/3 connect.
- Smux and rmux: on a busy line a download no longer begins with a byte that nobody sent. Servers need the update too.
- After a cut of the network, Hysteria2, WireGuard and AmneziaWG are back within 5 to 22 seconds instead of 30 to 150.
- The first connections after a start wait for the tunnel instead of failing.
- DNS tunnels work on lines that filter DNS by flow or by name; `masterdns://` links take `name_encoding=base32` for the
  latter, and `smart_pool=0` turns the pool off for every DNS tunnel.
- On a network that blocks the public DNS servers, proxies given by name connect: the network's own DNS is asked when no
  other direct DNS server answers (hiddify-app #3081). Not yet on desktop Linux in VPN mode.
- Linux: the kill switch's firewall no longer blocks all apps while the TUN has auto_redirect, its default:
  it did not know what auto_redirect sends to its own port and marks for the TUN (hiddify-app #3076).
- Uploads through our own TrustTunnel, XHTTP, HTTP and h2mux servers are no longer held to about 140 Mbit/s at 60 ms.
- KCP and AmneziaWG need a third and an eighth of the memory in fast uploads.
- An AmneziaWG server accepts its peers' connections without a system interface.
- A connection that died without a word (smux, gRPC, TrustTunnel) is left after 15 to 30 seconds.
- WARP through Psiphon no longer uses a whole CPU core when a Psiphon tunnel ends.
- iOS: when the VPN was ended for its memory, the report says so with the last numbers, and the app offers it also when the VPN
  did not start again. A device that restarted while memory was short is no longer reported as out of memory.
- iOS tells how much memory the VPN may have; it is no longer a constant.
- iOS no longer ends the VPN at 50 MB with a list of about 1,500 servers, and the core collects its memory
  far less often there, which cost battery.
- iOS no longer ends the VPN when another profile is chosen while connected: the core restarts with it instead
  of keeping both in memory. So does a changed profile of a few hundred proxies or more.
- A core that was stopped no longer keeps its proxies in memory, and a start makes them once instead of twice.
- A core that was stopped does not stay in memory: about 30 MB after 20 starts and stops.
- An SSTP server is tested as soon as its tunnel is up; it was shown as failed although it worked.
- AmneziaWG with a system tunnel (`useIntegratedTun`) works on Linux.
- An `ssh://` link without a host key (`hk=`) works: its server was refused with "parse host key"
  (hiddify-core #256).
- WARP registers on Android 7.0 and older, which do not know the issuer of the certificate its API has now.
- The link and the cookies of a call are encrypted in a config protected field by field, and left out of
  diagnostics.
- The fixes of the projects the core builds on, up to December 2026: the list is in
  hiddify-sing-box/docs/hiddify/bugfix/v5.en.md.
- `remote-dns-only` with an extra security hop given by name, behind a WireGuard or OpenVPN proxy, connects:
  the hop waited for itself. Its own name is asked of the user's DNS server through the profile alone.
- A change of the DNS servers while connected takes effect at once: names looked up before kept the answers
  of the old server for up to a day, also after `remote-dns-only` was turned on.
- iOS and routers: with little memory, a download was closed after a short network outage, and downloads
  that nobody read could stop all others for good. A paused download through smux is closed only
  when it holds up another one.
- A connection to your own MASQUE server is no longer dropped when that server can not reach public DNS.
- macOS: uploads through XHTTP `packet-up` are no longer held at posts of 64 KB.
- A subscription with few proxies is there at once again when the panel does not answer one of the
  user agents: it was held for 10 seconds.
- Onion sites open through a Tor proxy: a SOCKS or HTTP proxy may take two minutes to reach a site, not 15 seconds.
- Over QUIC, an allowed site is no longer refused after a blocked one on the same address, and a download
  that was cut is an error for the app, not an end.
- gRPC with a browser fingerprint dials again when the server, or a firewall, went silent after TLS.
- Calls are joined again after half a minute or more without a network.
- An OpenVPN server that allows one session per account no longer refuses the right password after a hot
  reload or a quick reconnect: the client says goodbye (`explicit_exit_notify`), and a login refused
  while the server may still have the old session is tried again (hiddify-app #3060).
- A working OpenVPN or WireGuard tunnel no longer shows as unavailable when the network blocks the direct
  DNS: the test host is looked up through the proxy at the same time (hiddify-app #3060).
- The speed test of the whole list shows the speeds a test of one server shows. Three servers were
  measured at once and shared the device's link; now they connect together and are measured one
  after the other. `SpeedTestRequest.parallel` asks for more at once (hiddify-app #3056).
- WARP over MASQUE leaves a connection that stops carrying data within about 6 seconds, for
  another endpoint; it took up to a minute, and then went back to the same one. Before it counts as
  connected, it now downloads about 100 KB through the tunnel (`data_check=0` in a link turns
  that off).
- WARP over MASQUE connects again at once when its connection has timed out. It stayed "connected"
  and wrote the same error to the log about 100 times a second (hiddify-app #3061).
- The IP address and port of a `warp://` or `aether://` link are used. They were dropped, and
  the core looked for an address of its own. For a profile that is already saved, update the
  subscription or add the link again (#272).
- The MASQUE handshake through Psiphon (`handshake_via` with a region, the first option of the free
  Aether profile) connects. A port in a WARP link without an address, or in a `masque://` link, is the
  one the scanner searches (#272).
- AmneziaWG servers connect as soon as they answer. Each start waited 10 seconds before
  their first test, and a server that answered late, or whose domain has a dead address,
  could show as failed for minutes while it worked (hiddify-app #3039).
- The first ping of any protocol shows as connected half a second sooner.
- A long upload through XHTTP `packet-up` no longer ends in the middle, when it moves to
  another connection to the server.
- WireGuard and WARP no longer lose 5 seconds when they move to a fallback address.
- `allowInsecure` of an Xray JSON config is no longer lost, so a server with a
  self-signed certificate connects; a Hysteria2 config with it could not even be added.
  Hysteria, Hysteria2 and TUIC links read `insecure` and `allowInsecure`, as `1` or
  `true` (hiddify-app #3038).
- Hysteria2 in an Xray JSON config keeps its port hopping (`udphop`), its Brutal
  bandwidth and its other QUIC settings, and is read with any finalmask mask, or with a
  TLS setting it has no use for, such as `minVersion` (hiddify-app #3038).
- Hysteria2 links read the certificate pin (`pinSHA256`, or Xray's `pcs`): a server with
  another certificate is refused, even with `insecure=1`. Hysteria links read `mport` and
  `hop-interval`, and a Hysteria v1 link without a bandwidth is no longer refused: it gets
  10 Mbps up and 50 down (hiddify-app #3038).
- Hysteria2 and TUIC links keep the ECH config of `ech=`, and an empty or `false` one
  leaves ECH off (hiddify-app #3038).
- macOS VPN mode (tunnel service): the system DNS address is the TUN's own `172.19.0.1`
  instead of `172.19.0.2`, whose route another VPN such as Cisco Secure Client can take
  over after it connects, so that every DNS query timed out (hiddify-app #3033).
- A diagnostics report no longer holds private keys of the settings, such as those of
  WARP configs kept as JSON text; anything that looks like a key is hidden
  (hiddify-app #3023).
- iOS no longer ends the VPN after a few minutes with many XHTTP servers, as with a
  second profile for extra security: each open connection held 512 KB of memory, now
  16 KB (hiddify-app #3023).
- XDRIVE connects to Xray 26.12.22 servers again, and one session carries all
  connections. Over Google Drive update the client and the server together.
- XHTTP over HTTP/2 looks like Chrome, as in Xray 26.12.22: the same settings, windows, headers
  and priorities. `h2Params` in a link's `extra` is read (`h2_params`). One download is
  faster: 380 to 430 Mbit/s instead of 330 at 100 ms of round trip.
- Xray 26.12.22: the `turn` and `proxy-protocol` masks, new settings for `xmc` and `xdns`,
  and its fixes for mKCP, XHTTP, Vision, VLESS encryption and the TLS of uTLS and REALITY.
- iOS: downloads that an app reads slowly no longer fill the VPN's memory over XHTTP,
  gRPC, h2mux and HTTP: 20 of them took 94 to 267 MB, now 30 to 40. The buffer of each
  follows its speed and the free memory.
- Four downloads that an app did not read no longer stop all other connections over the
  HTTP transport and HTTP/2 proxies.
- gRPC takes much less memory and is faster: ten uploads held 90 MB, now 26, which could end the
  VPN on iOS.
- Uploads through XHTTP `packet-up` take only the memory that makes them faster, and share it with
  the downloads. With the limits of iOS, fifty at once took 104 MB and kept breaking; now they
  take 38 and are faster.
- iOS and routers: a download no longer fills a slow line with more than it can carry, and an app
  that stops reading no longer keeps the memory of the others.
- iOS and routers: paused videos no longer stop the downloads that go on through Hysteria2, TUIC,
  smux (on every device) or WireGuard, and these stay within the memory. With 15 paused, ten
  Hysteria2 downloads went from about 10 to 470 Mbit/s. On other Linux devices and Android,
  WireGuard also needs less memory.
- iOS: when memory runs out, the connections whose app takes nothing are closed first,
  not every connection.
- iOS: a new download is no longer slow (16 Mbit/s instead of about 140) while two others
  that were fast stay open without data, and speed no longer drops to a few Mbit/s from
  10 MB before the memory limit.
- XDRIVE connects again after the server restarts, while apps keep connecting.
- A profile with several MASQUE proxies no longer sends a burst of handshakes when it
  starts, which got the route blocked in Iran for minutes (#271).
- Mux.Cool server: a destination that does not answer no longer stops the user's other
  connections for 5 seconds.
- The core takes 2 MB less memory from the start: the word tables of `encodify` are
  made when they are first used.
- An encrypted profile no longer gives its plain config to `HiddifyCli parse` and
  `build`, to an unlock without a password, or to a user who adds a key of their own
  to a config with encrypted fields. `HiddifyCli run` no longer saves it in
  `current-config.json`.
- The servers of a running encrypted profile are hidden in the web API's logs and
  proxies, in `cache.db`, in errors, and after a hot reload that failed.
- The app private key is embedded scrambled: a text search of the core library
  (`strings`) no longer finds it.
- MasterDNS through the smart pool is many times faster on a resolver with latency:
  `duplicate` had no effect. The core now builds the pool library of
  `hiddify-sing-box/replace`, not an older published one.
- Some OpenVPN profiles (3 in 100) could not be added: the core took a line of
  their certificates for a locked text and asked for a password.
- A large base64 subscription is read at once: 2,000 `vmess` links took over 10
  seconds, 8,000 over 2 minutes. `encodify` refuses a `mini` text over 40 KB.
- Shadowsocks links whose password has a `.`, `?`, `|` or the like are read. They
  became proxies with no encryption (method `none`); a link with no method is now
  left out, unless it says `none`.
- A chain (`a -> b`) with a hop that can not be read is left out and counted in
  `skipped_links`. It connected without that hop.
- `vmess://` links with a name such as `#@channel`, Trojan passwords with a `:`,
  and WireGuard files whose `Address` has no prefix length are read right.
- `handshake_via` and an XHTTP download detour work in a profile used as the extra
  security or unblocker hop.
- With IPv6 off, sites the routing list names get no IPv6 addresses either.
- A profile with one proxy marked `§default§` starts.
- In a config with encrypted fields, an `enc:` value moved to a field that is
  never encrypted, such as the name, is refused instead of shown.
- Links of a subscription that were left out of the profile are read: mKCP
  (`type=kcp`, its `headerType` and `seed` as finalmask), `type=splithttp` and
  `h2`, an empty XHTTP `extra`, and a name with a raw `%` (hiddify-app#3016).
- Links that are not quite URLs are read too: with a bullet, label, quotes or
  invisible marks around them, several on a line, a password with `#`, `/`, `?`
  or `%`, `vmess://uuid@host` and the Shadowrocket form, values in capitals,
  unknown fingerprints (as `chrome`), `xtls-rprx-vision-udp443`, and the mKCP
  mask names of Xray 26.3.
- The name of a link is never its server: `trojan://pw@example.com#join @channel:2`
  connected to `channel`, and `vmess://BASE64#@channel` became a dead proxy.
- `Parse` tells the links it could not read next to others it could:
  `ParseResponse.skipped_links` and `skipped_reason`. The app must regenerate
  its stubs and show them; before, such links were missing without a word.
- A hot reload that builds the config the core already runs changes nothing:
  no `HOT_RELOADING` status, and no new WARP address behind a detour
  (hiddify-app#3010).
- iOS uses the AES and SHA-2 instructions of the device, so AES-GCM no longer
  runs in software (golang/go#80931, which Go itself fixes in 1.28).
- The macOS Network Extension's control port serves `HiddifyAdminBG.Reload`, so
  a changed profile no longer restarts its tunnel. The app must save the new
  config in the VPN profile after it.
- The VPN service's API (18020, and the AppImage's) is TLS, with a certificate its
  clients pin: a program that took the port while the service was down got its
  secret and the profile. The service makes it at its first start; the app installs
  the service again after this update, as after every one. `core-service` prints its
  certificate after `HIDDIFY_SERVICE_READY`.
- Windows: the VPN service of the portable app and of one installed outside Program
  Files runs from a copy in `C:\Program Files\Hiddify VPN Service`. It runs as SYSTEM,
  and ran from a folder whose files the user, and so any program of theirs, could
  change. The Microsoft Store app's stays in the app's own folder, which is protected.
- Windows and Linux: the VPN service notices that its app was removed without being
  uninstalled (a portable folder), and removes the kill switch's firewall and itself.
  The computer stayed offline. The app has to be missing for a minute, on a drive that
  is there, with no VPN running. The Microsoft Store takes the service's program away
  with the app: turn the kill switch off before removing that one.
- `NeedAdminBgService`: an app that runs as administrator uses the VPN service too
  while the kill switch and its firewall are on. Its own engine never set the rule.
- Turning the device off or restarting it while connected is no longer listed as
  a crash of the core: such a run is archived with `rebooted`, and
  `ListCrashReports` gives it `is_crash: false`.
- An update of the app while connected is no longer listed as a crash either: iOS
  ends the VPN to install it. Such a run is archived with `updated`.
- `HiddifyCli run`: the web UI's control API asks for its secret (`web-secret`,
  `--web-secret`, or one made at each run), as the printed link says. It had
  none, so with connections from LAN allowed anyone on the network could control
  the core. A dashboard or script that called it without one has to send it.
- `HiddifyCli run`: an updated subscription whose config does not start no longer
  leaves the core stopped: the config before runs again, and the new one is
  tried at the next refresh.
- A failed download of an encrypted subscription link no longer names its server
  in the error.

New
~~~
- Windows VPN mode: when no proxy answers and IPv4 forwarding is on for the
  adapter the core's connections leave by, `NO_AVAILABLE_PROXIES` says so
  (`EGRESS_FORWARDING_ON`, with the adapter's name). `DisableEgressForwarding`
  turns it off until the core stops; a killed core's is put back at the next
  start (hiddify-app#3015).
- The service check asks Discord too: whether its API answers through the proxy
  (voice calls, over UDP, are not checked) (#269).
- The service check asks Telegram too: whether one of the servers its apps connect to
  answers through the proxy, and whether t.me opens (voice calls, over UDP, are not
  checked). `ServiceCheckStep.method` tells a POST from a GET (#275).
- The service check asks Perplexity too: whether its site answers through the proxy, or
  its API where Cloudflare challenges the browser first (#278).
- A wrong device clock is corrected from a time server (`enable-ntp`, on by
  default): after the start, so an unreachable server does not hold it up. The
  correction is remembered for the next start. Shadowsocks 2022 and VMess
  servers refuse a clock that is off (hiddify-app#3013).
- `default-outbound`: `direct` sends the traffic no routing rule matches out
  directly, so only the rules' traffic (e.g. a few apps by process name) uses
  the proxy; `proxy` (the default) keeps the old behaviour (hiddify-app#2979).
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- `keep-top-max-ping` (milliseconds): keep top keeps only the proxies that
  answer within it (hiddify-sing-box `keep_top.max_delay`), and with
  `keep-top` all it keeps every one fast enough. `keep-top-security`
  (`reality`, `tls`, `none`) runs only the proxies of that security, like
  `keep-top-protocols`. The app's proxy filter now changes what runs.
- `DownloadFile` continues a download that broke: what came is kept in
  `<path>.part` and the next call asks the server only for the rest with a
  Range request (started again when the server sends the whole file); the
  file appears at `path` only once it came whole (hiddify-app#2956).
- A profile's filter (hiddify-app#2954): `keep-names` / `drop-names` (a
  regular expression without case, or plain text), `keep-protocols` /
  `drop-protocols`, `keep-countries` / `drop-countries` (by the flag in the
  name), `drop-insecure` and
  `drop-duplicates` pick which of the profile's proxies run, each time the
  config is built, so they hold through subscription updates. A kept proxy's
  detour stays; when the filter leaves none, all of them run.
- `GetCoreVersion` RPC: the core's version and the commit it was built from, for
  the app's About page. Additive; the app regenerates its Dart stubs.
- `default-proxy: speed` (the app's "Highest speed" goal): the balance group
  picks the proxy that moves the transfer check's download fastest, not the
  one with the lowest ping; the check is on for it whatever `transfer-check`
  says, with a download of at least 512 KiB through the six fastest proxies,
  one at a time (hiddify-app#2939). Needs hiddify-sing-box's
  `transfer_weight` and `transfer_check.concurrency`.
- `psiphon-keep-server` setting: every Psiphon outbound (the extra security
  or unblocker hop, or the subscription's own) waits 10s for the server of
  its last tunnel before it tries others, so the exit IP stays the same after
  a reconnect while that server answers (hiddify-app#2935). Needs
  hiddify-sing-box's `server_affinity_grace_period`.
- FetchUrl and DownloadFile go through the running connection first, so the
  app's downloads (subscriptions, the update check and the update) go where
  the user's other apps go, with the name looked up by the connection: in
  proxy mode through its local SOCKS5 port (`proxy`), in VPN mode through the
  VPN (`vpn`): the engine itself when it runs in the same process (Android),
  else the TUN, the name asked of the TUN's DNS. When that gets no answer,
  the direct ways follow (hiddify-app#2905).
- SNI spoof without root: the `fake-ttl` method (`tls-tricks.spoof-method`,
  with `tls-tricks.spoof-ttl`, default 8) sends the fake ClientHello with a TTL
  too small to reach the server and lets the kernel retransmit the real one in
  its place. It needs no administrator rights and works on Linux and Android,
  where the other methods never could; the admin prompt is no longer asked for
  it (#257). Also a finalmask TCP mask of the same name.
- Chain hops (Extra Security, Unblocker) can take their proxies from another
  subscription (`mode: "profile"`, with `profile.content` the stored config,
  or `profile.id`): they form a group with a lowest-delay "auto" choice and a
  selector, like the selectable mode. An encrypted hop profile protects the run.
- FilternetReport runs FilterNet (github.com/v7lthronyx1/filternet, by Aiden
  Azad) without any proxy and streams its progress, then its offline HTML
  report: DNS, QUIC/DoQ, SNI and HTTP filtering, Fastly and cloud blocks, and
  a domestic against international speed test, with a verdict that tells a
  weak modem or antenna from the operator's filtering. The device's IP is
  hidden. FilterNet fetches the region config (ir, cn, ru, tr, af, id, br,
  global) from its repository (GitHub, then jsDelivr) and keeps it a day in
  data/filternet; a stale cache, then its built-in global servers, are used
  when that fails. Region names such as `other`, `auto` or `world` mean
  `global`, and an unknown region (HTTP 404) is remembered for a day as the
  global config instead of being fetched again on every report. It also tests
  aggressive TLS/SNI evasion modes (including anti-fragmentation RST traps on
  CDN endpoints) and multi-resolver TCP/53, includes a copy-ready circumvention
  playbook in the HTML report, and runs probes in phases to avoid mobile-network
  timeouts.
- The route test (TestRoute) takes the program a connection comes from
  (RouteTestRequest.process: a process name or path, or an Android package),
  so the rules by app match as for its real connection.
- keep-top-first-found waits for max(2 × keep-top, min(20, 4 × keep-top))
  proxies to answer and keeps the fastest of them, instead of the first
  keep-top that answer (sing-box keep_top.first_found_count).
- A proxy that tested well but whose connections to several sites start to
  fail is pinged again at once (five sites within 30 s, at most every
  30 s), so the auto groups leave a dead server in seconds instead of at
  the next test interval. Only the ping runs; a proxy that was not green
  is left to its next test.
- A serverless Xray config (one with no proxy, only direct outbounds with
  finalmask masks, such as patterniha's Serverless-for-Iran) is read as
  one masked direct proxy per config: the masks and dialMode of the
  outbound its routing sends TLS to, after its no-response fallback, and
  the udp masks of the one that carries UDP. [hiddify]
- Tailscale is in every build again (hiddify-app#2839): a profile's tailscale
  endpoint joins the tailnet inside Hiddify's own VPN, so the Tailscale app is
  not needed beside it (Android allows one VPN). The tailnet's addresses
  (100.64.0.0/10, fd7a:115c:a1e0::/48) and MagicDNS names (*.ts.net) go to the
  endpoint, everything else through the proxies; the endpoint is a proxy to
  pick only when it has an exit_node. [hiddify]
- Speed tests: a proxy whose test waits for its turn is reported as queued
  (OutboundInfo.upload_queued, download_queued), and as testing only while it
  is measured, so the app tells the two apart (hiddify-app #2544). [hiddify]
- Windows VPN mode: the core warns in its log when IPv4 forwarding is on for
  the adapter its own connections leave by (e.g. Routing and Remote Access),
  which makes the VPN show connected while nothing gets through; the
  diagnostics report (network.json) shows the adapter's forwarding and
  weak-host switches too (#207). [hiddify]
- Psiphon: a protocol mode (auto, direct, CDN fronting, or Conduit in-proxy),
  a personal Conduit pairing ID that is now used, an obfuscated server list
  (OSL) URL, and beast mode (a deep search from the start) for the unblocker.
  The tunnel core follows hiddify/psiphon-tunnel-core, synced with upstream
  Psiphon. [hiddify]
- WARP and MASQUE take Aether 2.5's improvements (#232, #233): a list of
  MASQUE server names (with *.domain and none), a STUN opener ahead of
  HTTP/3, a check that data flows, an immediate retry on a server without
  MASQUE, a stealth scan with paced probes and the other HTTPS ports first,
  excluded addresses, WireGuard inside MASQUE through a public NAT64, and
  an API peer outside WARP's ranges dialed last. aether:// links read
  sni lists, auto and none, opener, nat64 and scan=stealth as Aether does;
  MASQUE over IPv6 no longer scans the HTTP/2 range over HTTP/3. [hiddify]
- MASQUE over HTTP/3 can make its handshake through another outbound and
  then move the connection to the direct line (handshake_detour, Aether's
  handoff): the exit follows the detour, the traffic goes direct. [hiddify]
- Aether's --handshake-via and --nat64 in links (#235): warp://, masque://
  and aether:// links take handshake_via, a region such as DE (Psiphon
  there) or a socks5:// or http:// proxy, for an exit in that country at
  full speed. MASQUE in MASQUE goes through a public NAT64 too (an aether
  mim link with nat64=GB, NL, FI or US): the exit is in the NAT64's
  country. A handshake helper that the one-Psiphon rule drops follows the
  Psiphon that is kept. [hiddify]
- Psiphon takes Aether's ideas: protocol modes cdn and direct turn tactics
  off, a server entries file, a region that is no country code fails at
  load instead of never connecting, and a failed start tells why. The
  chain's Psiphon hop upper-cases its region and leaves out one that is no
  country code. [hiddify]
- The service check also asks NotebookLM, Qwen, Meta AI, YouTube Music Premium and
  PlayStation Network. When TikTok's page tells no region, the country of
  the address decides instead of an unknown result, and an answer a check
  cannot read keeps its page title in the report. [hiddify]
- The core runs on sing-box v1.15.0-beta.1 (was v1.15.0-alpha.16). [hiddify]
- A proxy route rule can pick its proxies by name: proxy_filter, a
  case-insensitive regular expression ("🇩🇪|germany"), sends the rule's
  traffic to a group of the profile's proxies that match it. The group is a
  selector like the main one, listed next to it (its tag ends in
  "§rule-N§", its shown name is the filter): its own auto (lowest) and
  balance groups, which follow the chosen auto mode, then its proxies, any
  of which the user can pick. With keep top the group keeps its own fastest
  proxies in use (keep_top.groups), and only those join the main ones; with
  IPv6 on, IPv6 the group cannot carry is refused before the sniff rule.
  No match, an invalid expression or the extra security chain leave the
  main proxy. [rmsff]
- The route-exclude-address setting keeps IPs and CIDR prefixes out of the
  VPN's TUN, so another VPN on the device (a corporate OpenVPN, WireGuard)
  still reaches its server. It joins the Tailscale ranges of
  `tun-exclude-virtual-networks` in one list. The TUN's own network, and the
  fake DNS's ranges while it is on, stay in it; a /0, or a value that is not an IP or a prefix, fails the start with an
  error naming it. Like `tun-exclude-virtual-networks` it is ignored, with a
  warning, behind the kill switch and on a Linux TUN without auto_redirect,
  where the system's own routes already come first. [rmsff]
- Every download of the app goes through the core (FetchUrl, and the new
  DownloadFile for large files such as an update, with progress). When the
  direct download gets no answer, the core tries another way by itself: a URL
  on GitHub comes from jsDelivr (cdn.jsdelivr.net/gh/user/repo@branch/path)
  over a connection whose TLS ClientHello is fragmented, then through the
  user's GitHub proxy (github_proxy, a mirror that takes the whole GitHub URL
  after its own address); any other https URL is tried again with the
  ClientHello fragmented. FetchUrlResponse.via tells which way it came. Rule
  sets download through the selected proxy and no longer use a GitHub proxy;
  the `github-proxy` setting is gone. [hiddify]
- OpenVPN profiles may pin the server's certificate with peer-fingerprint
  (a directive or a <peer-fingerprint> block) in place of <ca>, as
  OpenVPN 2.6 does. An OpenVPN proxy that gave up (refused user name and
  password, untrusted server certificate) is shown as failed with its error,
  which for a certificate carries the peer-fingerprint to trust it with.
  [hiddify]
- A proxy tells where its server is beside where it exits:
  `OutboundInfo.server_ipinfo`, the IP info of the server it connects to,
  looked up through the proxy itself after its test, once per server. A relay
  or a tunnel through a CDN exits in another country than its server is in,
  and its name usually names the server's (hiddify-app #2837). An encrypted
  profile's server IP is not told, only its country and network. [hiddify]
- `tun-exclude-virtual-networks`: the TUN leaves Tailscale's ranges
  (100.64.0.0/10, fd7a:115c:a1e0::/48) out of its routes, so a mesh VPN beside
  it keeps reaching its devices. Off by default, and ignored behind the kill
  switch and on a Linux TUN without auto_redirect, where a mesh VPN's own ip
  rules already come first. [hiddify]
- Used marks: the core keeps when the user last picked each proxy in a
  selector (OutboundInfo last_use, Unix milliseconds), across restarts, so a
  long list shows the servers already tried and can sort by the latest;
  ClearUsedMarks forgets them. Groups are never marked.
- SNI spoof (experimental, hiddify-app#2773): `tls-tricks.spoof-sni` and
  `spoof-method` in the settings, and `spoof=`/`spoof_method=` in TLS share
  links, send a fake ClientHello with an allowed server name before the real
  one (sing-box `tls.spoof`). Only a core with administrator/root rights on
  Linux, macOS or Windows sends it; elsewhere it is left out with a warning,
  and the app's admin check lists it as needing administrator permission.
  It is also left out, with a warning, of a proxy that cannot carry it or
  that sing-box refuses with it: one that dials through a chain hop, the TLS
  fragment or TCP fast open, sends no server name, or has the spoofed name
  as its own. An unknown method becomes the default one.
- Select by real speed test (setting `transfer-check: {enable,
  upload-bytes, download-bytes, endpoints}`, off by default, and off with
  both sizes 0): after each test cycle the four fastest proxies of each
  automatic group, and the one it uses, must carry the upload and download
  sizes the user chose (a direction of 0 is skipped) through Cloudflare's
  speed test (or the endpoints set); once one
  passed, a proxy that failed ranks behind the others, so the groups no
  longer pick a proxy that answers a URL test but stalls real traffic. An
  unreachable endpoint changes nothing. [hiddify]
- Kill switch firewall on Windows, Linux and macOS: while the app's kill
  switch and its firewall option are on, the VPN service keeps a system
  firewall rule (WFP, nftables, pf) that blocks everything outside the tunnel
  but the core's own connections, loopback, DHCP and, if allowed, the local
  network. It outlives a crash of the service and goes when the user stops
  the VPN or turns the kill switch off; `admin_bgservice killswitch release`
  removes it by hand. [hiddify]
- The proxy list shows each VLESS, VMess and Trojan proxy's transport and
  security after its protocol, as "VLESS · XHTTP · REALITY" or
  "VMess · WS · TLS", also for the proxies keep top leaves at rest. [hiddify]
- Add the MasterDNS outbound (MasterDnsVPN over public resolvers), with
  masterdns:// links, and read SlipNet slipnet:// DNS tunnel profiles
  (DNSTT, NoizDNS, VayDNS, with SSH) as dnstt outbounds. [hiddify]
- Read dnst:// links (the dnst URL spec, both forms) for the dnstt, vaydns
  and masterdns transports with the socks, ssh, shadowsocks and custom
  backends. [hiddify]
- The smart resolver pool is one shared module inside the dnstt and masterdns
  outbounds (smart_pool as true or a settings object); the separate
  smart_dns_pool service is removed. [hiddify]
- The smart resolver pool relays tunnel queries asynchronously and learns
  each resolver's rate (hmrd_multi_resolver_dns aaf22d9): MasterDNS with
  limited resolvers is about 8 times faster, DNSTT matches its own resolver
  handling, and the pool's sockets now use the outbound's socket protection.
  [hiddify]

Fix
~~~
- ShadowTLS outbounds that only carry another proxy (Shadowsocks over ShadowTLS,
  also from Clash's `shadow-tls` plugin) are hidden: they were listed as proxies
  of their own, always failed their test, and `balance`, `lowest` and keep top
  used them (seen in hiddify-app#3013).
- iOS: a stopped tunnel that had seen memory pressure was reported as "ran out
  of memory" at the next start: `Close` now removes the OOM recorder's draft
  (hiddify-app#3008).
- Stopping or hot reloading Psiphon with a server that no longer answers does not
  block for up to 30 seconds (psiphon-tunnel-core, hiddify-app#3004). [hiddify]
- The core's log no longer grows without end: every run writes its own
  `data/box.log`, the last three before it are kept zipped next to it, and all
  of them together stay under 10 MB (hiddify-sing-box `output_max_size`).
  Crash, OOM and power reports take up to 10 MB each kind. [hiddify]
- A diagnostics report holds the last 2 MB of each log, the logs of the earlier
  runs among them, and the whole zip stays under 10 MB. [hiddify]
- Connecting and staying connected (hiddify-sing-box): a silent first DNS server
  no longer holds every lookup for its whole timeout, silent proxies at the front
  of a long list no longer hold the search for one that works, and the start tests
  every proxy once, not twice. An open connection is closed only when its own
  server stops working: not by one missed ping, and no longer once, 30 seconds
  after start, because another server is faster. [hiddify]
- A server that answers pings but opens no site is left within seconds, also when
  it was so from the start or resolves no name, and stays out until it carries a
  site; without a signal no server is blamed (hiddify-sing-box failure check).
  [hiddify]
- Crashes (hiddify-sing-box): a hot reload that changed the test URLs, UDP to an
  address family the MASQUE device has no address of, and a race in QUIC's path
  switch each ended the core. Stopping with MASQUE over HTTP/2 up no longer takes
  21 seconds (hiddify-app#2926), and UDP through a detour gets its read deadline
  (hiddify-app#2951). [hiddify]
- Resolve destination: the lookup comes right before the first rule that
  routes by IP (the region's geoip, the LAN, an IP rule of the app's list),
  not ahead of every rule. A connection a domain, port or process rule routes
  before it dials by its domain at once; before, every new domain from the
  local proxy waited for a DNS lookup (through the proxy, for a proxied one)
  before it was dialed.
- Windows, Linux and macOS VPN service: a stop no longer waits for a start
  that hangs. The service held its lock for the whole start, and the app's
  Stop, the service manager's stop and the kill switch's rule waited behind
  it until the service was killed, with the computer offline. A stop now
  makes every start called before it give up (`adminbg.StartContext`,
  `adminbg.CancelStart`), the TUN bridge's start included, and the core's
  start gives up when its context is done, as it does for a stop.
- Android: the core is built with the Go compiler's optimisations again.
  `platform/ffi/ffi.json` (and the gomobile Makefile line before it) passed
  `-gcflags all=-N -l`, which turns off optimisation and inlining for every
  package; with `-ldflags -s -w` it did not even keep debug symbols. Every
  packet, config build and URL test ran unoptimised code on Android only.
- macOS VPN mode (tunnel service): the TUN's own prefix (`172.19.0.0/28`,
  `fdfe:dcba:9876::/126`) is routed through the TUN, so the system DNS
  address `172.19.0.2` no longer goes to another VPN's wider route (such as
  a Cisco split tunnel's `172.16.0.0/12`) and times out (hiddify-app#2988).
- Service check, Meta AI: meta.ai answers a hosting provider's address with
  HTTP 403 and a short browser check (a POST to `/__rd_verify_…`, then a
  reload), which the check read as "blocked". The check now passes it as a
  browser does and reads the site that comes after; a check that stays is
  "unknown", not "blocked" (hiddify-core#259).
- iOS and macOS: a TLS proxy that dials through a detour (the proxies of the
  extra security or unblocker profile, a chain hop) gets Chrome's uTLS instead
  of Apple's TLS, which needs a socket of its own. Every connection and test
  through such a proxy failed with "apple TLS: requires fd-backed TCP
  connection" (hiddify-app #2978).
- Kill switch: stopping the VPN service itself (launchctl bootout, systemctl
  stop, the service manager, an update, shutdown, `admin_bgservice exit`, the
  AppImage's service ending with the app) now removes the firewall rule. Before,
  the rule stayed with no Hiddify left to remove it, and the computer stayed
  offline (hiddify-app #2945). A crash still keeps it.
- The Android, iOS and macOS packet-tunnel libraries build again. Upstream
  sing-box moved libbox to sing-ffi, which gomobile cannot bind, so these
  libraries are now bound with sing-ffi too (`go tool sing-ffi`, from
  `platform/ffi`). The Android AAR is still `hiddify-core.aar`, package
  `com.hiddify.core`; the Apple outputs are Swift packages (`HiddifyCore`,
  `HiddifyTunnelCore`) in place of the gomobile xcframeworks, and the app
  must use the new API. The Windows library builds again too. [hiddify]
- Bypassed (direct) sites without IPv6 no longer open slowly while connected:
  the DNS group took the AAAA "no such record" answer only as a fallback and
  asked every other server first, about 8 s per new site (hiddify-app#2887).
- Serialize device pause and wake so a wake during idle connection cleanup is
  not lost (hiddify-app#2794).
- With TLS fragment (or a TCP final mask) on, a connection the app
  half-closes keeps the rest of the server's answer instead of being cut
  off; with a final mask and TCP Fast Open, protocols where the server
  speaks first no longer hang (#203). [hiddify]
- Builds with the `with_tailscale` tag compile again: the tailscale fork
  compared a byte with the WireGuard fork's 4-byte message type (#231).
  [hiddify]
- The download speed test no longer counts the slow start of its new
  connection: the clock starts after the first quarter of the bytes or the
  first second, so the first run gives the same speed as the next ones
  (hiddify-app#2868). [hiddify]
- A deep search starts again while the VPN runs in the admin service or the
  macOS tunnel: their control API refused it ("method not allowed on the
  tunnel control service"). [hiddify]
- VayDNS (dnstt) profiles with a short DNS name length, such as dnstt-compat
  with a name length of 101, connect and carry traffic again. They failed
  with "failed to set KCP MTU to 35": the core was built with upstream
  kcp-go, which refuses an MTU below 50, instead of the kcp-go fork VayDNS
  needs. [hiddify]
- On Windows the kill switch's firewall is set again. A lookup of a filter
  that was not there failed ("The filter does not exist."), because the
  WFP result was read with the undefined upper half of its register, so
  the rule was never set or removed. [hiddify]
- On Windows, the kill switch could block the core's own connections when
  its installation path contained uppercase Cyrillic letters.
  [GerardoGerardi]
- An Xray JSON subscription names each proxy by the remarks of its own
  config, not by its tag ("proxy", "proxy-2"). A proxy that an aggregate
  config ("Automatic") lists under such a generic tag shows once, under the
  name of its own config. [wywywywycloud]
- On Linux, switching from the AppImage to an installed package no longer
  leaves the desktop app unable to read the VPN service credentials. [pipikatze]
- Pausing the core when the device sleeps now closes its idle connections
  first, as sing-box does, and keeps the core paused until the device really
  wakes: the one-minute iOS wake timer is gone, and iOS's wake() for pushes no
  longer ends the pause. A new WakeNow ends it (the iOS app calls it when the
  screen turns on). Less battery used in the background. [hiddify]
- Keep top looks at the proxies at rest again every hour, and at once when a
  subscription's update brings new ones: a proxy that got faster, a new one, or
  one that failed once and works again takes the place of the slowest kept
  one. A proxy at rest that answers a test faster than the slowest kept one
  takes its place. Before, they rested for as long as the kept ones answered,
  and one that failed once for a day. [hiddify]
- A speed test of lowest or balance measures the proxy the group uses, which
  its row shows, not every proxy of the list again. [hiddify]
- Read share links again with libxray v1.261031.0, whose converter takes a
  key and returns JSON; the core did not build. [hiddify]
- Ios build. [hiddify]
- Version. [hiddify]


v4.0.0 (2026-02-13)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Better proxy availblity when detour. [hiddify]
- Add musl lib. [hiddify]
- Add srun to run directly singbox without calling hiddify core.
  [hiddify]
- Fallback dns. [hiddify]
- Add ios limits and ipv6 connectivity. [hiddify]
- Add debouncer for sending proxy info. [hiddify]
- Add pause and add urlencoded base64. [hiddify]

Fix
~~~
- Update delete-artifact job condition to handle failures gracefully.
  [hiddify]
- Workflow 3. [hiddify]
- Workflow 2. [hiddify]
- Workflow 1. [hiddify]
- Issues. [hiddify]
- 11. [hiddify]
- 10. [hiddify]
- 9. [hiddify]
- 8. [hiddify]
- 7. [hiddify]
- 7. [hiddify]
- 6. [hiddify]
- 5. [hiddify]
- 4. [hiddify]
- 3. [hiddify]
- No commit message. [hiddify]
- Ideal timeout. [hiddify]
- Share lan. [hiddify]
- Bug. [hiddify]
- Bug. [hiddify]

Other
~~~~~
- Release: version 4.0.0. [hiddify]
- Remove musl keep it for PR. [hiddify]
- Add fake dns support, direct, redirect and tproxy. [hiddify]
- Better replace management. [hiddify]
- Add libs. [hiddify]
- Add more os5. [hiddify]
- Add more os4. [hiddify]
- Add more os3. [hiddify]
- Add more os2. [hiddify]
- Add more os1. [hiddify]
- Add more os1. [hiddify]
- Add more os. [hiddify]
- Fix workflow10. [hiddify]
- Fix workflow9. [hiddify]
- Fix workflow8. [hiddify]
- Fix workflow8. [hiddify]
- Fix workflow7. [hiddify]
- Fix workflow6. [hiddify]
- Fix workflow5. [hiddify]
- Fix workflow4. [hiddify]
- Fix workflow3. [hiddify]
- Fix workflow2. [hiddify]
- Fix workflow1. [hiddify]
- Add naive workflow. [hiddify]
- Add naive workflow. [hiddify]
- Add naive workflow. [hiddify]
- Remove naive. [hiddify]
- Add naive. [hiddify]
- Disable multi dns temporary. [hiddify]
- Temp fix. [hiddify]
- Add naive. [hiddify]
- Add psiphon reconnect on network change, better url test only active
  on, better logging. [hiddify]
- Update psiphon. [hiddify]
- Better dns checker. [hiddify]
- Fix bug and improvemnt. [hiddify]
- Fix bug and improvemnt and add psiphon. [hiddify]
- New balancer approach. [hiddify]
- New balancer approach. [hiddify]
- Fix awg. [hiddify]
- Fix awg. [hiddify]
- New add amnezia, wiregaurd raw config, wiregaurd noise. [hiddify]
- Remove extra dependenceis. [hiddify]
- Fixes and improvements. [hiddify]
- Update and imporvement and fix bugs. [hiddify]
- Add warp endpoints, disable warp tricks temporarly, fix bugs and
  improvements. [hiddify]
- NEW: add pause and wake and fix: android stack. [hiddify]
- Update workflow. [hiddify]
- Update to singbox 1.13.0.beta6;add extended features. [hiddify]
- Update macos. [hiddify]
- Update logging. [hiddify]


v3.2.0 (2025-07-11)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add current profile and current outbound and config name into RPC.
  [hiddify]
- Add xhttp support. [hiddify]
- Add ntp and rule  and update to singbox 1.10. [hiddify]
- Add routing rule. [hiddify]
- Add NTP server. [hiddify]
- Add custom url test and dns. [x]
- Update to singbox 1.10.3. [x]
- Update to singbox 10.3 and xray 24.12.18. [x]
- Big changes, stablity and more. [x]
- Add log level to cli. [x]
- Allow domain to be resolved from detour. [x]

Changes
~~~~~~~
- Remove unnecessory codes. [x]

Fix
~~~
- Bugs and improvements. [hiddify]
- Initial state. [hiddify]
- Direct and  bypass showing. [x]
- Ios lib. [x]
- Linux lib out. [x]
- Linux build. [x]
- Import. [x]
- Redrect Std error not supported in windows. [x]
- Bug. [hiddify]

Other
~~~~~
- Update to v3.2.0. [hiddify]
- Improve dns. [hiddify]
- Add new regex dns resolver, better dns routing. [hiddify]
- Add new regex dns resolver, better dns routing. [hiddify]
- Update warp.go. [Hiddify]
- Fix warp. [Hiddify]
- Improve urltest fix: warp  bug. [hiddify]
- Update. [hiddify]
- Update linux build. [hiddify]
- Fix allow insecure. [hiddify]
- Merge pull request #101 from q4a/dev. [Hiddify]

  add CI for arm64 Linux build
- Add CI for arm64 Linux build. [Aleksey Komarov]
- Improve support for xray, v2ray configs and fix dns bug. [hiddify]
- Improve xray support and fix bug. [hiddify]
- Add memory limit option. [hiddify]
- Remove old xray config. [hiddify]
- Better url test. [hiddify]
- Imporve urltest and add debug symbol. [hiddify]
- Add xhttp extra support. [hiddify]
- Speedup staticip resolving and improve xray compatibility. [hiddify]
- Suppoer full xray configs and update xray to 25.3.6. [hiddify]
- Update to singbox xray. [hiddify]
- Improve config generators. [x]
- Improvements and add saved config. [x]
- Update. [x]
- Update. [x]
- Update. [x]
- Update for better handling the background service. [x]
- Update macos. [x]
- Update url test. [x]
- Add more details. [x]
- Add live ipinfo. [x]
- Update. [x]
- Update. [x]
- Add time to log. [x]
- Update. [hiddify]
- Refactor hcore. [hiddify]
- Refactor config. [hiddify]
- Remove old codes. [hiddify]
- Merge redundant codes. [hiddify]
- Remove old rpc. [hiddify]
- Refactor platforms. [hiddify]
- Refactor config. [hiddify]
- Refactor cmd. [hiddify]
- Remve flutter bridge. [hiddify]
- Add multiplatform utils. [hiddify]
- Fine grain service manager interface. [hiddify]
- Refactor runnel service. [hiddify]
- Better naming the extension functions, add admin-service-extension.
  [hiddify]
- Remove tunnel service. [hiddify]
- Update. [hiddify]
- Update. [hiddify]
- Update. [hiddify]
- Fix bug. [hiddify]
- Update. [hiddify]
- Massive refactor of entire project with breaking changes. [hiddify]
- Update WRT package HASH. [hiddify-com]


v3.1.8 (2024-10-03)
-------------------

Fix
~~~
- Empty db issue. [hiddify]

Other
~~~~~
- Release: version 3.1.8. [hiddify]
- Update WRT package HASH. [hiddify-com]


v3.1.7 (2024-10-02)
-------------------

Fix
~~~
- Bug. [hiddify]

Other
~~~~~
- Release: version 3.1.7. [hiddify]
- Update WRT package HASH. [hiddify-com]


v3.1.6 (2024-10-02)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add multiprocess safe database. [hiddify]

Changes
~~~~~~~
- Add multi column fields and allow button inside form. [hiddify]

Other
~~~~~
- Release: version 3.1.6. [hiddify]
- Use more effienet data storage. [hiddify]
- Update extensions. [hiddify]
- Register extensions indivisually. [hiddify]
- Update extensions. [hiddify]
- Remove cancel and use better alternative close and Submit Data.
  [hiddify]
- Change name to Close and remove cancel --< move it to submitdata.
  [hiddify]
- Add Button Dialog Close and Ok. [hiddify]
- Add support for multi col row to ui. [hiddify]
- Update extensions. [hiddify]
- Remove Button Field. [hiddify]
- Update WRT package HASH. [hiddify-com]


v3.1.5 (2024-09-29)
-------------------

Fix
~~~
- Exception in standalone mode. [hiddify]

Other
~~~~~
- Release: version 3.1.5. [hiddify]
- Better ci/cd. [hiddify]
- Update WRT package HASH. [hiddify-com]


v3.1.4 (2024-09-29)
-------------------
- Release: version 3.1.4. [hiddify]
- Update WRT package HASH. [hiddify-com]


v3.1.3 (2024-09-29)
-------------------
- Release: version 3.1.3. [hiddify]


v3.1.2 (2024-09-29)
-------------------
- Release: version 3.1.2. [hiddify]
- Update README.md. [Hiddify]
- Update README.md. [Hiddify]
- Update docker-compose.yml. [Hiddify]
- Update README.md. [Hiddify]
- Update WRT package HASH. [hiddify-com]


v3.1.1 (2024-09-29)
-------------------

Fix
~~~
- Docker issues. [hiddify]

Other
~~~~~
- Release: version 3.1.1. [Hiddify]
- Update WRT package HASH. [hiddify-com]


v3.1.0 (2024-09-29)
-------------------

Fix
~~~
- Bug. [hiddify]

Other
~~~~~
- Release: version 3.1.0. [Hiddify]
- Update WRT package HASH. [hiddify-com]
- Release: version 3.1.0. [Hiddify]
- Release: version 3.1.0. [Hiddify]
- Release: version 3.1.0. [Hiddify]
- Release: version 3.1.0. [Hiddify]
- Release: version 3.1.0. [Hiddify]
- Release: version 3.1.0. [Hiddify]
- Release: version 3.1.0. [Hiddify]
- Auto update wrt package on each release. [hiddify]
- Add template extension and demo extension. [hiddify]
- Update README.md. [Hiddify]


v3.0.1 (2024-09-29)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Better docker management and add more supported platforms. [hiddify]
- Store warp info if key starts with p{char} if key[2]=="_" then use the
  rest as license, remove forcing MTU when it has detour. [hiddify]

Fix
~~~
- Docker. [Hiddify]
- Windows build. [hiddify]
- Docker image. [hiddify]
- Docker image. [hiddify]

Other
~~~~~
- Release: version 3.0.1. [Hiddify]
- Release: version 3.1.0. [Hiddify]
- Fix docker file. [hiddify]
- Release: version 3.0.1. [Hiddify]
- Merge pull request #69 from izhdahawrt/main. [Hiddify]

  wrt: update core to 3.0.0
- Wrt: update core to 3.0.0. [Kaveh Dadgar]


v3.0.0 (2024-09-28)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add ipscanner. [hiddify]
- Add extension list. [hiddify]
- Big Change, Add support for Extensions 😍 [hiddify]
- Extensions v0. [x]

Changes
~~~~~~~
- Framgnet option. [hiddify]
- HiddifyOptions. [x]

Fix
~~~
- Typos. [hiddify]
- Openwrt hiddify.init typo. [Kaveh Dadgar]

  typo fix in openwrt hiddify init file
- Openwrt makefile conffiles. [Kaveh Dadgar]

  fix openwrt makefile conffiles config according to new naming scheme on openwrt.
- Openwrt userid conflict with singbox. [Kaveh Dadgar]

  added a 1 in front of every user id seemed safe[1] and has been previously done for port numbers as well.
  https://en.wikipedia.org/wiki/User_identifier
- Allow connections from lan by default. [Kaveh Dadgar]

  this option allow clients connect to hiddify's web-ui through ip addresses other than localhost loopback.
- Strict route option to false. [Kaveh Dadgar]

  we can prevent the device becoming unreachable by setting this
  option to false instead of previous true value.
- Typo. [hiddify]

Other
~~~~~
- Release: version 3.0.0. [Hiddify]
- Merge pull request #66 from izhdahawrt/izhdahawrt-wrtfocus. [Hiddify]
- Add: openwrt import webui assets 2.3.0. [Kaveh Dadgar]

  import webui assets from latest 2.3.0 release packages for OpenWrt releases as well.
- Update: openwrt makefile to latest 2.3.0. [Kaveh Dadgar]

  updated to latest version.
  web-ui assets have been imported from release files.
  general polishing according to newly introduced changes.
  commands and config files have been simplified for easier interaction. ( service hiddify restart. instead of typing down service hiddify-core restart.
- Delete: openwrt old hiddify-core.init. [Kaveh Dadgar]

  was not working
- Add: Openwrt new hiddify.init. [Kaveh Dadgar]
- Delete: old hiddify-core.conf. [Kaveh Dadgar]

  remove old hiddify-core.conf for the sake of new hiddify.conf
- Add: new openwrt configuration. [Kaveh Dadgar]

  shortened hiddify-core to hiddify for simplicity.
  removed options workingdir and user as it is not being used at the
  moment also we need root privilege for tun.
  added new option "config" referring to config file or url after -c switch.
  introduced option "appconfig" referring to app config file or url
   after -d switch.

  hiddify-cli run -c <config file or sublink> -d <HiddifyApp config file
  or URL>
  https://hiddify.com/app/HiddifyCli-guide/#
- Add: new geo format config. [Kaveh Dadgar]
- Remove:old geodb format from config. [Kaveh Dadgar]
- If an outbound has detour, use dns over proxy. [hiddify]
- Ignore: extra files. [hiddify]
- Update to sing 1.9.6, fix fragment issue, add: allow_insecure flag.
  [hiddify]
- Remove: unused. [hiddify]
- Add Start Extension method. [hiddify]


v2.3.0 (2024-09-02)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add option to use xray core when possible. [Hiddify]

Fix
~~~
- Vmess xray links. [Hiddify]
- Parse config issues. [Hiddify]
- Xray core start multiinstance, add use xray core only. [Hiddify]

Other
~~~~~
- Release: version 2.3.0. [Hiddify]
- Update to singbox 1.9.4. [Hiddify]
- Merge pull request #60 from alirezarm78/main. [Hiddify]

  Fix docker network mode and volume mounts
- Change docker network mode to host. [Alireza Rahmani]
- Fix bugs for docker. [Alireza Rahmani]
- Update LICENSE.md. [Hiddify]
- Avoid self loop route in android in tun. [Hiddify]
- Test. [Hiddify]
- Some changes for xray routing mark. [Hiddify]
- Add intrrupt connection. [Hiddify]


v2.1.5 (2024-08-05)
-------------------

Fix
~~~
- Warp random domains. [Hiddify]
- Tunnel service. [Hiddify]
- Bug? [Hiddify]

Other
~~~~~
- Release: version 2.1.5. [Hiddify]
- Revert changes. [Hiddify]
- Test. [Hiddify]
- Simple refactor config.go. [Hiddify]
- Added default region. [Hiddify]


v2.1.4 (2024-08-04)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Ignore utls if no fp is in the url, fix instance not stoped. [Hiddify]

Other
~~~~~
- Release: version 2.1.4. [Hiddify]


v2.1.3 (2024-08-04)
-------------------

Fix
~~~
- Reenable indeependent nat for vpn server. [Hiddify]
- When no dns found for skydns. [Hiddify]

Other
~~~~~
- Release: version 2.1.3. [Hiddify]


v2.1.2 (2024-08-02)
-------------------
- Release: version 2.1.2. [Hiddify]
- Add domains with .ru .ir .cn .tr as ignore list. [Hiddify]


v2.1.1 (2024-08-02)
-------------------
- Release: version 2.1.1. [Hiddify]


v2.1.0 (2024-08-02)
-------------------

Fix
~~~
- Bugs and improvement. [Hiddify]
- Urltest bugs. [Hiddify]

Other
~~~~~
- Release: version 2.1.0. [Hiddify]
- Change outbound on the fly only on force test or when no outbound
  avilble. [Hiddify]
- Better tunnel management and cache dns of url test. [Hiddify]
- Add mark to xray. [Hiddify]


v2.0.4 (2024-07-31)
-------------------
- Release: version 2.0.4. [Hiddify]


v2.0.3 (2024-07-30)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add fragment to xray if not available. [Hiddify]

Fix
~~~
- Xray fragment bug, add loglevel to xray configs. [Hiddify]

Other
~~~~~
- Release: version 2.0.3. [Hiddify]


v2.0.2 (2024-07-30)
-------------------

Fix
~~~
- Config export issue. [Hiddify]

Other
~~~~~
- Release: version 2.0.2. [Hiddify]
- Always show fragment option. [Hiddify]


v2.0.1 (2024-07-29)
-------------------
- Release: version 2.0.1. [Hiddify]
- Update to xray core 1.8.23. [Hiddify]


v2.0.0 (2024-07-28)
-------------------
- Release: version 2.0.0. [Hiddify]
- Add xray fragment support. [Hiddify]
- Fix warp over proxy bug. [Hiddify]


v1.9.0 (2024-07-25)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add xray support. [Hiddify]

Other
~~~~~
- Release: version 1.9.0. [Hiddify]


v1.7.0 (2024-07-17)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Remove for apple. [Hiddify]

Other
~~~~~
- Release: version 1.7.0. [Hiddify]
- Release: version 1.7.0. [Hiddify]


v1.6.3 (2024-07-14)
-------------------
- Release: version 1.6.3. [Hiddify]
- Add socks, phttp and phttps support. [Hiddify]


v1.6.1 (2024-07-12)
-------------------

Changes
~~~~~~~
- Local sites now use direct dns server for routing. [Hiddify]

Other
~~~~~
- Release: version 1.6.1. [Hiddify]


v1.6.0 (2024-07-12)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add knocker warp noise mode. [Hiddify]

Other
~~~~~
- Release: version 1.6.0. [Hiddify]
- Add socks, http, https support. [Hiddify]


v1.5.1 (2024-07-09)
-------------------

Changes
~~~~~~~
- Move geoip into our github repository for more reliablity. [Hiddify]

Other
~~~~~
- Release: version 1.5.1. [Hiddify]


v1.5.0 (2024-07-06)
-------------------
- Release: version 1.5.0. [Hiddify]
- Update to singbox 1.9.3. [Hiddify]
- More ads website to block. [Hiddify]
- Update  macos 11 to macos12. [Hiddify]
- Add basic routing and block ads, remove old geo assets. [Hiddify]


v1.3.6 (2024-06-01)
-------------------

Fix
~~~
- Bug. [Hiddify]

Other
~~~~~
- Release: version 1.3.6. [Hiddify]


v1.3.4 (2024-06-01)
-------------------

Fix
~~~
- Crash. [Hiddify]

Other
~~~~~
- Release: version 1.3.4. [Hiddify]
- Add default tag selector. [Hiddify]


v1.3.0 (2024-05-31)
-------------------
- Release: version 1.3.0. [Hiddify]
- Use fix ip for wow. [Hiddify]
- Add warp in warp & reserved & more more. [Hiddify]
- Add inbound option and custom flags. [Hiddify]
- Update to singbox 1.9.0 and update to warp-plus. [Hiddify]
- Allow full config. [Hiddify]
- Merge pull request #32 from real-alchemist/main. [Hiddify]

  Fix docker
- Update Docker/hiddify.sh. [real-alchemist]
- Update Dockerfile. [real-alchemist]


v1.2.1 (2024-03-24)
-------------------
- Release: version 1.2.1. [Hiddify]
- Change clash-api-secret to web-secret. [Hiddify]
- Add default config for wrt. [Hiddify]


v1.2.0 (2024-03-22)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add makefile for open wrt. [hiddify]

Fix
~~~
- Cli. [hiddify]

Other
~~~~~
- Release: version 1.2.0. [hiddify]
- Remove debug symbols for cli. [hiddify]
- Change name of core to hiddify-core. [hiddify]
- Rename name to hiddify core. [Hiddify]


v1.1.0 (2024-03-19)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add tproxy and fix crash on invalid fragment config. [Hiddify]

Other
~~~~~
- Release: version 1.1.0. [Hiddify]
- Release: version 1.1.0. [Hiddify]
- Use dynamic idle timeout. [Hiddify]


v1.0.1 (2024-03-18)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add random secret if not provided. [Hiddify]

Other
~~~~~
- Release: version 1.0.1. [Hiddify]
- Fix; standalone issue and add secret. [Hiddify]


v1.0.0 (2024-03-18)
-------------------

Fix
~~~
- Issue with singbox 1.8.9. [Hiddify]

Other
~~~~~
- Release: version 1.0.0. [Hiddify]


v0.18.0 (2024-03-17)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add docker image to repository. [Hiddify]

Fix
~~~
- Disable grpc core. [Hiddify]
- Tunnel service issue. [Hiddify]

Other
~~~~~
- Release: version 0.18.0. [Hiddify]
- Ignore alpn in websocket. [Hiddify]
- Update to singbox v1.8.9. [Hiddify]
- Better vpn service handler. [Hiddify]
- Lower response time. [Hiddify]
- Refactor global and admin service to use grpc. [Hiddify]
- Big refactor. make compatible v2 and v1 interface. [Hiddify]
- Release: version 0.17.9.dev. [Hiddify]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next-core.
  [Hiddify]
- Add core grpc server. [problematicconsumer]
- Refactor docker. [Hiddify]
- Refactor docker. [Hiddify]
- Merge pull request #30 from real-alchemist/main. [Hiddify]

  add dockerfile
- Add dockerfile. [real-alchemist]


v0.17.8 (2024-03-10)
--------------------

Fix
~~~
- Hysteria link. [Hiddify]

Other
~~~~~
- Release: version 0.17.8. [Hiddify]


v0.17.7 (2024-03-10)
--------------------

Fix
~~~
- Typo. [Hiddify]

Other
~~~~~
- Release: version 0.17.7. [Hiddify]
- Allow webui only if AllowConnectionFromLAN. [Hiddify]
- Release: version 0.17.7. [Hiddify]


v0.17.6 (2024-03-10)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add useragent. [Hiddify]

Fix
~~~
- Warp setting. [Hiddify]

Other
~~~~~
- Release: version 0.17.6. [Hiddify]


v0.17.4 (2024-03-10)
--------------------
- Release: version 0.17.4. [Hiddify]
- Update ray2sing. [Hiddify]


v0.17.1 (2024-03-10)
--------------------

Fix
~~~
- Libcore linux amd64. [Hiddify]
- Linux lib path. [Hiddify]

Other
~~~~~
- Release: version 0.17.1. [Hiddify]


v0.17.0 (2024-03-09)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add all linux support. [Hiddify]
- Add cli interface with basic webui. [Hiddify]
- Add hiddifyrpc. [Hiddify]

Fix
~~~
- Path. [Hiddify]
- Path issue in download and upload artificat. [Hiddify]
- Conflict in upload artificat. [Hiddify]
- Duplicate file name. [Hiddify]
- Bugs and issues. [Hiddify]
- Build issue. [Hiddify]
- Build issue. [Hiddify]

Other
~~~~~
- Release: version 0.17.0. [Hiddify]
- Release: version 0.17.0. [Hiddify]
- Release: version 0.17.0. [Hiddify]
- Disable cgo for cli only build. [Hiddify]
- Make release name uniform, use no so for cli only builds. [Hiddify]
- Release: version 0.17.0. [Hiddify]
- Update to singbox 1.8.8. [Hiddify]
- Merge. [Hiddify]
- Refactor options. [problematicconsumer]
- Fix json keys. [problematicconsumer]
- Add dynamic port. [Hiddify]
- Update to singbox 1.8.7. [Hiddify]


v0.16.8 (2024-02-27)
--------------------
- Release: version 0.16.8. [Hiddify]
- Enable windows service again due to resolution of False Positive in
  windows defender. [Hiddify]


v0.16.7 (2024-02-24)
--------------------
- Release: version 0.16.7. [Hiddify]
- Disable windows service due to False Positive in Anti virus. [Hiddify]


v0.16.4 (2024-02-22)
--------------------
- Release: version 0.16.4. [Hiddify]
- Make up and down wireguard only with real event. [Hiddify]


v0.16.1 (2024-02-22)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add better support for network change! now warp will be reconnected
  after network change. [Hiddify]
- Add early support for. [Hiddify]

Changes
~~~~~~~
- Add more logs, add ip selector. [Hiddify]

Fix
~~~
- Final resolution to network change issue. [Hiddify]
- Change network issue. [Hiddify]
- Warp configs, add warp delay, fix network switch. [Hiddify]
- Bug in gomobile. [Hiddify]

Other
~~~~~
- Release: version 0.16.1. [Hiddify]
- Fix netswitch. [Hiddify]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next-core.
  [Hiddify]
- Change warp generation. [problematicconsumer]
- Add more logs. [Hiddify]
- Add more logs. [Hiddify]
- Add more logs. [Hiddify]


v0.16.0 (2024-02-18)
--------------------
- Release: version 0.16.0. [problematicconsumer]
- Add syncthing ignore. [problematicconsumer]
- Add warp account methods. [problematicconsumer]


v0.15.15 (2024-02-16)
---------------------

Changes
~~~~~~~
- Add some logs for interface change listener. [Hiddify]

Fix
~~~
- Bypass lan. [Hiddify]

Other
~~~~~
- Release: version 0.15.15. [Hiddify]
- Add more logs. [Hiddify]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next-core.
  [Hiddify]
- Change interval type. [problematicconsumer]


v0.15.12 (2024-02-15)
---------------------
- Release: version 0.15.12. [Hiddify]
- Release: version 0.5.12. [Hiddify]
- Fix config orders. [Hiddify]


v0.15.11 (2024-02-15)
---------------------
- Release: version 0.15.11. [Hiddify]


v0.15.10 (2024-02-15)
---------------------
- Release: version 0.15.10. [Hiddify]
- Add support for regenrate config, make parallel call for warp config.
  [Hiddify]


v0.15.0 (2024-02-14)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Filter tags includes §hide§ for example for detour. [Hiddify]
- Add vpn service mode as seperated option, fix crash of wireguard in
  wireguard and more stable wireguard. [Hiddify]
- Add fallback for commander if not working as a service. [Hiddify]
- Configurable warp noise parameters, fix stopping issues. [Hiddify]
- Retest proxies on 10 Failure (may cause too much battery usage)
  [Hiddify]
- Add more checks in the input json. [Hiddify]
- Add delay 65535 when node is unavilable. [Hiddify]

Fix
~~~
- Bug in linux. [Hiddify]
- MTU. [Hiddify]
- Fragment. [Hiddify]
- Multi receiver of command client issue. [Hiddify]
- Bug and redundant chacks. [Hiddify]
- Changedir, new: add support of partial singbox configs. [Hiddify]

Other
~~~~~
- Release: version 0.15.0. [Hiddify]
- Add auto recovery, send group with their active profiles, make warp
  more robust thanks to uoosef, support multiple receiver for command
  group. [Hiddify]
- Use random warp ip if it can not be resolved. [Hiddify]
- Do prestart dns checkings 10 times faster in parallel. [Hiddify]
- Update go.sum. [Hiddify]
- Create CONTRIBUTING.md. [Hiddify]


v0.14.2 (2024-02-09)
--------------------

Fix
~~~
- Bug. [Hiddify]

Other
~~~~~
- Release: version 0.14.2. [Hiddify]


v0.14.1 (2024-02-09)
--------------------

Fix
~~~
- Appimage admin service bug. [Hiddify-com]
- Linux make HiddifyService bug. [Hiddify]

Other
~~~~~
- Release: version 0.14.1. [Hiddify]


v0.14.0 (2024-02-08)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add CommandGroupInfoOnly. [Hiddify]
- Move running admin service to core. [Hiddify]
- Add cmd.sh to use a same tags with production. [Hiddify]
- Make tunnel service working. [Hiddify]
- Add chain support & fix warp bug. [Hiddify]
- Add static ip resolver. [Hiddify]
- Add default dns with fragment in doh. [Hiddify]
- Add tunnel service. [Hiddify]

Changes
~~~~~~~
- Change name of service to HiddifyService. [Hiddify]
- Activate tunnel service only in windows and linux. [Hiddify]
- Ubuntu image to 20.04 for better compatibility. [Hiddify]
- Release format to hiddify-core-platfrom. [Hiddify]

Fix
~~~
- Close box service in case of exception, use source is private and
  disallow make in windows. [Hiddify]
- Bug of group only info which only zero and 1 group exists. [Hiddify]
- Update wireguard imports. [Hiddify]
- Unexpected warp exit! [Hiddify]
- Compile issue in linux. [Hiddify]
- Bug in release due to libcore.dll path. [Hiddify]
- Release bug. [Hiddify]
- More release bug. [Hiddify]
- Release bug. [Hiddify]
- Release bug. [Hiddify]
- Panic in singbox. [Hiddify]
- Bug in padding. [Hiddify]

Other
~~~~~
- Release: version 0.14.0. [Hiddify]
- Remove dependency to psiphon which use go1.20. [Hiddify]
- Change to Stop State in case of an error occure. fix connection bug.
  [Hiddify]
- Merge pull request #19 from omid-the-great/main. [Hiddify]

  Chnage repository language to golang
- Improve: Undetectable dart api. [Omid The Great]
- Add internal build cli. [problematicconsumer]
- Change config options structure. [problematicconsumer]
- Change config builder using constant tag names. [problematicconsumer]
- Update sing. [Hiddify]
- Merge. [Hiddify]
- Merge. [Hiddify]
- Merge pull request #17 from omid-the-great/main. [Hiddify]

  add web_service for tunnel start/stop
- Add certification generator to cli. [Omid The Great]
- . [Omid The Great]
- Include tls fragment only to gRPC and WS. [Hiddify]
- Remove extra settings that may create some issues. [Hiddify]


v0.13.1 (2024-01-26)
--------------------
- Release: version 0.13.1. [Hiddify]
- Fix bug in: fragment. [Hiddify]


v0.13.0 (2024-01-26)
--------------------
- Release: version 0.13.0. [Hiddify]
- Update to singbox1.8.4, fix vless http crash. [Hiddify]


v0.12.8 (2024-01-26)
--------------------
- Release: version 0.12.8. [Hiddify]


v0.12.7 (2024-01-26)
--------------------
- Release: version 0.12.7. [Hiddify]


v0.12.6 (2024-01-26)
--------------------
- Release: version 0.12.6. [Hiddify]


v0.12.5 (2024-01-26)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add auto warp. [Hiddify]
- Add auto warp option. [Hiddify]

Other
~~~~~
- Release: version 0.12.5. [Hiddify]


v0.12.2 (2024-01-26)
--------------------
- Release: version 0.12.2. [Hiddify]
- Temporary fix: @consumer need resolution. [Hiddify]


v0.12.1 (2024-01-25)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add warp option. [Hiddify]
- Add warp config. [Hiddify]
- Add tls tricks only to tls configs. [Hiddify]

Fix
~~~
- Bug. [Hiddify]
- Bugs. [Hiddify]
- Warp. [Hiddify]

Other
~~~~~
- Release: version 0.12.1. [Hiddify]
- Release: version 0.12.0. [Hiddify]
- Speed up ping. [Hiddify]
- Merge pull request #15 from 83hd4d/dev. [Hiddify]

  Fix issues and Add features
- Update outbound.go. [Hiddify]
- Fix service.go to work with singbox 1.8.2 Drop deprecated feautre
  (Clash API: cache_file and store_selected) Add feature (Cache File:
  path) Add new idle_timeout field for URLTest outbound Refactor
  outbound.go Add feature to omit TLSTricks and Fragment on VLESS
  Reality configs. [83hd4d]
- Update to singbox 1.8.2. [Hiddify]
- Update to singbox 1.8.2. [Hiddify]


v0.14.20 (2024-01-21)
---------------------
- Release: version 0.14.20. [Hiddify]
- Update feature_request.yaml. [Hiddify]
- Update bug_report.yaml. [Hiddify]


v0.11.2 (2024-01-21)
--------------------

Fix
~~~
- Make. [Hiddify]

Other
~~~~~
- Release: version 0.11.2. [Hiddify]
- Fix json parser for files with comment. [problematicconsumer]
- Add mux. [problematicconsumer]
- Change builder. [problematicconsumer]
- Change outbound patch. [problematicconsumer]
- Merge branch 'main' [problematicconsumer]
- Revert changes for swift. [Hiddify]


v0.14.11 (2024-01-20)
---------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add deb and rpm build. [Hiddify]

Fix
~~~
- Versioning issue in ios singbox platform extension. [Hiddify]
- Release bug. [Hiddify]
- Release bug. [Hiddify]
- Build linux. [Hiddify]
- Stats bug in iOS. [Hiddify]
- Some bugs in ios. [hiddify]

Other
~~~~~
- Release: version 0.14.11. [Hiddify]
- Merge pull request #351 from amirsaam/main. [Hiddify]

  use universal bundleid from base.xconfig
- Use universal bundleid from base.xconfig. [Amir Mohammadi]
- Merge pull request #350 from amirsaam/main. [Hiddify]

  ios log handler base functionality
- Log handler base functionality. [Amir Mohammadi]

  + fix makefile ios-temp-prepare upgrading pub
  + remove tvOS from libcore local spm
  +
- Add mux options. [problematicconsumer]
- Add mux. [problematicconsumer]
- Update release_message.md. [lymanjre]
- Update build.yml. [Hiddify]
- Update changelog. [problematicconsumer]
- Update readme. [problematicconsumer]
- Fix ios stats. [problematicconsumer]
- Add reset tunnel option on ios. [problematicconsumer]
- Update build.yml. [Hiddify]
- Fix release. [Hiddify]
- Fix release. [Hiddify]
- FIX: RELEASE BUG. [Hiddify]
- Fix release bug in macos. [Hiddify]
- Update build.yml. [Hiddify]
- Update build.yml. [Hiddify]
- Update build.yml. [Hiddify]
- Update dependencies. [problematicconsumer]
- Fix not releasing linux packages. [Hiddify]
- Merge pull request #347 from amirsaam/main. [Hiddify]

  fix connection bug after bundle update
- Fix connection bug after bundle update. [Amir Mohammadi]
- Merge pull request #345 from amirsaam/main. [Hiddify]

  update to latest itunes connect
- Update to latest itunes connect. [Amir Mohammadi]
- Revert changes for swift package. [Hiddify]
- Merge pull request #344 from amirsaam/main. [Hiddify]

  switch to local spm to load libcore
- Merge branch 'main' of https://github.com/amirsaam/hiddify-next. [Amir
  Mohammadi]
- Merge branch 'hiddify:main' into main. [Amir Mohammadi]
- Remove tvOS in singbox target. [Amir Mohammadi]
- Remove tvOS, previously added apple vision for ipad. [Amir Mohammadi]
- Handle xcode crash. [Amir Mohammadi]
- Switch to local spm. [Amir Mohammadi]
- Fix make ios. [Hiddify]
- Release: version 0.14.1.dev. [Hiddify]
- Bumpcore version to v0.11. [Hiddify]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Merge pull request #343 from amirsaam/main. [Hiddify]

  url scheme +  target dependency + general update
- Merge branch 'hiddify:main' into main. [Amir Mohammadi]
- Add url scheme. [Amir Mohammadi]
- Update Package.resolved. [Amir Mohammadi]
- Target dependancy + pod update, package resolve. [Amir Mohammadi]
- Remove hiddify://import/ from export option. [Hiddify]
- Merge pull request #342 from amirsaam/main. [Hiddify]

  getting libcore from spm, adding landscape mode
- Merge branch 'main' of https://github.com/amirsaam/hiddify-next. [Amir
  Mohammadi]
- Delete pubspec.lock. [Hiddify]
- Revert some changers. [Amir Mohammadi]

  This reverts some of commit dde7c2419a12e0f36976f4c0ff8e66d882ec62ac.
- Update pod, getting libcore from spm, adding landscape mode. [Amir
  Mohammadi]
- Change profile options modal. [problematicconsumer]
- Fix infinite sub expire date (#334) [Hiddify, Pavel Volkov,
  problematicconsumer]

  * Fix infinite sub expire date

  * fix expire

  * fix build

  * refactor

  * make it better readable

  * Fix infinite sub

  * Add test for infinite sub

  ---------
- Fix fragment bugs. [problematicconsumer]
- Merge pull request #340 from amirsaam/main. [Hiddify]

  fix ui not showing connected after relaunch
- Fix ui not showing connected after relaunch. [Amir Mohammadi]
- Merge pull request #338 from amirsaam/main. [Hiddify]

  add push notification entitlement
- Merge branch 'main' of https://github.com/amirsaam/hiddify-next. [Amir
  Mohammadi]
- Add config export on ios. [problematicconsumer]
- Fix ios connection status on app restart. [problematicconsumer]
- Add push notification entitlement. [Amir Mohammadi]
- Fix attempt. [problematicconsumer]
- Fix. [problematicconsumer]
- Fix ci again. [problematicconsumer]
- Fix ci tag matching. [problematicconsumer]
- Fix ci. [problematicconsumer]
- Release: version 0.14.0.dev. [problematicconsumer]
- Change logger to print in console. [problematicconsumer]
- Change routing assets order. [problematicconsumer]
- Change options description. [problematicconsumer]
- Fix ci tag pattern. [problematicconsumer]
- Fix ci. [problematicconsumer]
- Change workflows. [problematicconsumer]
- Add missing es translations. [problematicconsumer]
- Inlang: update translations. [AvatarStark]
- Fix infinite sub traffic. [problematicconsumer]
- Fix bugs. [problematicconsumer]
- Fix modal text alignment. [problematicconsumer]
- Merge pull request #329 from amirsaam/newMain. [Hiddify]

  revert landscape mode
- Revert landscape mode. [Amir Mohammadi]
- Merge pull request #328 from amirsaam/main. [Hiddify]

  remove unnecessary force unwrap, libcore linking add landscape mode
- Remove unnecessary force unwrap, libcore linking add landscape mode,
  [Amir Mohammadi]
- Change ios method error handling. [problematicconsumer]
- Fix bugs. [problematicconsumer]
- Remove custom_lint. [problematicconsumer]
- Add vscode launch config macos designed for ipad.
  [problematicconsumer]
- Fix ios flutter plugins. [problematicconsumer]
- Fix ios core name. [problematicconsumer]
- Merge pull request #323 from amirsaam/main. [Hiddify]

  better fix for vpn connecting
- Better fix for vpn connecting. [Amir Mohammadi]
- Merge pull request #321 from amirsaam/main. [Hiddify]

  match exportOptions identifiers with project
- Fixing not connecting to vpn. [Amir Mohammadi]
- Match exportOptions identifiers with project. [Amir Mohammadi]
- Merge pull request #319 from amirsaam/main. [Hiddify]

  fix vpn profile not being created + changing run to release
- Fix vpn profile not being created + changing run to release. [Amir
  Mohammadi]
- Merge pull request #318 from amirsaam/main. [Hiddify]

  ios fix?
- Ios fix? [Amir Mohammadi]
- Fix build. [problematicconsumer]
- Fix windows deep link. [problematicconsumer]
- Merge pull request #316 from amirsaam/main. [Hiddify]

  Update pubspec.lock
- Update pubspec.lock. [Amir Mohammadi]
- Merge pull request #315 from amirsaam/main. [Hiddify]

  add back cupertino_http
- Add back cupertino_http. [Amir Mohammadi]
- Update. [hiddify]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [hiddify]
- Update appcast. [problematicconsumer]


v0.11.1 (2024-01-17)
--------------------
- Change config parser. [problematicconsumer]
- Change gitignore. [problematicconsumer]
- Update Package.swift. [Hiddify]


v0.11.0 (2024-01-17)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add support for mux from sublink. [Hiddify]
- Add sha256 to github action for ios. [Hiddify]
- Update plist for ios. [Hiddify]

Fix
~~~
- Disabled padding. [Hiddify]
- Bug in checksum. [Hiddify]
- Typo. [Hiddify]
- Singbox fragment issue. [Hiddify]
- Bug. [Hiddify]

Other
~~~~~
- Release: version 0.11.0. [Hiddify]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next-core.
  [Hiddify]
- Merge pull request #14 from amirsaam/main. [Hiddify]

  fix checksum
- Fix checksum. [Amir Mohammadi]
- Merge pull request #13 from amirsaam/main. [Hiddify]

  fix typo in spm
- Update Package.swift. [Amir Mohammadi]
- Update. [Hiddify]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next-core.
  [Hiddify]
- Update Package.swift. [Hiddify]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next-core.
  [Hiddify]
- Merge pull request #12 from amirsaam/main. [Hiddify]

  fix current spm
- Resolve. [Amir Mohammadi]
- Fix current spm. [Amir Mohammadi]
- Better manage configs. [Hiddify]
- Force json as singbox config. [Hiddify]
- Merge pull request #11 from amirsaam/main. [Hiddify]

  Switch to SPM from Pod
- Switch to SPM from Pod. [Amir Mohammadi]
- Update release.yml. [Hiddify]
- Merge pull request #10 from amirsaam/main. [Hiddify]

  missed the "v" in generated link
- Update Libcore.podspec. [Amir Mohammadi]
- Merge pull request #9 from amirsaam/main. [Hiddify]

  another try to fix podspec
- Update Libcore.podspec. [Amir Mohammadi]
- Update Libcore.podspec. [Amir Mohammadi]
- Merge pull request #8 from amirsaam/main. [Hiddify]

  fix podspec?
- Update Libcore.podspec. [Amir Mohammadi]
- Fix podspec? [Amir Mohammadi]
- Add default padding mode. [problematicconsumer]
- Update Libcore.podspec. [Hiddify]
- Fix tls tricks. [problematicconsumer]
- Change build cli. [problematicconsumer]
- Add parse cli. [problematicconsumer]
- Refactor shared. [problematicconsumer]
- Possible bubg resolving of fragment. [Hiddify]
- Add check config cmd. [problematicconsumer]
- Add default config options. [problematicconsumer]
- Bump go version. [problematicconsumer]
- Update podspec. [Hiddify]
- Update pod spec. [Hiddify]
- Update podspec. [Hiddify]
- Update podspec. [Hiddify]
- Update podspec. [Hiddify]


v0.13.6 (2024-01-07)
--------------------
- Release: version 0.13.6. [problematicconsumer]
- Fix build. [problematicconsumer]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [hiddify]
- Release: version 0.13.5.dev. [problematicconsumer]
- Fix qr scanner links. [problematicconsumer]
- Update changelog. [problematicconsumer]
- Update core (sing-box v1.7.8) [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Remove unused dependencies. [problematicconsumer]
- Refactor service wrappers. [problematicconsumer]
- Update. [hiddify]
- Update ios. [hiddify]
- Change default connection test url. [problematicconsumer]
- Fix android service mode switch. [problematicconsumer]
- Add profile fetch cancel. [problematicconsumer]
- Release: version v0.13.4.dev. [problematicconsumer]
- Add update all subscriptions. [problematicconsumer]
- Fix profile update service. [problematicconsumer]
- Inlang: update translations. [huajizhige]
- Change app http client. [problematicconsumer]
- Release: version 0.13.3.dev. [problematicconsumer]
- Inlang: update translations. [wujiahao15]
- Fix bugs. [problematicconsumer]
- Add experimental flag to new config options. [problematicconsumer]
- Add connection from lan option. [problematicconsumer]
- Add dns routing option. [problematicconsumer]
- Add bypass lan option. [problematicconsumer]
- Fix profile edit with new url. [problematicconsumer]
- Change tls tricks settings section name. [problematicconsumer]
- Release: version 0.13.2.dev. [problematicconsumer]
- Fix db migration bug. [problematicconsumer]
- Bump version. [problematicconsumer]
- Release: version 0.13.1.dev. [problematicconsumer]
- Fix minor bugs. [problematicconsumer]
- Remove desktop auto connect. [problematicconsumer]
- Add experimental feature notice. [problematicconsumer]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Fix multi instance on windows. [problematicconsumer]
- Inlang: update translations. [huajizhige]
- Inlang: update translations. [huajizhige]
- Update README_cn.md. [wldjdjsks]
- Update README_cn.md. [wldjdjsks]

  Some proxy software such as clash do not have official Chinese names and use English by default.
- Add experimental flag in settings ui. [problematicconsumer]
- Fix inlang setup. [problematicconsumer]
- Release: version 0.13.0 dev. [problematicconsumer]
- Remove robocopy. [problematicconsumer]
- Fix build. [problematicconsumer]
- Fix windows portable again. [problematicconsumer]
- Update changelog. [problematicconsumer]
- Add android high refresh rate support. [problematicconsumer]
- Refactor desktop window management and tray. [problematicconsumer]
- Fix macOS restore from dock. [problematicconsumer]
- Add desktop shortcuts. [problematicconsumer]


v0.10.0 (2024-01-07)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add podspec in make file. [Hiddify]

Other
~~~~~
- Release: version 0.10.0. [problematicconsumer]
- Update release.yml. [Hiddify]
- Update dependencies (sing-box v1.7.8) [problematicconsumer]
- Fix build. [problematicconsumer]
- Add allow connection from lan. [problematicconsumer]
- Add dns routing option. [problematicconsumer]
- Update release.yml. [Hiddify]
- Create Libcore.podspec. [Hiddify]


v0.12.3 (2023-12-28)
--------------------

Changes
~~~~~~~
- Fix inconsistent channel naming. [Hiddify]

Fix
~~~
- Set codec for stream handlers. [hiddify]
- Ios launch bug. [hiddify]

Other
~~~~~
- Release: version 0.12.3. [problematicconsumer]
- Add Afghanistan region. [problematicconsumer]
- Fix packaging bug. [problematicconsumer]
- Fix windows packaging. [problematicconsumer]
- Fix bugs. [problematicconsumer]
- Change minimum macos version in docs. [problematicconsumer]
- Add version to desktop window. [problematicconsumer]
- [fix]: SettingsPickerDialog pop exception. [Ray]
- Update ios. [hiddify]
- Ios: add /platform event channel. [hiddify]
- Feat: Added stats stream for ios. [hiddify]
- Feat: Added stats stream for ios. [hiddify]
- Update ios. [hiddify]
- Update ios. [hiddify]
- Update ios. [hiddify]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [hiddify]
- Release: version 0.12.2. [problematicconsumer]
- Remove native http client (temporarily) [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Update core (sing-box v1.7.6) [problematicconsumer]
- Fix bugs. [problematicconsumer]
- Ios update. [hiddify]
- Update core (sing-box v1.7.5) [problematicconsumer]
- Change initialization and logging. [problematicconsumer]
- Release: version 0.12.1. [problematicconsumer]
- Fix preferences initialization error. [problematicconsumer]
- Bump android sdk version. [problematicconsumer]
- Fix android service mode. [problematicconsumer]
- Change privacy policy url. [problematicconsumer]
- Update appcast. [problematicconsumer]


v0.9.2 (2023-12-23)
-------------------
- Update sing-box version 1.7.6. [problematicconsumer]


v0.9.1 (2023-12-22)
-------------------
- Update singbox version 1.7.5. [problematicconsumer]
- Update gomobile. [problematicconsumer]


v0.12.0 (2023-12-20)
--------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add support for hysteria and wg. [Hiddify]
- Add user-agent like clash sing-box for better compatibility. [Hiddify]
- Send all releases to beta by default. [Hiddify]
- Add ic_launcher for android tv. [Hiddify]
- Publish dev release to seperate channel. [Hiddify]
- Add winget. [Hiddify]
- Add prepare to make file. [Hiddify]
- Add ios core library to the project. [Hiddify]

Fix
~~~
- Bug in  windows portable. [Hiddify]
- Linux parse. [Hiddify]
- Build-linux-libs. [Aloxaf]
- Build. [Hiddify]
- Naming issue. [Hiddify]
- Winget release. [Hiddify]
- Action version. [Hiddify]
- Winget publish. [Hiddify]
- Build error. [Hiddify]
- No commit message. [Hiddify]
- Build. [Hiddify]
- Bug. [Hiddify]
- Build. [Hiddify]
- Distutils. [Hiddify]
- No commit message. [Hiddify]
- Ipa. [Hiddify]

Other
~~~~~
- Release: version 0.12.0. [problematicconsumer]
- Add hiddify/iimport schema. [Hiddify]
- Fix chinese inlang url. [problematicconsumer]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update changelog. [problematicconsumer]
- Change memory limit on desktop. [problematicconsumer]
- Remove locale name provider. [problematicconsumer]
- Fix service mode. [problematicconsumer]
- Add android dynamic notification. [problematicconsumer]
- Add android stats channel. [problematicconsumer]
- Fix translation generator. [problematicconsumer]
- Add config option reset. [problematicconsumer]
- Add missing routing asset warning. [problematicconsumer]
- Fix text input traversal. [problematicconsumer]
- Add basic d-pad support. [problematicconsumer]
- Fix tray initialization bug. [problematicconsumer]
- Update LICENSE.md. [Hiddify]
- Update LICENSE.md. [Hiddify]
- Update LICENSE.md. [Hiddify]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README.md. [lymanjre]
- Add preferences migration. [problematicconsumer]
- Fix tray behavior. [problematicconsumer]
- Fix intro routing bug. [problematicconsumer]
- Fix macos build. [problematicconsumer]
- Fix macos name. [problematicconsumer]
- Fix macos icon. [problematicconsumer]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update ios. [hiddify]
- Update ios. [hiddify]
- Update ios. [hiddify]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [hiddify]
- Fix build. [problematicconsumer]
- Change entrypoint. [problematicconsumer]
- Add TLS trick config options. [problematicconsumer]
- Update ios. [hiddify]
- Update platform interface. [hiddify]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [hiddify]
- Update dev-i.yml. [Hiddify]
- Update dev-i.yml. [Hiddify]
- Update pubspec.yaml. [Hiddify]
- Create dev-i.yml. [Hiddify]
- Update changelog. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Update core (singbox v1.7) [problematicconsumer]
- Fix status mapper. [problematicconsumer]
- Refactor. [problematicconsumer]
- Refactor logs. [problematicconsumer]
- Remove unused clash api. [problematicconsumer]
- Update core (singbox 1.7.0-rc.2) [problematicconsumer]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Refactor router. [problematicconsumer]
- Refactor profiles. [problematicconsumer]
- Update changelog. [problematicconsumer]
- Fix chinese typography bug. [problematicconsumer]
- Add soffchen geo assets. [problematicconsumer]
- Refactor geo assets. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Bump ci sdk version. [problematicconsumer]
- Bump sdk version. [problematicconsumer]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Update appcast. [problematicconsumer]
- Merge pull request #189 from jomertix/main. [Hiddify]

  Update ru strings
- Nothing changed strings_tr.i18n.json. [jomertix]
- Nothing changed strings_fa.i18n.json. [jomertix]
- Inlang: update translations. [jomertix]
- Inlang: update translations. [jomertix]
- Release: version 0.11.1. [problematicconsumer]
- Fix android manifest. [problematicconsumer]
- Fix documentation. [problematicconsumer]
- Update release_message.md. [lymanjre]
- Release: version 0.11.0. [problematicconsumer]
- Change default direct dns. [problematicconsumer]
- Revert "new: add ic_launcher for android tv" [problematicconsumer]

  This reverts commit 49bb62c8289d0885a762e01b7f0785690a7d3af7.
- Change ir region rules. [problematicconsumer]
- Release: version 0.10.10.dev. [problematicconsumer]
- Merge pull request #179 from betaxab/main. [Hiddify]

  Update translations
- Inlang: update translations. [betaxab]
- Add recommended geo assets. [problematicconsumer]
- Add error handling for geo assets. [problematicconsumer]
- Fix build. [problematicconsumer]
- Add geo assets settings. [problematicconsumer]
- Fix bug in strings_tr.i18n.json. [Hiddify]
- Merge pull request #173 from hasankarli/main. [Hiddify]

  Update Turkish translations
- Inlang: update translations. [hasankarli]
- Merge pull request #169 from solokot/main. [Hiddify]

  Update Russian translation
- Merge branch 'main' into main. [Hiddify]
- Merge pull request #168 from jomertix/main. [Hiddify]

  inlang: update translations
- Inlang: update translations. [jomertix]
- Merge pull request #172 from Locas56227/main. [Hiddify]

  Fix and improve Chinese README
- Fix and improve Chinese README. [Locas]
- Update build.yml. [Hiddify]
- Update appcast. [problematicconsumer]
- Release: version 0.10.9.dev. [problematicconsumer]
- Add navigation to system tray. [problematicconsumer]
- Update Russian translation. [solokot]

  and partially revert ugly inlang changes
- Change http adapter. [problematicconsumer]
- Add independent dns cache option. [problematicconsumer]
- Fix bottom navigation bar accessibility. [problematicconsumer]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Merge pull request #165 from huajizhige/main. [Hiddify]

  Improve translation
- Inlang: update translations. [huajizhige]
- Inlang: update translations. [huajizhige]
- Inlang: update translations. [huajizhige]
- Inlang: update translations. [huajizhige]
- Update appcast. [problematicconsumer]
- Release: version 0.10.8.dev. [problematicconsumer]
- Fix release command. [problematicconsumer]
- Add subscription qr code share. [problematicconsumer]
- Improve qr code scanner ux. [problematicconsumer]
- Fix code typo. [problematicconsumer]
- Ci: ignore appcast. [problematicconsumer]
- Merge pull request #164 from jomertix/main. [Hiddify]

  Update ru string
- Update strings_ru.i18n.json. [jomertix]

  Fix translation
- Update strings_ru.i18n.json. [jomertix]

  Fix translate
- Merge pull request #162 from solokot/main. [Hiddify]

  Update strings_ru
- Update strings_ru. [solokot]

  Fix google translate
- Merge pull request #161 from Aloxaf/Aloxaf-patch-1. [Hiddify]

  fix: build-linux-libs
- Add sub link share. [problematicconsumer]
- Fix bootstrap bug. [problematicconsumer]
- Add proxy tag dialog. [problematicconsumer]
- Add export config to clipboard. [problematicconsumer]
- Update. [hiddify]
- Add geoassessts to makefile prepare. [hiddify]
- Merge pull request #155 from solokot/main. [Hiddify]

  Update strings_ru
- Update strings_ru. [solokot]
- Add service mode and strict route. [problematicconsumer]
- Add basic privilege check. [problematicconsumer]
- Fix ui bugs. [problematicconsumer]
- Remove unnecessary preferences. [problematicconsumer]
- Fix config preferences. [problematicconsumer]
- Update changelog. [problematicconsumer]
- Update core to v0.8.0. [problematicconsumer]
- Fix manual update checker. [problematicconsumer]
- Fix logs page scroll. [problematicconsumer]
- Fix android service restart. [problematicconsumer]
- Fix android service revoke. [problematicconsumer]
- Change toast. [problematicconsumer]
- Fix linting and cleanup. [problematicconsumer]
- Remove execute config as is. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Update README_cn.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Release: version 0.10.7.dev. [Hiddify]
- Release: version 0.10.6.dev. [Hiddify]
- Release: version 0.10.5.dev. [Hiddify]
- Release: version 0.10.4.dev. [Hiddify]
- Release: version 0.10.3.dev. [Hiddify]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Merge pull request #138 from huajizhige/main. [Hiddify]

  inlang: update translations
- Inlang: update translations. [huajizhige]
- Release: version 0.10.2.dev. [Hiddify]
- Release: version 0.10.1.dev. [Hiddify]
- Update. [Hiddify]
- Fix. [Hiddify]
- Fix. [Hiddify]
- Test. [Hiddify]
- Merge pull request #137 from huajizhige/patch-1. [Hiddify]

  Update README_cn.md
- Update README_cn.md. [wldjdjsks]

  Improve translation
- Update README_cn.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Fix. [Hiddify]
- Update. [Hiddify]
- Fix. [Hiddify]
- Fix build. [Hiddify]
- Add distutils. [Hiddify]
- Improve Android TV. [Hiddify]
- Update. [Hiddify]
- Add. [Hiddify]
- Fix appcast url. [problematicconsumer]
- Add appcast. [problematicconsumer]
- Add auto connect on start. [problematicconsumer]
- Merge pull request #123 from Nyar233/main. [Hiddify]

  Update translations
- Inlang: update translations. [Nyar233]
- Update release_message.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Merge pull request #115 from solokot/main. [Hiddify]

  Update Russian: fix google translate
- Update Russian: fix google translate. [solokot]
- Merge pull request #113 from Nyar233/main. [Hiddify]

  inlang: update translations
- Inlang: update translations. [Nyar233]
- Inlang: update translations. [Nyar233]
- Inlang: update translations. [Nyar233]
- Inlang: update translations. [Nyar233]
- Inlang: update translations. [Nyar233]
- Inlang: update translations. [Nyar233]
- Inlang: update translations. [Nyar233]
- Inlang: update translations. [Nyar233]
- Change system tray options. [problematicconsumer]
- Add core mode. [problematicconsumer]
- Add sidebar stats for large screens. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Change router for different screen size. [problematicconsumer]
- Merge pull request #108 from Hiiirad/patch-1. [Hiddify]

  Update auto_translator.py to fix the Path Traversal Vulnerability
- Update auto_translator.py to fix the Path Traversal Vulnerability.
  [Hirad Rasoolinejad]
- Release: version 0.10.0. [problematicconsumer]
- Remove reconnect on auto profile update. [problematicconsumer]
- Update changelog. [problematicconsumer]
- Add selected tag for selector outbounds. [problematicconsumer]
- Add core debug flag. [problematicconsumer]
- Add url test delay color. [problematicconsumer]
- Change info logs. [problematicconsumer]
- Delete .github/help/linux/آموزش هیدیفای‌نکست فارسی لینوکس.desktop.
  [Hiddify]
- Delete .github/help/mac-windows/آموزش هیدیفای‌نکست فارسی.url.
  [Hiddify]
- Update dependencies. [problematicconsumer]
- Change pre release update checking off. [problematicconsumer]
- Add terms and privacy to about page. [problematicconsumer]
- Add memory limit option. [problematicconsumer]
- Change directory management. [problematicconsumer]
- Comment ios. [Hiddify]
- Change app id. [Hiddify]
- Merge pull request #98 from GFWFighter/main. [Hiddify]

  Initial iOS version
- Merge pull request #1 from GFWFighter/ios. [GFWFighter]

  iOS
- Merge branch 'main' into ios. [GFWFighter]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Merge pull request #95 from solokot/main. [Hiddify]

  Update Russian
- Update Russian. [solokot]

  Mainly fix google translate of  new worlds
- Change logging. [problematicconsumer]
- Change changelog workflow. [problematicconsumer]
- Add russia region. [problematicconsumer]
- Change theme prefs. [problematicconsumer]
- Merge pull request #90 from solokot/main. [Hiddify]

  Russian translation: fix some mistakes
- Russian translation: fix some mistakes. [solokot]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Add rules. [problematicconsumer]
- Update LICENSE.md. [Hiddify]
- Inlang: update translations. [hiddify-com]
- Merge pull request #85 from leic4u/main. [Hiddify]

  Update README_cn.md
- Update README_cn.md. [leic4u]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Add inlang translations. [Hiddify]
- Add inlang project and remove localize. [Hiddify]
- Merge pull request #82 from Iam54r1n4/main. [Hiddify]

  add inlang translator
- Update: fr_FR.json. [Sarina]
- Add: french language. [Sarina]
- Add: inlang translation files(incomplete) [Sarina]
- Add: setup inlang translation. [Sarina]
- Merge pull request #74 from lifeindarkside/patch-1. [Hiddify]

  Update strings_ru.i18n.json
- Update strings_ru.i18n.json. [Elshad Guseynov]

  Update some wrong interpretation
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README.md. [lymanjre]
- First working version. [GFWFighter]
- Underlying VPN Logic. [GFWFighter]
- Initialize Packet Tunnel + Config. [GFWFighter]
- Update Tutorial_For_HiddifyNext_Linux.desktop. [lymanjre]
- Update Tutorial_For_HiddifyNext.url. [lymanjre]
- Update آموزش هیدیفای‌نکست فارسی.url. [lymanjre]
- Update آموزش هیدیفای‌نکست فارسی لینوکس.desktop. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Release: version 0.9.2. [problematicconsumer]
- Fix ndk setup. [problematicconsumer]
- Fix android arm bug. [problematicconsumer]
- Release: version 0.9.1. [Hiddify]
- Update README_cn.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Delete docs/file. [lymanjre]
- Google play badge. [lymanjre]
- Delete docs/google-play-badge1.png. [lymanjre]
- Upload google play badge. [lymanjre]
- Create file. [lymanjre]
- Delete docs/google-play-badge.png. [lymanjre]
- Fix ci. [problematicconsumer]
- Change ndk setup. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Change desktop error handling. [problematicconsumer]
- Fix android bugs. [problematicconsumer]
- Update README.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Delete Russian_Flag.png. [lymanjre]
- Add Russian flag. [lymanjre]
- Delete docs/file. [lymanjre]
- Create README_ru.md. [lymanjre]
- Delete REAMME_ru.md. [lymanjre]
- Create REAMME_ru.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_cn.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update file. [lymanjre]
- Uplaod a badge for google play. [lymanjre]
- Delete google-play-badge.png. [lymanjre]
- Add files via upload. [lymanjre]
- Create file. [lymanjre]
- Delete docs/google-play-badge.png. [lymanjre]
- Delete google-play-badge.png. [lymanjre]
- Add files via upload. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Create Chinese README_cn.md. [lymanjre]
- Release: version 0.9.0. [problematicconsumer]


v0.9.0 (2023-12-03)
-------------------
- Add fragment options. [problematicconsumer]
- Fix tls tricks parser. [problematicconsumer]
- Add basic cli. [problematicconsumer]
- Add initial tls tricks. [problematicconsumer]


v0.8.4 (2023-12-01)
-------------------
- Update singbox version 1.7. [problematicconsumer]


v0.8.3 (2023-11-27)
-------------------
- Update dependencies. [problematicconsumer]


v0.8.2 (2023-11-17)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add turn server. [Hiddify]

Other
~~~~~
- Add geo asset path. [problematicconsumer]


v0.8.1 (2023-11-14)
-------------------
- Add independent dns cache option. [problematicconsumer]
- Update sing-box to 1.7.0-beta.1. [problematicconsumer]
- Add config export. [problematicconsumer]
- Add strict route option. [problematicconsumer]


v0.8.0 (2023-11-09)
-------------------

Fix
~~~
- Shadow socks links and update to singbox1.7.0.dev11. [Hiddify]


v0.7.0 (2023-10-27)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add ios build. [Hiddify]

Fix
~~~
- Ios release. [Hiddify]

Other
~~~~~
- Add with_grpc build tag. [problematicconsumer]
- Fix service restart. [problematicconsumer]
- Add debug logs. [problematicconsumer]
- Add start delay. [problematicconsumer]
- Add memory limit. [problematicconsumer]
- Fix build. [problematicconsumer]
- Update to singbox 1.6.rc1. [Hiddify]
- Merge pull request #2 from GFWFighter/fix-ios-name. [Hiddify]

  Added PRODUCT_NAME to use with ios build
- Added PRODUCT_NAME to use with ios build. [GFWFighter]
- Change logs and formatting. [problematicconsumer]
- Change logging flags. [problematicconsumer]
- Add fake dns. [problematicconsumer]
- Add routing rules. [problematicconsumer]
- Change android build tags to include debug info. [problematicconsumer]


v0.6.3 (2023-10-15)
-------------------

Fix
~~~
- Issue on arm32. [Hiddify]


v0.6.2 (2023-10-14)
-------------------
- Add panic recover to ffi. [problematicconsumer]


v0.8.12 (2023-10-13)
--------------------

Fix
~~~
- Typo. [Hiddify]
- Bug. [Hiddify]
- Release names. [Hiddify]

Other
~~~~~
- Update readme. [problematicconsumer]
- Update core. [problematicconsumer]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Merge pull request #56 from solokot/main. [Hiddify]

  Improvement of Russian translation
- Improvement of Russian translation. [solokot]

  Basically a replacement for machine automatic translation
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Fix bugs. [problematicconsumer]
- Change android signing. [problematicconsumer]
- Update README.md. [lymanjre]
- Update readme. [problematicconsumer]
- Update contribution guide. [problematicconsumer]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Update README.md. [Hiddify]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update release template. [Hiddify]


v0.6.1 (2023-10-13)
-------------------
- Fix build. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Update ray2sing. [Hiddify]


v0.6.0 (2023-10-12)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Fix support for android 14. [Hiddify]

Other
~~~~~
- Fix ndk setup action. [problematicconsumer]
- Change android ci. [problematicconsumer]
- Change android ci. [problematicconsumer]
- Bump NDK version. [problematicconsumer]


v0.5.4 (2023-10-11)
-------------------
- Fix parser. [problematicconsumer]


v0.8.11 (2023-10-08)
--------------------

Changes
~~~~~~~
- Remove auto release message. [Hiddify]

Other
~~~~~
- Release: version 0.8.11. [Hiddify]


v0.8.10 (2023-10-08)
--------------------

Fix
~~~
- Release changelog. [Hiddify]

Other
~~~~~
- Release: version 0.8.10. [Hiddify]


v0.8.9 (2023-10-08)
-------------------

Fix
~~~
- Missing libs. [Hiddify]

Other
~~~~~
- Release: version 0.8.9. [Hiddify]


v0.8.8 (2023-10-08)
-------------------

Fix
~~~
- Release bug. [Hiddify]

Other
~~~~~
- Release: version 0.8.8. [Hiddify]


v0.8.7 (2023-10-08)
-------------------

Fix
~~~
- Release message. [Hiddify]

Other
~~~~~
- Release: version 0.8.7. [Hiddify]


v0.8.6 (2023-10-08)
-------------------

Fix
~~~
- Windows build. [Hiddify]
- Build issue. [Hiddify]

Other
~~~~~
- Release: version 0.8.6. [Hiddify]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Update release_message.md. [lymanjre]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Update release_message.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Delete docs/note. [lymanjre]
- Add files via upload. [lymanjre]
- Create note. [lymanjre]
- Update contribute.md. [lymanjre]
- Update README.md. [lymanjre]
- Delete assets/images/google-play-badge.png. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Fix build. [Hiddify]


v0.8.5 (2023-10-07)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add chinese lang. [Hiddify]
- Add russian lang. [Hiddify]

Fix
~~~
- Bug. [Hiddify]
- Translate. [Hiddify]
- Hysteria2 and some links. [Hiddify]
- Chinese translation. [Hiddify]

Other
~~~~~
- Release: version 0.8.5. [Hiddify]
- Release: version 0.8.4. [Hiddify]
- Release: version 0.8.3. [Hiddify]
- Add release message  and help. [Hiddify]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Fix bugs. [problematicconsumer]
- Update release_message.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Update release_message.md. [lymanjre]
- Create release_message.md. [lymanjre]
- Add google play badge to assets. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Create contribute.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Add feature request template. [problematicconsumer]
- Fix issue template. [problematicconsumer]
- Add issue template. [problematicconsumer]
- Release: version 0.8.2. [Hiddify]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Create README_fa.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]
- Update README.md. [lymanjre]

  Add some features to the readme
- Add debug export to clipboard. [problematicconsumer]
- Release: version 0.8.1. [Hiddify]
- Update core 0.5.1. [Hiddify]
- Fix floating number sub info header. [problematicconsumer]
- Add russian. [Hiddify]
- Add google play descriptions. [Hiddify]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Release: version 0.8.0. [problematicconsumer]
- Add proxy tag sanitization. [problematicconsumer]
- Fix bugs. [problematicconsumer]
- Add ignore app update version. [problematicconsumer]
- Add new protocols to link parser. [problematicconsumer]
- Auto update translations on release. [Hiddify]
- Update translation. [Hiddify]
- Remove param in ru translation. [Hiddify]


v0.5.2 (2023-10-07)
-------------------
- Updating ray2sing. [Hiddify]


v0.5.1 (2023-10-06)
-------------------
- Update hysteria vless http shadowsocks. [Hiddify]


v0.5.0 (2023-10-05)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add hidden char. [Hiddify]
- Add ssh and hysteria2 link support and fix vmess links. [Hiddify]

Other
~~~~~
- Bump clash2singbox version. [problematicconsumer]
- Update to singbox 1.5.0. [Hiddify]


v0.7.2 (2023-10-04)
-------------------
- Release: version 0.7.2. [problematicconsumer]
- Fix bugs. [problematicconsumer]


v0.7.1 (2023-10-03)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add support of some exception panel with zero usage. [Hiddify]

Other
~~~~~
- Release: version 0.7.1. [problematicconsumer]
- Fix log and analytics bugs. [problematicconsumer]
- Release: version 0.7.0. [problematicconsumer]
- Fix translation bug. [problematicconsumer]
- Improve error handling and presentation. [problematicconsumer]
- Add retry for network ops. [problematicconsumer]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Add local profile. [problematicconsumer]
- Add auto translator. [Hiddify]
- Add auto translate. [Hiddify]
- Release: version 0.6.0. [problematicconsumer]
- Fix minor bugs. [problematicconsumer]
- Add scheduled profile update. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Refactor profile details page. [problematicconsumer]


v0.5.11 (2023-09-22)
--------------------
- Release: version 0.5.11. [problematicconsumer]
- Fix android bundle abi. [problematicconsumer]
- Bump core version. [problematicconsumer]


v0.5.10 (2023-09-22)
--------------------
- Release: version 0.5.10. [problematicconsumer]
- Fix minor bugs. [problematicconsumer]
- Fix profile update bug. [problematicconsumer]


v0.4.1 (2023-09-22)
-------------------
- Fix minor bugs. [problematicconsumer]
- Update to latest hiddify-singbox 1.5.0-rc2. [Hiddify]


v0.5.9 (2023-09-22)
-------------------
- Release: version 0.5.9. [Hiddify]
- Add build number. [Hiddify]


v0.5.8 (2023-09-22)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add crashlytics. [Hiddify]
- Add support for base64 sublink for header from content. [Hiddify]
- Add profile headers from comments in response! good for hosting in
  github and show information. [Hiddify]
- Automated version release. [Hiddify]
- Send release versions only to play market add pre-release version.
  [Hiddify]
- Add signing to android. [Hiddify]
- Add android universal build also. [Hiddify]
- Add change in network entitlements. [Hiddify]
- Change logo icon to next. [Hiddify]
- Add cache for speed up build process. [Hiddify]
- Add windows portable version. [Hiddify]
- Add libclash. [Hiddify]
- Add as draft release. [Hiddify]
- Make better ci and building applications. [Hiddify]

Changes
~~~~~~~
- Change invalid dns 235.5.5.5 to 8.8.8.8. [Hiddify]
- Change windows logo. [Hiddify]
- Change macos build  to flutter_distributor. [Hiddify]
- Remove x86 builds since flutter does not support. [Hiddify]
- Add x64 to the name. [Hiddify]
- Update makefile. [Hiddify]

Fix
~~~
- Improve routing accessibility and logs. [problematicconsumer]
- Minor bugs. [problematicconsumer]
- Prefs persistence. [problematicconsumer]
- Crashlytics. [problematicconsumer]
- App update url. [problematicconsumer]
- Small profiles. [Hiddify]
- Makefile vars. [problematicconsumer]
- Adaptive icon. [Hiddify]
- Pre-release. [Hiddify]
- Typo in adaptive icon. [Hiddify]
- If .dev is exist in the version do not show update needed. [Hiddify]
- Keep the link as it is. fix the issue with & [Hiddify]
- Dependency issue. [Hiddify]
- Remove extra print. [Hiddify]
- Bug in get headers from body. [Hiddify]
- Bug ini ci to google play. [Hiddify]
- Tag version issue. [Hiddify]
- Ci bug. [Hiddify]
- Remove comments. [Hiddify]
- Bug. [Hiddify]
- Space bugs in some panels. [Hiddify]
- Aab. [Hiddify]
- Aab build. [Hiddify]
- Universal sign. [Hiddify]
- KeystoreProperties. [Hiddify]
- Name issue. [Hiddify]
- Revert package name change. [Hiddify]
- Name. [Hiddify]
- Geosite download. [Hiddify]
- Windows portable bug. [Hiddify]
- Change name bug. [Hiddify]
- Setup exe files. [Hiddify]
- Libclash.so. [Hiddify]
- Linux AppImage. [Hiddify]
- Error. [Hiddify]
- Category in linux. [Hiddify]
- Add fuse for linux. [Hiddify]
- Icon. [Hiddify]
- Linux logo. [Hiddify]
- Android. [Hiddify]
- Makefile error. [Hiddify]

Other
~~~~~
- Release: version 0.5.8. [Hiddify]
- Fix ci. [problematicconsumer]
- Fix false-positive error reports. [problematicconsumer]
- Change build setup. [problematicconsumer]
- Release: version 0.5.7.dev ðŸš€ [problematicconsumer]
- Fix minor bugs. [problematicconsumer]
- Refactor app update. [problematicconsumer]
- Fix sentry dart plugin upload. [problematicconsumer]
- Fix ci debug symbols upload. [problematicconsumer]
- Add sentry provider observer. [problematicconsumer]
- Ci: add sentry debug info upload. [problematicconsumer]
- Update dependencies and general fixes. [problematicconsumer]
- Chore: bump agp version. [problematicconsumer]
- Ci: fix env. [problematicconsumer]
- Ci: add dsn env. [problematicconsumer]
- Feat: add region and terms to intro. [problematicconsumer]
- Update ci.yml. [Hiddify]
- Build: add sentry dsn. [problematicconsumer]
- Feat: add intro screen. [problematicconsumer]
- Feat: add sentry. [problematicconsumer]
- Ci: bump macos version. [problematicconsumer]
- Feat: update profile when adding preexisting url.
  [problematicconsumer]
- Publish draft even with error. [Hiddify]
- Update version of core. [Hiddify]
- Merge branch 'main' of hiddify-github:hiddify/hiddify-next. [Hiddify]
- Add firebase. [Hiddify]
- Update translation. [Hiddify]
- Refactor: version presentation. [problematicconsumer]
- Perf: improve header parser. [problematicconsumer]
- Feat: remove check for updates in market releases.
  [problematicconsumer]
- Release: version 0.5.6.dev 🚀 [Hiddify]
- Release: version 0.5.5.dev 🚀 [Hiddify]
- Release: version 0.5.4.dev 🚀 [Hiddify]
- Better manage the market release. [Hiddify]
- Release: version 0.5.3.dev 🚀 [Hiddify]
- Release: version 0.5.2.dev 🚀 [Hiddify]
- Update. [Hiddify]
- Release: version 0.5.1.dev 🚀 [Hiddify]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [Hiddify]
- Improve accessability. [problematicconsumer]
- Fix per-app proxy selection. [problematicconsumer]
- Add android per-app proxy. [problematicconsumer]
- Add basic flavors. [problematicconsumer]
- Update Makefile. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update Makefile. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update README.md. [Hiddify]
- Add accessability semantics. [problematicconsumer]
- Release v0.1.0. [problematicconsumer]
- Fix ci build. [problematicconsumer]
- Update ci. [problematicconsumer]
- Add core version. [problematicconsumer]
- Fix barrel file. [problematicconsumer]
- Change proxies lifecycle. [problematicconsumer]
- Add service restart. [problematicconsumer]
- Remove notification service. [problematicconsumer]
- Change android notification permission. [problematicconsumer]
- Add android service restart. [problematicconsumer]
- Change mark new profile active. [problematicconsumer]
- Add support for fragment in the url. [Hiddify]
- Handle unlimited. [Hiddify]
- Update upload download link stats. [Hiddify]
- Update Translations. [Hiddify]
- Remove // TODO add content disposition parsing. [Hiddify]
- Add content-disposition for profile title. [Hiddify]
- Update README.md. [Hiddify]
- Add hysteria2. [problematicconsumer]
- Fix android build connection. [problematicconsumer]
- Add android connection shortcut. [problematicconsumer]
- Add desktop autostart. [problematicconsumer]
- Add android boot receiver. [problematicconsumer]
- Add android proxy service. [problematicconsumer]
- Add android battery optimizations settings. [problematicconsumer]
- Change sharedpreferences to unify with android. [problematicconsumer]
- Add vclibs. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Add submodule. [problematicconsumer]
- Fix translation code gen. [problematicconsumer]
- Change prefs. [problematicconsumer]
- Change default config options. [problematicconsumer]
- Remove string casing. [problematicconsumer]
- Update ci.yml. [Hiddify]
- Remove caching. [Hiddify]
- Change core prefs to use code generation. [problematicconsumer]
- Fix custom lint. [problematicconsumer]
- Fix general issues. [problematicconsumer]
- Remove vclibs. [problematicconsumer]
- Update README.md. [Hiddify]
- Fix blank screen. [problematicconsumer]
- Add proxies sort. [problematicconsumer]
- Refactor preferences. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Add more config options to settings. [problematicconsumer]
- Add tun implementation option. [problematicconsumer]
- Add android power manager. [problematicconsumer]
- Add android quick tile. [problematicconsumer]
- Fix macos dependencies. [problematicconsumer]
- Fix mac build. [problematicconsumer]
- Fix build. [problematicconsumer]
- Change system tray icon. [problematicconsumer]
- Fix riverpod code generation. [problematicconsumer]
- Remove unnecessary config options. [problematicconsumer]
- Add accessability semantics. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Add config options. [problematicconsumer]
- Add pref utilities. [problematicconsumer]
- Add stats overview. [problematicconsumer]
- Update Translations. [Hiddify]
- Fix android outbounds view. [problematicconsumer]
- Remove unnecessary options. [problematicconsumer]
- Change proxies flow. [problematicconsumer]
- Add android command client support. [problematicconsumer]
- Update README.md. [Hiddify]
- Add status command receiver. [problematicconsumer]
- Add hiddify deeplink. [problematicconsumer]
- Add macos deeplink support. [problematicconsumer]
- Add singbox deeplink. [problematicconsumer]
- Change error prompts. [problematicconsumer]
- Fix url parser. [problematicconsumer]
- Remove unnecessary prefs. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Make AppImage zipped for preserving permission in linux. [Hiddify]
- Add user agent. [problematicconsumer]
- Fix uri launch. [problematicconsumer]
- Update ci flutter version. [problematicconsumer]
- Fix macos silent start. [problematicconsumer]
- Change proxies page. [problematicconsumer]
- Fix desktop connection error msg. [problematicconsumer]
- Add button tooltips. [problematicconsumer]
- Fix logging. [problematicconsumer]
- Create dependabot.yml. [Hiddify]
- Create CODE_OF_CONDUCT.md. [Hiddify]
- Fix aab. [Hiddify]
- Add aab file. [Hiddify]
- Change windows-portable name to HiddifyNext-portable. [Hiddify]
- Add debug mode. [problematicconsumer]
- Add misc settings ui. [problematicconsumer]
- Remote unnecessary logs. [problematicconsumer]
- Add misc preferences. [problematicconsumer]
- Add directory options. [problematicconsumer]
- Fix linux build. [problematicconsumer]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [problematicconsumer]
- Fix android builds. [Hiddify]
- Fix android splash screen. [problematicconsumer]
- Update icons. [problematicconsumer]
- Fix windows executable build. [problematicconsumer]
- Remove unnecessary build steps. [problematicconsumer]
- Remove build number from appbar. [problematicconsumer]
- Update readme. [problematicconsumer]
- Change desktop directories. [problematicconsumer]
- Remove desktop notifications. [problematicconsumer]
- Force same version code for all platforms. [Hiddify]
- Add more logs. [problematicconsumer]
- Add log timestamp. [problematicconsumer]
- Update icons. [problematicconsumer]
- Remove drawer branding. [problematicconsumer]
- Add download section in readme. [Hiddify]
- Fix name of universal apk. [Hiddify]
- Fix order. [Hiddify]
- Update readme. [Hiddify]
- Update logging. [problematicconsumer]
- Update geo assets url. [problematicconsumer]
- Change linux directories. [problematicconsumer]
- Update icon. [Hiddify]
- Update icon. [Hiddify]
- Update logo for all platforms. [Hiddify]
- Revert name in macos. [Hiddify]
- Temporary disable app sandbox. [Hiddify]
- Change name. [Hiddify]
- Update Release.entitlements to fix binding issue. [Hiddify]
- Merge pull request #5 from evstegneych/main. [Hiddify]

  add macos option
- Add macos option. [EvstegneyCh]
- Update ci flutter version. [problematicconsumer]
- Update kotlin version. [problematicconsumer]
- Update other dependencies. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Update flutter version. [problematicconsumer]
- Update LICENSE.md. [Hiddify]
- Add build option for ios but not tested. [Hiddify]
- Return: build for all. [Hiddify]
- Fix build for macos. [Hiddify]
- Fix ci. [problematicconsumer]
- Migrate to singbox. [problematicconsumer]
- Fix routing. [problematicconsumer]
- Fix connection button text casing. [problematicconsumer]
- Add update checking. [problematicconsumer]
- Add separate page for clash overrides. [problematicconsumer]
- Add version number to appbar. [problematicconsumer]
- Add more icons. [problematicconsumer]
- Add sort limited profiles last. [problematicconsumer]
- Fix profile sort icon. [problematicconsumer]
- Fix profile traffic ratio. [problematicconsumer]
- Add profiles sort option. [problematicconsumer]
- Refactor profile addition flow. [problematicconsumer]
- Add extra profile metadata. [problematicconsumer]
- Fix linux deep link service. [problematicconsumer]
- Refactor profile tile. [problematicconsumer]
- Add locale based font. [problematicconsumer]
- Fix linux startup. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Add about page. [problematicconsumer]
- Fix linux notifications. [problematicconsumer]
- Build all. [Hiddify]
- Hard coding. [Hiddify]
- Add png. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update Makefile. [Hiddify]
- Update ci.yml. [Hiddify]
- Update Makefile. [Hiddify]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Update Makefile. [Hiddify]
- Update ci.yml. [Hiddify]
- Update Makefile. [Hiddify]
- Fix makefile. [problematicconsumer]
- Fix actions. [problematicconsumer]
- Fix actions. [problematicconsumer]
- Fix actions. [problematicconsumer]
- Update build setup. [problematicconsumer]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [problematicconsumer]
- Create LICENSE.md. [Hiddify]
- Add core submodule. [problematicconsumer]
- Remove core libs. [problematicconsumer]
- Update Makefile. [Hiddify]
- Update Makefile. [Hiddify]
- Remove c install. [Hiddify]
- Update make. [Hiddify]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [Hiddify]
- Add Persian font. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Update to libclash. [Hiddify]
- Add cache. [Hiddify]
- Add: new action. [Hiddify]
- Add write permission. [Hiddify]
- Fix. [Hiddify]
- Modify. [Hiddify]
- Fix. [Hiddify]
- Update. [Hiddify]
- Fix android build. [problematicconsumer]
- Fix code gen bug. [problematicconsumer]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Fix CI. [problematicconsumer]
- Fix CI. [problematicconsumer]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [problematicconsumer]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Fix CI. [problematicconsumer]
- Update ci.yml. [Hiddify]
- Update ci.yml. [Hiddify]
- Add CI. [Hiddify]
- Add silent start for desktop. [problematicconsumer]
- Update readme. [problematicconsumer]
- Add headless mode to desktop. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Add distribution setup for windows. [problematicconsumer]
- Add Farsi(fa) language. [problematicconsumer]
- Merge branch 'main' of https://github.com/hiddify/hiddify-next.
  [problematicconsumer]
- Initial commit. [Hiddify]
- Initial. [problematicconsumer]


v0.3.0 (2023-09-16)
-------------------
- Update to latest version of singbox. [Hiddify]


v0.2.0 (2023-09-11)
-------------------
- Update to newer version of ray2sing. [Hiddify]


v0.1.1 (2023-09-11)
-------------------
- Release v0.1.1. [problematicconsumer]
- Remove version number. [problematicconsumer]


v0.1.0 (2023-09-11)
-------------------

New
~~~
- The proxies the extra security or unblocker hop takes from another profile
  are named `name § <hop>` (the app shows the name alone, not a repeated
  "Extra Security · Profile" prefix), and keep top manages them: the hop
  profile and the main profile each keep their own fastest.
- Add v2ray parser. [Hiddify]
- Add dependency for make android. [Hiddify]
- Add cache to go. [Hiddify]
- Add go cache for speed up build. [Hiddify]
- Add ios build. [Hiddify]
- Fix all archs. [Hiddify]
- Add macos, x86 build. [Hiddify]

Changes
~~~~~~~
- Make ios only target to speed up process. [Hiddify]
- Remove x86 build due to incompatible with flutter. [Hiddify]

Fix
~~~
- Bug in v2ray to clash. [Hiddify]
- Remove useless route. [Hiddify]
- Tree not found. [Hiddify]
- Issues. [Hiddify]

Other
~~~~~
- Release v0.1.0. [problematicconsumer]
- Update ci. [problematicconsumer]
- Update ci. [problematicconsumer]
- Update build. [problematicconsumer]
- Update ci. [problematicconsumer]
- Remove cache. [Hiddify]
- Add service restart. [problematicconsumer]
- Update to singbox to skip fatal error on outbound error. [Hiddify]
- Fix confilicte with clash. [Hiddify]
- Add ray2singbox. [Hiddify]
- Update to singbox v1.5.0.6. [Hiddify]
- Add tun stack option. [problematicconsumer]
- Update dependencies. [problematicconsumer]
- Add config builder. [problematicconsumer]
- Add groups command client. [problematicconsumer]
- Add status command client. [problematicconsumer]
- Add command server. [problematicconsumer]
- Add dart api bridge. [problematicconsumer]
- Add box service. [problematicconsumer]
- Update. [Hiddify]
- Update to singbox 1.4.0.2. [Hiddify]
- Remove: extra command for android. [Hiddify]
- Update go to 1.21. [Hiddify]
- Update singbox to version 1.4.0. [Hiddify]
- Update to singbox v1.4.0 from hiddify repository. [Hiddify]
- Fix override logic. [problematicconsumer]
- Fix clash template. [problematicconsumer]
- Update LICENSE.md. [Hiddify]
- Remove macos-arm64 amd64. [Hiddify]
- Remove macos seperate build. [Hiddify]
- Disable ios build. [Hiddify]
- Add CI. [problematicconsumer]
- Update config flow. [problematicconsumer]
- Add config override. [problematicconsumer]
- Add generalized config parser. [problematicconsumer]
- Bootstrap. [problematicconsumer]
- Create LICENSE.md. [Hiddify]
- Initial commit. [Hiddify]


