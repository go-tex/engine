// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"embed"
	"fmt"
	"io/fs"
	"sync"

	"github.com/go-tex/tfm"
)

// The TFM files pdfTeX reads for Latin Modern and Computer Modern text fonts,
// copied byte for byte from TeX Live (fonts/tfm/public/lm and .../cm).
// Licences: fonts/tfm/LICENSE.md.
//
//go:embed fonts/tfm/lm/*.tfm fonts/tfm/cm/*.tfm
var tfmFS embed.FS

type tfmEntry struct {
	once sync.Once
	font *tfm.Font
	err  error
}

var (
	tfmCacheMu sync.Mutex
	tfmCache   = map[string]*tfmEntry{}
)

// tfmPath is where the embedded copy of a TFM lives: Latin Modern files carry
// the encoding prefix (ec-, rm-), Computer Modern ones do not.
func tfmPath(name string) string {
	if len(name) > 3 && (name[:3] == "ec-" || name[:3] == "rm-") {
		return "fonts/tfm/lm/" + name + ".tfm"
	}
	return "fonts/tfm/cm/" + name + ".tfm"
}

// loadTFM returns the parsed TFM called name (no extension, e.g. "ec-lmr10" or
// "cmr10"), parsing it once per process. A name with no embedded file returns an
// error and never a substitute: the engine does not guess metrics.
//
// The cache is bounded by construction: a name enters it only after its
// embedded file was read, so it holds at most one entry per embedded TFM
// (a fixed set), whatever a document asks for.
func loadTFM(name string) (*tfm.Font, error) {
	tfmCacheMu.Lock()
	e, ok := tfmCache[name]
	tfmCacheMu.Unlock()
	if !ok {
		// A miss: Stat (no copy of the file) decides whether the name is
		// embedded before it may enter the cache.
		if _, err := fs.Stat(tfmFS, tfmPath(name)); err != nil {
			return nil, fmt.Errorf("engine: no embedded TFM %q", name)
		}
		tfmCacheMu.Lock()
		if e, ok = tfmCache[name]; !ok {
			e = &tfmEntry{}
			tfmCache[name] = e
		}
		tfmCacheMu.Unlock()
	}
	e.once.Do(func() {
		// The Stat above found this file in an immutable embed.FS, so the read
		// cannot fail; were it to, empty data is a parse error, never a font.
		data, _ := tfmFS.ReadFile(tfmPath(name))
		e.font, e.err = parseTFM(name, data)
	})
	return e.font, e.err
}

// parseTFM parses one TFM and names it in the error.
func parseTFM(name string, data []byte) (*tfm.Font, error) {
	f, err := tfm.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("engine: TFM %q: %w", name, err)
	}
	return f, nil
}
