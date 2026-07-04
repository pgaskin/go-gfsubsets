package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"go/format"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/rangetable"
)

const (
	Version    = "v2025.11.04"
	Commit     = "cd9c5afa08c8b7998dbe013d9246dc3ff743af2e"
	Repository = "googlefonts/nam-files"
)

var License = unindent(4, `
	Copyright 2017-2022 Google Inc. All Rights Reserved.

	Licensed under the Apache License, Version 2.0 (the "License");
	you may not use this file except in compliance with the License.
	You may obtain a copy of the License at

		http://www.apache.org/licenses/LICENSE-2.0

	Unless required by applicable law or agreed to in writing, software
	distributed under the License is distributed on an "AS-IS" BASIS,
	WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
	See the License for the specific language governing permissions and
	limitations under the License.
`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	nams, err := fetch()
	if err != nil {
		return fmt.Errorf("fetch nams: %w", err)
	}

	var src bytes.Buffer
	fmt.Fprintf(&src, "// Code generated from github.com/%s@%s (%.10s) by internal/generate.go. DO NOT EDIT.\n", Repository, Version, Commit)

	fmt.Fprintf(&src, "\n")
	for line := range strings.Lines(License) {
		fmt.Fprintf(&src, "// %s", line)
	}
	fmt.Fprintf(&src, "\n\n")

	fmt.Fprintf(&src, "package gfsubsets\n")
	fmt.Fprintf(&src, "\nimport %q\n", "unicode")

	fmt.Fprintf(&src, "\nvar Subsets = map[string]*unicode.RangeTable{\n")
	for _, name := range slices.Sorted(maps.Keys(nams)) {
		fmt.Fprintf(&src, "%q: %s,\n", name, pascalCase(name))
	}
	fmt.Fprintf(&src, "}\n")

	fmt.Fprintf(&src, "\nvar (\n")
	for _, name := range slices.Sorted(maps.Keys(nams)) {
		fmt.Fprintf(&src, "%s = _%s\n", pascalCase(name), pascalCase(name))
	}
	fmt.Fprintf(&src, ")\n")

	fmt.Fprintf(&src, "\nvar (\n")
	for _, name := range slices.Sorted(maps.Keys(nams)) {
		runes, err := parse(nams[name])
		if err != nil {
			return fmt.Errorf("parse nam: %w", err)
		}
		rt := rangetable.New(runes...)
		fmt.Fprintf(&src, "_%s = %#v\n", pascalCase(name), rt)
	}
	fmt.Fprintf(&src, ")\n")

	buf, err := format.Source(src.Bytes())
	if err != nil {
		return fmt.Errorf("format: %w", err)
	}
	if err := os.WriteFile("nam.go", buf, 0644); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

// fetch fetches all nam files.
func fetch() (map[string]string, error) {
	resp, err := http.Get("https://github.com/" + Repository + "/archive/" + Commit + ".tar.gz")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("response status %d", resp.StatusCode)
	}

	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		return nil, err
	}

	var (
		tr   = tar.NewReader(zr)
		nams = map[string]string{}
	)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}

		m, err := path.Match("*/Lib/gfsubsets/data/*.nam", path.Clean(h.Name))
		if err != nil {
			return nil, fmt.Errorf("match %q: %w", h.Name, err)
		}
		if !m {
			continue
		}

		name := path.Base(h.Name)
		if name == "test.nam" {
			continue
		}

		name, ok := strings.CutSuffix(name, "_unique-glyphs.nam")
		if !ok {
			return nil, fmt.Errorf("invalid nam filename %q", h.Name)
		}

		buf, err := io.ReadAll(tr)
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", h.Name, err)
		}

		nams[name] = string(buf)
	}
	if len(nams) == 0 {
		return nil, fmt.Errorf("no nam files found")
	}
	if len(nams["latin"]) == 0 || len(nams["latin-ext"]) == 0 {
		return nil, fmt.Errorf("missing nam files")
	}
	return nams, nil
}

// parse parses a simplified (no directives or ranges) nam file.
func parse(b string) ([]rune, error) {
	var r []rune
	for line := range strings.Lines(b) {
		line, _, _ := strings.Cut(strings.TrimSpace(line), "#")
		if line == "" {
			continue
		}
		codepoint, _, _ := strings.Cut(line, " ")
		if strings.HasPrefix(codepoint, "@") {
			return nil, fmt.Errorf("unexpected directive %q in simplified nam", codepoint)
		}
		if strings.HasPrefix(codepoint, "-") {
			return nil, fmt.Errorf("unexpected exclude %q in simplified nam", codepoint)
		}
		if strings.Contains(codepoint, "..") {
			return nil, fmt.Errorf("unexpected range %q in simplified nam", codepoint)
		}
		if !strings.HasPrefix(codepoint, "0x") {
			return nil, fmt.Errorf("unexpected non-hex %q codepoint in simplified nam", codepoint)
		}
		n, err := strconv.ParseInt(codepoint, 0, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid codepoint %q: %w", codepoint, err)
		}
		r = append(r, rune(n))
	}
	return r, nil
}

func pascalCase(s string) string {
	var (
		out   = make([]rune, 0, len(s))
		lower bool
	)
	for _, r := range s {
		if r == '-' {
			lower = false
			continue
		}
		if lower {
			out = append(out, r)
		} else {
			out = append(out, unicode.ToUpper(r))
			lower = true
		}
	}
	return string(out)
}

func unindent(tab int, s string) string {
	var ok bool
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s, ok = strings.CutPrefix(s, "\n")
	if !ok {
		panic("missing leading newline")
	}
	s, ok = strings.CutSuffix(s, "\n")
	if !ok {
		panic("missing trailing newline")
	}
	t := strings.TrimLeft(s, " \t")
	if len(t) == len(s) {
		panic("missing indentation")
	} else {
		t = s[:len(s)-len(t)]
	}
	var b strings.Builder
	for line := range strings.Lines(s) {
		if strings.TrimSpace(line) == "" {
			b.WriteByte('\n')
			continue
		}
		line, ok = strings.CutPrefix(line, t)
		if !ok {
			panic("missing indentation on line")
		}
		if tab > 0 {
			for line[0] == '\t' {
				for range tab {
					b.WriteByte(' ')
				}
				line = line[1:]
			}
		}
		b.WriteString(line)
	}
	return b.String()
}
