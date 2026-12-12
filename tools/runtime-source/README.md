# Bundled runtime source build

The Windows sidecars use the reviewed sing-box 1.14.9 and Xray 26.11.9
upstream source releases. This module overrides vulnerable transitive versions
and builds with Go 1.27.5. For sing-box the recipe stages a private copy of
the verified module. The three TCP lifecycle hooks expose typed ordinary-route
failures, successful traffic after a failure, and demand for a temporary
VPN route. Only the parent core consumes these bounded private pipe events.
The compiled binary domain matcher also owns a bounded, per-instance memo
of exact lookup results. Reloading the matcher replaces this memo.
The outbound check requires the actual destination name or TLS server name
for a temporary match on shared addresses. Its regression test, the source
additions and the preparation script are hash-locked and accompany
the GPL runtime in the corresponding source archive.
The shared DNS overlay adds an in-process regional resolver pool, a bounded
cache and signature-checked emergency snapshots for managed DNS routes.
See docs/architecture/DNS_MEMORY.md for scope, timings and operator controls.
The sing-box feature tags match the reviewed official Windows binary.

`runtime.lock.json` pins the upstream module checksums, complete go.mod/go.sum
bytes, build flags and expected PE hashes. From the repository root run:

```powershell
pwsh -File tools/build-runtime-source.ps1 -Component singbox
pwsh -File tools/build-runtime-source.ps1 -Component xray
```

These commands compile or verify files under `dependencies`; they never install
the application or change network settings. Unknown existing executable bytes
are refused, and reviewed original binaries are retained before replacement.
The normal Windows build calls both commands and packages their license texts.
Do not run `go mod tidy` here: this module builds dependency CLI entry points
directly and intentionally has no local Go package.

The release also accompanies the binaries with `dropo-Runtime-Sources.zip`.
It contains all module source archives selected by the actual Windows package
graphs, their checksums/licenses, this build recipe and the reviewed lock.
Each upstream zip retains its original module path and version. `modules.json`
maps each zip to its Go module checksum and SHA-256. Source code and licenses
remain under their respective upstream terms, including sing-box GPL-3.0 and
Xray MPL-2.0. The Go toolchain is obtained through Go's authenticated toolchain
distribution. Android has its separate module graph and verified MPL overlay.

Dependency security results apply to a concrete scanned binary and database
snapshot; they do not replace client compatibility tests or future monitoring.
