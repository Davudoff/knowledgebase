// Package web встраивает шаблоны и статику в исполняемый файл.
package web

import "embed"

//go:embed templates static
var FS embed.FS
