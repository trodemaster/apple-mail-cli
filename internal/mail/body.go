// Ported from mail-app-cli (https://github.com/intelligrit/mail-app-cli),
// Copyright (c) 2025 Robert Melton, under the MIT License; see NOTICE.
// Modified for amail.

package mail

import (
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"

	"golang.org/x/net/html/charset"
)

const maxBodyBytes = 8 << 20

// RenderBody returns the text to show for a message: text rendered locally
// from its HTML part when the raw source has one, otherwise Mail's own
// plain-text content. Rendering never fetches remote content, and the raw
// MIME source is never returned.
func RenderBody(content, source string) string {
	if body := htmlBody(source); body != "" {
		if text := htmlToText(body); text != "" {
			return text
		}
	}
	return content
}

// htmlBody selects the HTML body, never an HTML attachment or forwarded email.
// Missing, oversized, or malformed MIME leaves Mail's original text untouched.
func htmlBody(source string) string {
	if source == "" || len(source) > maxBodyBytes {
		return ""
	}
	msg, err := mail.ReadMessage(strings.NewReader(source))
	if err != nil {
		return ""
	}
	body, err := findHTML(textproto.MIMEHeader(msg.Header), msg.Body, 0)
	if err != nil {
		return ""
	}
	return body
}

func findHTML(header textproto.MIMEHeader, body io.Reader, depth int) (string, error) {
	if depth > 32 {
		return "", nil
	}
	contentType := header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/plain"
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "", err
	}
	disposition, dispParams, _ := mime.ParseMediaType(header.Get("Content-Disposition"))
	if disposition == "attachment" || dispParams["filename"] != "" || params["name"] != "" {
		return "", nil
	}
	if strings.HasPrefix(mediaType, "multipart/") {
		reader := multipart.NewReader(body, params["boundary"])
		var selected string
		for {
			part, err := reader.NextRawPart()
			if err == io.EOF {
				return selected, nil
			}
			if err != nil {
				return "", err
			}
			partType, partParams, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
			partDisposition, partDispParams, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			if partDisposition == "attachment" || partDispParams["filename"] != "" || partParams["name"] != "" ||
				(partType != "" && partType != "text/html" && partType != "text/plain" && !strings.HasPrefix(partType, "multipart/")) {
				continue
			}
			// Related parts after the root are resources, not alternate bodies.
			if mediaType == "multipart/related" && params["start"] != "" &&
				part.Header.Get("Content-ID") != params["start"] {
				continue
			}
			html, err := findHTML(part.Header, part, depth+1)
			if err != nil {
				return "", err
			}
			if html != "" {
				selected = html
			}
			// Alternative is ordered by increasing preference. Other multiparts
			// use their first body; later inline documents aren't the message.
			if mediaType != "multipart/alternative" {
				return selected, nil
			}
		}
	}
	if mediaType != "text/html" {
		return "", nil
	}
	switch strings.ToLower(strings.TrimSpace(header.Get("Content-Transfer-Encoding"))) {
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	case "", "7bit", "8bit", "binary":
	default:
		return "", nil
	}
	// Respect the MIME charset first, then HTML metadata and UTF-8 detection.
	if label := params["charset"]; label != "" {
		body, err = charset.NewReaderLabel(label, body)
	} else {
		body, err = charset.NewReader(body, contentType)
	}
	if err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(body, maxBodyBytes+1))
	if err != nil || len(data) > maxBodyBytes {
		return "", err
	}
	return string(data), nil
}
