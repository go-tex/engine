// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"os"

	"github.com/go-pdfkit/reader"
)

// OpenFile reads the file at path and opens it as a PDF. A file that cannot be
// read is an error here, distinct from a file that is not a PDF.
func OpenFile(path string) (*reader.Document, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Open(b)
}
