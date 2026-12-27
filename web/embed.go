// Package web holds the built pages, so the program is one file.
package web

import "embed"

//go:embed all:dist
var Files embed.FS
