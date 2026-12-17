// Package report renders a standalone benchmark dashboard without network access.
package report

import (
	_ "embed"
	"encoding/json"
	"io"
	"strings"
)

//go:embed dashboard.html
var dashboard string

// Write embeds the same JSON used for the raw results. Marshal escapes HTML
// delimiters so even a sample named "</script>" stays inside the data element.
func Write(w io.Writer, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, strings.Replace(dashboard, "BENCHMARK_DATA", string(b), 1))
	return err
}
