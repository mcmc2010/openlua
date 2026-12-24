package native

import (
	"embed"
	"strconv"
)

// Files contains built-in resources shipped with the OpenLua backend.
//
//go:embed *.html *.css
var Files embed.FS

// ErrorPage returns the built-in HTTP error page for code, if present.
func ErrorPage(code int) ([]byte, bool) {
	data, err := Files.ReadFile(strconv.Itoa(code) + ".html")
	if err != nil {
		return nil, false
	}
	return data, true
}
