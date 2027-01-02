// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package drive

import (
	"path"
	"strings"
)

// kinds sorts files by ending into what the page can do with them. What a
// browser really plays is decided by the browser; the page says so when a
// file does not play.
var kinds = map[string]string{
	".mp4": "video", ".m4v": "video", ".mov": "video", ".mkv": "video", ".webm": "video",
	".avi": "video", ".wmv": "video", ".ts": "video", ".m2ts": "video", ".mpg": "video", ".mpeg": "video", ".ogv": "video",
	".mp3": "audio", ".m4a": "audio", ".aac": "audio", ".flac": "audio", ".wav": "audio", ".ogg": "audio", ".opus": "audio",
	".jpg": "image", ".jpeg": "image", ".png": "image", ".gif": "image", ".webp": "image", ".avif": "image", ".bmp": "image", ".svg": "image",
	".txt": "text", ".md": "text", ".log": "text", ".csv": "text", ".json": "text", ".xml": "text", ".ini": "text", ".nfo": "text",
	".srt": "subtitle", ".vtt": "subtitle",
	".pdf": "pdf",
}

// KindOf returns video, audio, image, text, subtitle, pdf or file.
func KindOf(name string) string {
	if k, ok := kinds[strings.ToLower(path.Ext(name))]; ok {
		return k
	}
	return "file"
}

// mimeTypes are the content types the stream answers with. An image that
// could carry script (SVG) is never shown inline (see server).
var mimeTypes = map[string]string{
	".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".mkv": "video/x-matroska",
	".webm": "video/webm", ".ogv": "video/ogg", ".ts": "video/mp2t", ".avi": "video/x-msvideo",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac",
	".wav": "audio/wav", ".ogg": "audio/ogg", ".opus": "audio/ogg",
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif", ".bmp": "image/bmp",
	".vtt": "text/vtt", ".pdf": "application/pdf",
}

// MimeOf returns the content type for a file name, or
// application/octet-stream.
func MimeOf(name string) string {
	if m, ok := mimeTypes[strings.ToLower(path.Ext(name))]; ok {
		return m
	}
	return "application/octet-stream"
}
