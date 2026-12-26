package imageview

import (
	"bytes"
	"encoding/binary"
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
// Windows, Java and Mach-O), scripts, packages (deb, rpm, xar, crx, snap, flatpak), links
// and help files of Windows, and certificates. An MSI is not here: it starts as the old
// Office documents do.
var riskyStarts = []string{
	"\x7fELF", "MZ", "\xca\xfe\xba\xbe", "\xcf\xfa\xed\xfe", "\xce\xfa\xed\xfe",
	"#!", "!<arch>\n", "\xed\xab\xee\xdb", "xar!", "Cr24", "hsqs", "flatpak\x00",
	"L\x00\x00\x00\x01\x14\x02\x00", "ITSF", "-----BEGIN ",
}

// viewerStarts are the first bytes of images and PDFs, which may hold any text (XML in their
// metadata). Only those that file(1) takes for them whatever follows are here.
var viewerStarts = []string{
	"\x89PNG\r\n\x1a\n", "\xff\xd8\xff", "GIF87a", "GIF89a", "%PDF-", "II*\x00", "MM\x00*", "8BPS",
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

// javaArchive reports whether the zip starting with head is told to be a Java archive, as
// file(1) does: its first entry is in META-INF, or has the extra field 0xCAFE.
func javaArchive(head []byte) bool {
	const header = 30 // of an entry, before its name and its extra field
	if len(head) < header {
		return false
	}
	if bytes.HasPrefix(head[header:], []byte("META-INF/")) {
		return true
	}
	// (file(1) looks after the name even when the extra field is empty.)
	at := header + int(binary.LittleEndian.Uint16(head[26:]))
	return at+2 > len(head) || bytes.HasPrefix(head[at:], []byte("\xfe\xca")) // (a name past what was read: not known)
}

func riskyHead(head []byte) bool {
	for _, s := range riskyStarts {
		if bytes.HasPrefix(head, []byte(s)) {
			return true
		}
	}
	if bytes.HasPrefix(head, []byte("PK\x03\x04")) {
		return javaArchive(head)
	}
	for _, s := range viewerStarts {
		if bytes.HasPrefix(head, []byte(s)) {
			return false
		}
	}
	// (Only its "risky" is taken: it calls a page starting with "BM" an image.)
	if kind := http.DetectContentType(head); strings.HasPrefix(kind, "text/html") || strings.HasPrefix(kind, "text/xml") {
		return true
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
