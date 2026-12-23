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
  WireGuard traffic, gives back what the inlining rules cost.

## Rules

- A template may call only the methods in `templateMethods` (`cmd/internal/smallstd`). Another one
  fails with "can't evaluate field". Fields and template functions are not affected.
- Do not call `reflect`'s `Method(i)` or `MethodByName(variable)`: either brings the 16 MB back.
  `go build -ldflags=-dumpdep` prints `<ReflectMethod>` next to the function that does.
- The overlay needs an installed Go. With a toolchain that `go` downloaded by itself, the build
  works but is larger, and prints a warning.
- A new data-path package goes in `hot-packages.txt`.

## Why not TinyGo, and why keep the garbage collector

TinyGo 0.45 does not compile sing-box (`net/http/cookiejar` is missing, among others), and its
`crypto/tls` is a stub for boards whose network chip does TLS: on Linux `tls.Dial` succeeded and sent
the data unencrypted.

The garbage collector takes 0.7 % (Hysteria2) to 2.7 % (WireGuard) of the CPU. With `GOGC=off` the
throughput per CPU second stayed the same within noise, and memory grew from 34 to 344 MB in 3200
short connections.
