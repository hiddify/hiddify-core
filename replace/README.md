# replace

Copies of dependencies with a change Hiddify needs, used through a `replace` in `go.mod`.

- `sing-ffi`: github.com/sagernet/sing-ffi v0.1.0-beta.5 (`eb49af0`) plus one commit: the library build
  keeps the `-overlay` of `GOFLAGS` (`internal/native/overlay.go`, and its call in `build.go`).
  `make ios` needs it. Remove the copy and the `replace` when a sing-ffi release has the fix.
