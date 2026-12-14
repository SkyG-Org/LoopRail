// Package structure checks the structure of the module's own code. It holds
// only tests: each gate is a test file, with a TOML table beside it that
// lists what the gate lets pass and why, and docs/contributing/structure.md
// says what each gate fails on and how to answer a failure. The package
// reads the module's Go sources with go/parser and imports nothing of
// looprail.
package structure
