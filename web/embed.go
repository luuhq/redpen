// Package web embeds the built Vue frontend assets into the Redpen binary.
package web

import (
	"embed"
	"io/fs"
)

// distFS holds the production frontend build output. The all: prefix ensures
// placeholder files such as dist/.gitkeep are embedded even when the frontend
// has not been built yet, so the package always compiles.
//
//go:embed all:dist
var distFS embed.FS

// DistFS returns the embedded frontend files rooted at the dist directory.
func DistFS() (fs.FS, error) {
	return fs.Sub(distFS, "dist")
}
