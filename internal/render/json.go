package render

import (
	"encoding/json"
	"io"
)

// WriteJSON writes doc as indented JSON with a trailing newline.
func WriteJSON(w io.Writer, doc Document) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(doc)
}
