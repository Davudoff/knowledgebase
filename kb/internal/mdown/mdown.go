// Package mdown превращает Markdown в безопасный HTML.
package mdown

import (
	"bytes"
	"html/template"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var (
	md          = goldmark.New(goldmark.WithExtensions(extension.GFM))
	bodyPolicy  = bluemonday.UGCPolicy()
	snippetOnly = bluemonday.StrictPolicy().AllowElements("mark")
)

// ToHTML рендерит Markdown и вычищает опасную разметку (защита от XSS).
func ToHTML(src string) (template.HTML, error) {
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return template.HTML(bodyPolicy.SanitizeBytes(buf.Bytes())), nil
}

// Snippet оставляет во фрагменте поиска только подсветку <mark>.
func Snippet(s string) template.HTML {
	return template.HTML(snippetOnly.Sanitize(s))
}
