// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenFile(t *testing.T) {
	dir := t.TempDir()
	if d, err := OpenFile(filepath.Join(dir, "missing.pdf")); err == nil {
		t.Errorf("a missing file opened: %v", d)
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
