// Package pi holds looprail's pi extension, a pi package that looprail
// install writes into pi's extensions folder.
package pi

import "embed"

// Files is the package: package.json and index.ts, as they are in this
// folder.
//
//go:embed package.json index.ts
var Files embed.FS
