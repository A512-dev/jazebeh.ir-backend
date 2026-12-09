// Package handlers contains HTTP request handlers and presentation layer logic for the API endpoints
package handlers

import (
	"mime"
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// attachmentContentDisposition renders a CRLF-safe RFC 6266 Content-Disposition
// value for the given filename. Non-ASCII names keep their original spelling in
// the RFC 5987 filename* parameter so browsers save the uploaded name, while an
// ASCII fallback keeps older clients able to store the file with its extension.
func attachmentContentDisposition(filename string) string {
	name := stripControlChars(filepath.Base(strings.TrimSpace(filename)))
	switch name {
	case "", ".", "..":
		name = "download"
	}

	if isASCIIString(name) {
		return mime.FormatMediaType("attachment", map[string]string{"filename": name})
	}

	fallback := mime.FormatMediaType("attachment", map[string]string{"filename": asciiFilenameFallback(name)})
	return fallback + "; filename*=utf-8''" + url.PathEscape(name)
}

// asciiFilenameFallback keeps printable ASCII characters (including the file
// extension) and replaces every other rune with an underscore.
func asciiFilenameFallback(name string) string {
	var builder strings.Builder
	builder.Grow(len(name))

	for _, r := range name {
		if r >= 0x20 && r < utf8.RuneSelf && r != 0x7f {
			builder.WriteRune(r)
			continue
		}
		builder.WriteByte('_')
	}

	fallback := builder.String()
	if strings.Trim(fallback, "_") == "" {
		return "download"
	}
	return fallback
}

// stripControlChars removes control characters so a stored filename can never
// break the response header it is rendered into.
func stripControlChars(value string) string {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			var builder strings.Builder
			builder.Grow(len(value))
			for _, candidate := range value {
				if candidate >= 0x20 && candidate != 0x7f {
					builder.WriteRune(candidate)
				}
			}
			return builder.String()
		}
	}

	return value
}

func isASCIIString(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= utf8.RuneSelf {
			return false
		}
	}

	return true
}
