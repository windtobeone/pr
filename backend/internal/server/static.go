package server

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedDist embed.FS

func getStaticFS() (fs.FS, error) {
	return fs.Sub(embeddedDist, "dist")
}

