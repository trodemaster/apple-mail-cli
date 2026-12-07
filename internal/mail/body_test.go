// Ported from mail-app-cli (https://github.com/intelligrit/mail-app-cli),
// Copyright (c) 2025 Robert Melton, under the MIT License; see NOTICE.
// Modified for amail.

package mail

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestHTMLBody(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{"html", "Content-Type: text/html; charset=utf-8\r\n\r\n<p>Hello ✓</p>", "<p>Hello ✓</p>"},
		{"plain", "Content-Type: text/plain\n\n<p>Literal HTML in plain text</p>", ""},
		{"no MIME type", "Subject: Plain\n\nOrdinary text", ""},
		{"malformed", "not a MIME message", ""},
		{"invalid content type", "Content-Type: ;\n\n<p>Bad</p>", ""},
		{"base64", "Content-Type: text/html\nContent-Transfer-Encoding: base64\n\n" + base64.StdEncoding.EncodeToString([]byte("<p>Café</p>")), "<p>Café</p>"},
		{"quoted printable and charset", "Content-Type: text/html; charset=windows-1252\nContent-Transfer-Encoding: quoted-printable\n\n<p>Caf=E9 =97 hello</p>", "<p>Café — hello</p>"},
		{"HTML charset", "Content-Type: text/html\n\n<meta charset=windows-1252><p>Caf\xe9</p>", "<meta charset=windows-1252><p>Café</p>"},
		{"unknown charset", "Content-Type: text/html; charset=not-a-charset\n\n<p>Bad</p>", ""},
		{"broken base64", "Content-Type: text/html\nContent-Transfer-Encoding: base64\n\n%broken", ""},
		{"attachment", "Content-Type: text/html\nContent-Disposition: attachment; filename=receipt.html\n\n<p>Receipt</p>", ""},
		{"inline document", "Content-Type: text/html; name=receipt.html\n\n<p>Receipt</p>", ""},
		{"forwarded email", "Content-Type: message/rfc822\n\nContent-Type: text/html\n\n<p>Forwarded</p>", ""},
		{"alternative", "Content-Type: multipart/alternative; boundary=x\n\n--x\nContent-Type: text/plain\n\nFlat text\n--x\nContent-Type: text/html\n\n<p>Better text</p>\n--x--", "<p>Better text</p>"},
		{"plain body then inline HTML", "Content-Type: multipart/mixed; boundary=x\n\n--x\nContent-Type: text/plain\n\nBody\n--x\nContent-Type: text/html\n\n<p>Separate document</p>\n--x--", ""},
		{"attachment then body", "Content-Type: multipart/mixed; boundary=x\n\n--x\nContent-Type: text/html\nContent-Disposition: attachment\n\n<p>Attachment</p>\n--x\nContent-Type: text/html\n\n<p>Body</p>\n--x--", "<p>Body</p>"},
		{"related root", "Content-Type: multipart/related; boundary=x; start=\"<root>\"\n\n--x\nContent-Type: image/png\nContent-ID: <image>\n\nimage bytes\n--x\nContent-Type: text/html\nContent-ID: <root>\n\n<p>Body</p>\n--x--", "<p>Body</p>"},
		{"nested alternative", "Content-Type: multipart/mixed; boundary=x\n\n--x\nContent-Type: multipart/alternative; boundary=y\n\n--y\nContent-Type: text/plain\n\nFlat\n--y\nContent-Type: multipart/related; boundary=z\n\n--z\nContent-Type: text/html\n\n<p>Nested</p>\n--z\nContent-Type: image/png\n\nimage\n--z--\n--y--\n--x--", "<p>Nested</p>"},
		{"oversized", "Content-Type: text/html\n\n" + strings.Repeat("x", maxBodyBytes), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := htmlBody(tt.source); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRenderBodyFallback(t *testing.T) {
	for _, source := range []string{
		"", "bad source", "Content-Type: text/plain\n\nPlain body",
		"Content-Type: text/html\n\n<style>p {color: red}</style>",
		"Content-Type: text/html\nContent-Transfer-Encoding: base64\n\n!",
	} {
		content := " Original\n\ntext\t "
		if got := RenderBody(content, source); got != content {
			t.Errorf("fallback changed plain text for %q: %q", source, got)
		}
	}
}

func TestRenderBodyHTML(t *testing.T) {
	src := "Content-Type: text/html\n\n<h1>Heading</h1><p>First.</p><p>Second.</p>"
	if got := RenderBody("Flattened", src); got != "Heading\n\nFirst.\n\nSecond." {
		t.Fatalf("got %q", got)
	}
}
