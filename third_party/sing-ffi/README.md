# sing-ffi

Native Swift, Kotlin and C# bindings for Go.

## Beyond gomobile

- Structs, fixed-size arrays and nested slices pass by value. A Go `[][]byte` maps to Swift `[Data]`, Kotlin `List<ByteArray>` and C# `byte[][]`.
- Swift async functions, Kotlin suspending functions and C# tasks propagate cancellation in both directions with Go's `context.Context`, across exported functions and host callbacks.
- Incremental builds skip binding generation, native linking and packaging when inputs and outputs are unchanged.
- Android builds with a minimum API level of 23 or higher automatically pack relocations to reduce native library size.
- One project builds Swift packages with XCFrameworks, Android AARs, Maven repositories and NuGet packages.
