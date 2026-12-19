// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenFile(t *testing.T) {
	dir := t.TempDir()
	// The read error itself comes back, not a parse error about empty input.
	if d, err := OpenFile(filepath.Join(dir, "missing.pdf")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: err = %v (doc %v), want fs.ErrNotExist", err, d)
	}
	good := filepath.Join(dir, "good.pdf")
	if err := os.WriteFile(good, xobjPDF(t, "q Q"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := OpenFile(good)
	if err != nil {
		t.Fatal(err)
	}
	if n := d.PageCount(); n != 1 {
		t.Errorf("PageCount = %d, want 1", n)
	}
}
