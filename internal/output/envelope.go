package output

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Meta struct {
	Command   string `json:"command"`
	Timestamp string `json:"timestamp"`
	Version   string `json:"version,omitempty"`
	// CachedAt is set when data came from amail's cache rather than Mail.
	CachedAt string `json:"cachedAt,omitempty"`
}

type Envelope struct {
	OK    bool         `json:"ok"`
	Data  interface{}  `json:"data"`
	Error *ErrorDetail `json:"error"`
	Meta  Meta         `json:"meta"`
}

// Version is stamped into every envelope's meta.
var Version string

func newMeta(cmd string) Meta {
	return Meta{Command: cmd, Timestamp: time.Now().UTC().Format(time.RFC3339), Version: Version}
}

func PrintJSON(cmd string, data interface{}, pretty bool) {
	printEnvelope(Envelope{OK: true, Data: data, Meta: newMeta(cmd)}, pretty)
}

// PrintCachedJSON is PrintJSON for data served from cache; cachedAt is when
// it was fetched from Mail.
func PrintCachedJSON(cmd string, data interface{}, cachedAt time.Time, pretty bool) {
	m := newMeta(cmd)
	m.CachedAt = cachedAt.UTC().Format(time.RFC3339)
	printEnvelope(Envelope{OK: true, Data: data, Meta: m}, pretty)
}

// PrintError prints a failure envelope and exits 1.
func PrintError(cmd string, code string, message string, pretty bool) {
	PrintFailure(cmd, code, message, nil, pretty)
}

// PrintFailure prints a failure envelope that still carries data (for
// example per-message results of a batch in which some messages failed)
// and exits 1.
func PrintFailure(cmd, code, message string, data interface{}, pretty bool) {
	printEnvelope(Envelope{OK: false, Data: data, Error: &ErrorDetail{Code: code, Message: message}, Meta: newMeta(cmd)}, pretty)
	os.Exit(1)
}

func printEnvelope(env Envelope, pretty bool) {
	var b []byte
	var err error
	if pretty {
		b, err = json.MarshalIndent(env, "", "  ")
	} else {
		b, err = json.Marshal(env)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to marshal output: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(b))
}
