package imageview

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
)

// Linux decides the application of a file by its content when its name does not say its
// type, and without a desktop environment xdg-open asks file(1), which looks at the content
// whatever the name is: a page named "report" (or "report.txt") opens in the browser.

const (
	// sniffLen is how much of the start of a file is looked at: more than the 4 KiB in
	// which file(1) searches for a tag, and the 256 bytes of the shared MIME database.
	sniffLen = 8 << 10
	// isoOffset is where an ISO 9660 image says that it is one.
	isoOffset = 0x8001
)

// riskyStarts are the first bytes of the kinds of riskyExts told by them: programs (ELF,
// Windows, Java and Mach-O), scripts, packages (deb, rpm, xar, crx), links of Windows, and
// certificates.
var riskyStarts = []string{
	"\x7fELF", "MZ", "\xca\xfe\xba\xbe", "\xcf\xfa\xed\xfe", "\xce\xfa\xed\xfe",
	"#!", "!<arch>\n", "\xed\xab\xee\xdb", "xar!", "Cr24",
	"L\x00\x00\x00\x01\x14\x02\x00", "-----BEGIN ",
}

// riskyTexts are looked for in the whole start of a file, as file(1) does (lower case,
// each run of white space one space).
var riskyTexts = []string{
	"<!doctype", "<?xml", "<?php", "<svg", "<a href", "<iframe",
	"[desktop entry]", "[internetshortcut]", "[flatpak ref]", "[flatpak repo]",
}

// riskyTags are looked for like riskyTexts, but as whole names ("<head>", not "<header.h>").
var riskyTags = []string{"<html", "<head", "<title", "<body", "<script", "<style", "<table", "<h1"}

// riskyContent reports whether what path holds is of a kind that riskyExts lists. A file
// that cannot be read is.
func riskyContent(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	head := make([]byte, sniffLen)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return true
	}
	head = head[:n]
	iso := make([]byte, 5)
	if n, _ := f.ReadAt(iso, isoOffset); string(iso[:n]) == "CD001" {
		return true
	}
	return riskyHead(head)
}

func riskyHead(head []byte) bool {
	for _, s := range riskyStarts {
		if bytes.HasPrefix(head, []byte(s)) {
			return true
		}
	}
	// A Java archive is a zip whose first entry is (in) META-INF.
	if bytes.HasPrefix(head, []byte("PK\x03\x04")) {
		return len(head) > 30 && bytes.HasPrefix(head[30:], []byte("META-INF/"))
	}
	kind := http.DetectContentType(head)
	switch {
	case strings.HasPrefix(kind, "text/html"), strings.HasPrefix(kind, "text/xml"):
		return true
	case !strings.HasPrefix(kind, "text/") && kind != "application/octet-stream":
		return false // an image, a PDF, a video…: whatever text it holds
	}
	// Without the zeros, UTF-16 reads as the ASCII it holds.
	text := bytes.ReplaceAll(head, []byte{0}, nil)
	text = bytes.ToLower(bytes.Join(bytes.Fields(text), []byte(" ")))
	for _, s := range riskyTexts {
		if bytes.Contains(text, []byte(s)) {
			return true
		}
	}
	for _, s := range riskyTags {
		for rest := text; ; {
			i := bytes.Index(rest, []byte(s))
			if i < 0 {
				break
			}
			rest = rest[i+len(s):]
			if len(rest) == 0 || rest[0] == '>' || rest[0] == ' ' || rest[0] == '/' {
				return true
			}
		}
	}
	return false
}
