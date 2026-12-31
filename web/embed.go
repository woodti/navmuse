// Package web embeds the built editor (web/dist, produced by `npm run build`).
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist is the built editor; it holds only .keep until the editor is built.
func Dist() fs.FS {
	sub, _ := fs.Sub(dist, "dist")
	return sub
}
