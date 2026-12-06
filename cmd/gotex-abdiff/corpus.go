// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"strconv"
	"strings"
)

// Paper is one corpus entry: where it lives, and how many pages the reference
// engine sets it in.
type Paper struct {
	ID      string // the directory's base name, which is how a report names it
	Dir     string // the directory to compile in
	RefPage int    // the reference's page count
}

// loadCorpus reads the two files the corpus is kept in and pairs them.
//
// ⛔ THE PAIRING IS POSITIONAL, and that is the whole reason this function
// exists. The reference file holds page counts, one per line, with NO identifier
// — line n belongs to line n of the list. Read as a map keyed by paper id it
// yields nothing at all, and a measurement then reports "0 exact, Σ 0", which
// reads exactly like a perfect score. That happened; the control below is why it
// cannot happen again:
//
//   - the two files must have the SAME number of entries, and the error names
//     both counts rather than silently truncating to the shorter;
//   - every path must resolve to a directory that exists, so a stale list cannot
//     quietly shrink the population.
func loadCorpus(listPath, refsPath string) ([]Paper, error) {
	return loadCorpusRemap(listPath, refsPath, "")
}

// remapPrefix rewrites the leading directory of a corpus path. spec is
// "OLD=NEW": a path equal to OLD or under OLD/ moves under NEW, anything else is
// an error rather than a path left pointing at the other machine. An empty spec
// changes nothing. This is what lets a list written on one host (absolute
// /Users/Shared/... paths) drive a run on another one that holds a copy.
//
// All three of OLD, NEW and the path are cleaned (separators made "/", then
// path.Clean) BEFORE matching, so "/a/b/../../etc" is judged as "/etc" and
// refused for OLD=/a/b; a result therefore never climbs out of NEW. OLD of "/"
// is refused: it would match every absolute path and contain nothing. On
// Windows a backslash spelling of any of them works, and the result uses the
// platform's separators.
func remapPrefix(spec, path string) (string, error) {
	if spec == "" {
		return path, nil
	}
	oldP, newP, ok := strings.Cut(spec, "=")
	if !ok || oldP == "" || newP == "" {
		return "", fmt.Errorf("-remap %q: want OLD=NEW with both non-empty", spec)
	}
	if isUNC(oldP) || isUNC(newP) {
		return "", fmt.Errorf("-remap %q: UNC paths (\\\\server\\share) are not supported; map the share to a drive or a mount point", spec)
	}
	oldP, newP = pathpkg.Clean(filepath.ToSlash(oldP)), pathpkg.Clean(filepath.ToSlash(newP))
	if oldP == "/" || isDriveRoot(oldP) {
		return "", fmt.Errorf("-remap %q: OLD must name a directory, not a filesystem or drive root (it would match every path)", spec)
	}
	orig := path
	if isUNC(path) {
		return "", fmt.Errorf("-remap %q: corpus path %s is a UNC path, which is not supported", spec, orig)
	}
	path = pathpkg.Clean(filepath.ToSlash(path))
	if path == oldP {
		return filepath.FromSlash(newP), nil
	}
	if rest, found := strings.CutPrefix(path, oldP+"/"); found {
		return filepath.FromSlash(pathpkg.Join(newP, rest)), nil
	}
	return "", fmt.Errorf("-remap %q: corpus path %s is not under %s", spec, orig, oldP)
}

// isUNC reports whether p starts with two separators of either kind. path.Clean
// would collapse that prefix into one slash and turn \\srv\share\x into the
// drive-rooted \srv\share\x, so such a path is refused rather than cleaned.
func isUNC(p string) bool {
	p = filepath.ToSlash(p)
	// "//" alone is only the root, spelled oddly; the root refusal names it.
	return strings.HasPrefix(p, "//") && strings.Trim(p, "/") != ""
}

// isDriveRoot reports whether p, already slash-cleaned, is a bare drive letter
// ("C:", which is what path.Clean makes of "C:/" and "C:\").
func isDriveRoot(p string) bool {
	return len(p) == 2 && p[1] == ':' && (p[0]|0x20 >= 'a' && p[0]|0x20 <= 'z')
}

// loadCorpusRemap is loadCorpus with every list path passed through remapPrefix.
func loadCorpusRemap(listPath, refsPath, remap string) ([]Paper, error) {
	list, err := nonEmptyLines(listPath)
	if err != nil {
		return nil, err
	}
	refs, err := nonEmptyLines(refsPath)
	if err != nil {
		return nil, err
	}
	if len(list) != len(refs) {
		return nil, fmt.Errorf("corpus list has %d entries and the reference file %d: they are paired BY POSITION, so they must match", len(list), len(refs))
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("corpus list %s is empty", listPath)
	}
	out := make([]Paper, 0, len(list))
	for i, l := range list {
		l, err := remapPrefix(remap, l)
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %w", listPath, i+1, err)
		}
		// A remapped path carries the platform's separator, so trim both.
		dir := strings.TrimRight(strings.TrimSuffix(l, "main.tex"), "/"+string(filepath.Separator))
		n, err := strconv.Atoi(refs[i])
		if err != nil {
			return nil, fmt.Errorf("%s line %d: reference page count %q is not a number", refsPath, i+1, refs[i])
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("%s line %d: %s is not a directory", listPath, i+1, dir)
		}
		out = append(out, Paper{ID: filepath.Base(dir), Dir: dir, RefPage: n})
	}
	return out, nil
}

func nonEmptyLines(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out, nil
}
