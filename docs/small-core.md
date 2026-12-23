# Small core build

The core with the same protocols and features in a smaller library. On by default; `make SMALL=0
<target>` builds without the overlay, the inlining rules and the profile.

Android arm64 `libhiddifycore.so`, measured on 2026-12-23 with Go 1.27.5:

| Step | Raw MB | gzip MB |
|---|---|---|
| before | 135.0 | 46.6 |
| unused methods dropped | 118.9 | 42.2 |
| + packed relocations | 108.6 | 41.3 |
| + C++ folding, merged strings | 105.2 | 39.8 |
| + inlining only on the data path | 100.1 | 37.0 |
| + the packet code of more protocols on it | 101.8 | 37.8 |

The profile (PGO) changes the size by less than 1 MB. The whole AAR went from 206 to 164 MB.

## How it works

- **Unused methods.** One `reflect` method lookup by a run-time name makes the Go linker keep every
  exported method of the program. The four causes are gone: gRPC's trace pages (tag `grpcnotrace`),
  `text/template` (build overlay, `cmd/internal/smallstd`), gopher-luar (`third_party/gopher-luar`)
  and `dbus.Conn.Export` (a method table in hiddify-sing-box `service/resolved`).
- **Packed relocations.** `--pack-dyn-relocs=android`, read by Android 6 and newer.
- **Inlining.** Off, except for the packages in `release/small/hot-packages.txt`. Turning it off
  everywhere saves 5 MB more and costs 7 to 39 % of the CPU efficiency on most protocols.
- **PGO.** `release/small/default.pgo`, recorded from Shadowsocks, VLESS+TLS, Hysteria2 and
  WireGuard traffic, saves about 3 % of the instructions on Hysteria2 and TUIC. The standard library
  is built without it (`-gcflags=std=-pgoprofile=`): PGO made its write functions need more stack, and
  Go's HTTP/2 server, which starts a goroutine for every frame, then grew and copied a stack each
  time. A TrustTunnel server took 27 % more instructions.

## Rules

- A template may call only the methods in `templateMethods` (`cmd/internal/smallstd`). Another one
  fails with "can't evaluate field". Fields and template functions are not affected.
- Do not call `reflect`'s `Method(i)` or `MethodByName(variable)`: either brings the 16 MB back.
  `go build -ldflags=-dumpdep` prints `<ReflectMethod>` next to the function that does.
- The overlay needs an installed Go. With a toolchain that `go` downloaded by itself, the build
  works but is larger, and prints a warning.
- A new data-path package goes in `hot-packages.txt`, also one of a dependency: a protocol left out
  works, only slower. Snell 6 uploads took 18 to 28 % more CPU cycles and OpenVPN 6 to 8 % until
  their packages were added.
- Measure with counted instructions per MB (`perf_event_open`, user mode), not with time: on a busy
  machine the time of the same build differs by more than what is measured here.

## Speed by protocol

Client, instructions per MB against a build with all inlining and no PGO (2026-12-23, Linux amd64,
loopback). Shadowsocks, VLESS, VMess, AnyTLS, ShadowTLS, Snell 4 and 6, Mieru, TrustTunnel, TUIC,
Hysteria2, OpenVPN, XHTTP and gRPC are within 3 %. SSH and mKCP differ more from run to run than
between the builds. Psiphon, OpenConnect, IKEv2 and SSTP were not measured; their packet code is in
`hot-packages.txt`.

## Why not TinyGo, and why keep the garbage collector

TinyGo 0.45 does not compile sing-box (`net/http/cookiejar` is missing, among others), and its
`crypto/tls` is a stub for boards whose network chip does TLS: on Linux `tls.Dial` succeeded and sent
the data unencrypted.

The garbage collector takes 0.7 % (Hysteria2) to 2.7 % (WireGuard) of the CPU. With `GOGC=off` the
throughput per CPU second stayed the same within noise, and memory grew from 34 to 344 MB in 3200
short connections.
