// Package archcheck holds the repository's architecture boundary tests: the headless packages (data, pkg/protocol, pkg/sim, pkg/server, pkg/client, pkg/auth) must not reach NSGo UI/GPU packages, no package in the module may use cgo, and apps/client may only read pkg/sim constants and types, never call into the authoritative simulation.
//
// The checks run `go list -deps -json` against the module, so they see exactly the import graph the go command builds.
package archcheck
