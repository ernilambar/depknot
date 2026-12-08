package registry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

type recordedEntry struct {
	File   string `json:"file"`
	Status int    `json:"status"`
}

type recordedIndex struct {
	Responses map[string]recordedEntry `json:"responses"`
}

// RecordedTransport replays HTTP responses from an index file, so tests never
// touch the network. Paths in the index are relative to the index file.
type RecordedTransport struct {
	dir     string
	entries map[string]recordedEntry
}

// NewRecordedTransport loads the recorded response index at indexPath.
func NewRecordedTransport(indexPath string) (*RecordedTransport, error) {
	data, err := os.ReadFile(indexPath)
	if err != nil {
		return nil, fmt.Errorf("read recorded index: %w", err)
	}
	var index recordedIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf("parse recorded index %s: %w", indexPath, err)
	}
	if len(index.Responses) == 0 {
		return nil, fmt.Errorf("recorded index %s has no responses", indexPath)
	}
	return &RecordedTransport{dir: filepath.Dir(indexPath), entries: index.Responses}, nil
}

// RoundTrip implements http.RoundTripper.
func (t *RecordedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet {
		return nil, fmt.Errorf("recorded transport: unsupported method %s", req.Method)
	}
	entry, ok := t.entries[req.URL.String()]
	if !ok {
		return nil, fmt.Errorf("recorded transport: no fixture for %s", req.URL)
	}
	data, err := os.ReadFile(filepath.Join(t.dir, entry.File))
	if err != nil {
		return nil, fmt.Errorf("recorded transport: %w", err)
	}
	status := entry.Status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode:    status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{"Content-Type": {"application/json"}},
		Body:          io.NopCloser(bytes.NewReader(data)),
		ContentLength: int64(len(data)),
		Request:       req,
	}, nil
}
