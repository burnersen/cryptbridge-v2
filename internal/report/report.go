// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

// Package report writes a problem report a user can hand to the developer:
// the version, the system, the end of the log and what every part of the
// running program waits for (a goroutine dump, taken without stopping
// anything). Names of files, folders, clouds and accounts, addresses and
// paths are taken out before anything is written: the user reads the file
// and decides whether to send it; nothing is sent by the program.
package report

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"runtime/pprof"
	"strings"
	"time"
)

// logLines is how much of the end of the log goes in; maxLine cuts the
// long lines in which rclone prints whole structures.
const (
	logLines = 400
	maxLine  = 1000
)

// Info is what the program knows about itself.
type Info struct {
	Version string
	Service bool
	Started time.Time
	LogFile string
	// Dump: the goroutines of this process belong in the report (the
	// running program; not the command that writes the report alone).
	Dump bool
}

// Write writes the report to w.
func Write(w io.Writer, in Info, now time.Time) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintf(bw, "CryptCentral problem report\n")
	fmt.Fprintf(bw, "Names of files, folders, clouds and accounts, addresses and paths are taken out.\n\n")
	fmt.Fprintf(bw, "version:  %s\n", in.Version)
	fmt.Fprintf(bw, "system:   %s/%s, %s, %d CPUs\n", runtime.GOOS, runtime.GOARCH, runtime.Version(), runtime.NumCPU())
	fmt.Fprintf(bw, "service:  %v\n", in.Service)
	fmt.Fprintf(bw, "written:  %s\n", now.UTC().Format(time.RFC3339))
	if !in.Started.IsZero() {
		fmt.Fprintf(bw, "running:  %s\n", now.Sub(in.Started).Round(time.Second))
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	if in.Dump {
		fmt.Fprintf(bw, "memory:   %d MiB, %d goroutines\n", ms.Sys>>20, runtime.NumGoroutine())
	}

	fmt.Fprintf(bw, "\n===== the end of the log =====\n")
	if lines, err := tail(in.LogFile, logLines); err != nil {
		fmt.Fprintf(bw, "(the log could not be read: %s)\n", Clean(err.Error()))
	} else {
		for _, l := range lines {
			fmt.Fprintln(bw, Clean(l))
		}
	}

	if in.Dump {
		fmt.Fprintf(bw, "\n===== what every part of the program waits for =====\n")
		var b bytes.Buffer
		if err := pprof.Lookup("goroutine").WriteTo(&b, 2); err != nil {
			fmt.Fprintf(bw, "(no dump: %s)\n", err)
		} else {
			_, _ = bw.Write(dump(b.Bytes())) // ignore: errors come back from Flush
		}
	}
	return bw.Flush()
}

// tail returns the last n lines of the log, also from the file before the
// last rotation when the current one is short.
func tail(path string, n int) ([]string, error) {
	cur, err := readLines(path)
	if err != nil {
		return nil, err
	}
	if len(cur) < n {
		if old, err := readLines(path + ".1"); err == nil {
			cur = append(old, cur...)
		}
	}
	if len(cur) > n {
		cur = cur[len(cur)-n:]
	}
	return cur, nil
}

func readLines(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n"), nil
}

var (
	// Values of keys that name something of the user (log/slog text format:
	// key=value or key="quoted value").
	namedValue = regexp.MustCompile(`\b(name|path|paths|url|remote|account|user|dir|from|to|address|title|client|folder|file|host|hosts|email|mail|label|vault|q|query|target|origin|referer|where|at|object|src|dst|mount|mountpoint)=("(?:[^"\\]|\\.)*"|\S+)`)
	// Fields of Go structs printed whole (%+v), as rclone does in some
	// errors: name:Holiday.mkv.
	structField = regexp.MustCompile(`\b(name|Name|path|Path|remote|Remote|root|Root|dir|Dir|file|File|leaf|Leaf):[^\s{}]+`)
	// The start of a path inside other values (an error of the system);
	// cutPaths finds its end.
	pathStart = regexp.MustCompile(`[^\s"'=<>]*[/\\]`)
	// A new key=value after a path without quotes.
	nextKey = regexp.MustCompile(`^ [a-z_.]+=`)
	urlLike = regexp.MustCompile(`[a-z][a-z0-9+.-]*://[^\s"']+`)
	ipv4    = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b`)
	// Four colons at least, or "::": never a time of day (15:08:01).
	ipv6      = regexp.MustCompile(`\[?(?:(?:[0-9a-fA-F]{1,4}:){4,7}[0-9a-fA-F]{1,4}|[0-9a-fA-F:]*::[0-9a-fA-F:]*[0-9a-fA-F])\]?(?::\d+)?`)
	emailLike = regexp.MustCompile(`[^\s"'<>@]+@[^\s"'<>@]+\.[A-Za-z]{2,}`)
)

// Clean takes names, paths and addresses out of a line of the log.
func Clean(line string) string {
	line = namedValue.ReplaceAllString(line, "$1=…")
	line = structField.ReplaceAllString(line, "$1:…")
	line = emailLike.ReplaceAllString(line, "<mail>")
	line = urlLike.ReplaceAllString(line, "<address>")
	line = cutPaths(line)
	line = ipv4.ReplaceAllString(line, "<ip>")
	line = ipv6.ReplaceAllString(line, "<ip>")
	if len(line) > maxLine {
		line = strings.ToValidUTF8(line[:maxLine], "") + " …(cut)"
	}
	return line
}

// cutPaths replaces every path with <path>. A path may hold spaces (a file
// name), so it ends only at ": " (Go's errors put it before the reason), a
// quote, the end of the line or the next key=value.
func cutPaths(line string) string {
	var out strings.Builder
	for {
		loc := pathStart.FindStringIndex(line)
		if loc == nil {
			out.WriteString(line)
			return out.String()
		}
		out.WriteString(line[:loc[0]] + "<path>")
		end := loc[1]
		for end < len(line) {
			c := line[end]
			if c == '"' || c == '\'' || c == '<' || c == '>' || strings.HasPrefix(line[end:], ": ") || nextKey.MatchString(line[end:]) {
				break
			}
			end++
		}
		line = line[end:]
	}
}

// dump shortens a goroutine dump: the frames of the runtime itself and the
// paths of the source files on the build machine say nothing.
func dump(b []byte) []byte {
	var out bytes.Buffer
	for _, l := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "/") || strings.HasPrefix(l, "\t") && strings.Contains(t, ".go:") {
			// "\t/path/file.go:123 +0x45": keep only file.go:123
			if i := strings.LastIndexAny(t, "/\\"); i >= 0 {
				t = t[i+1:]
			}
			if j := strings.Index(t, " +0x"); j >= 0 {
				t = t[:j]
			}
			out.WriteString("\t" + t + "\n")
			continue
		}
		out.WriteString(l + "\n")
	}
	return out.Bytes()
}

// FileName is the name of a report written at now.
func FileName(now time.Time) string {
	return "cryptcentral-report-" + now.Format("20060102-1504") + ".txt"
}
