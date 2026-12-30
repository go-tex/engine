// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// \lstinputlisting[opts]{file} typesets a file's lines as a listing.
//
// Sources opened: listings.dtx (CTAN, listings 1.10) — the user guide entries for
// linerange (":2380": ranges "first-last", comma separated, sorted, non
// intersecting; a missing first means line 1, a missing last the end of the file,
// a single number one line), consecutivenumbers (":2398": default true, numbers
// run 1,2,3… across ALL ranges; false gives each range its own numbering),
// firstnumber (":2747": auto = "a stand alone file begins with the number
// corresponding to the first input line"), and the code of \lst@GetLineInterval /
// \lst@GLI@ (":13949"–":14016"), which supplies the defaults firstline=1,
// lastline=9999999 when linerange is empty.
//
// ⛔ Before this existed \lstinputlisting was an UNDEFINED control sequence, so the
// "[language=python,linerange=1-40,…]" option list and the file name were typeset
// as running text (2402.02523: six listings, one line of option text each, and the
// code itself missing). The file is read through readInput → readDocFile, the one
// gate that refuses an absolute path or a ../ walk out of the search roots (#551).

import (
	"strconv"
	"strings"
)

// lstRange is an inclusive source-line interval; last == 0 means "to the end".
type lstRange struct{ first, last int }

// parseLstLineRange parses a linerange value ("1-4,6-7,10-", braces already
// stripped). Elements that are not numeric (listings' arbitrary range MARKERS) are
// skipped: they select text, not line numbers, and nothing is printed for them
// here, the same as listings' own "9999999" placeholder until a marker matches.
func parseLstLineRange(v string) []lstRange {
	var out []lstRange
	for _, el := range strings.Split(v, ",") {
		el = strings.TrimSpace(el)
		if el == "" {
			continue
		}
		a, b, hasDash := strings.Cut(el, "-")
		a, b = strings.TrimSpace(a), strings.TrimSpace(b)
		r := lstRange{first: 1}
		if a != "" {
			n, err := strconv.Atoi(a)
			if err != nil || n < 1 {
				continue
			}
			r.first = n
		}
		switch {
		case !hasDash:
			if a == "" {
				continue
			}
			r.last = r.first
		case b != "":
			n, err := strconv.Atoi(b)
			if err != nil || n < 1 {
				continue
			}
			r.last = n
		}
		out = append(out, r)
	}
	return out
}

// splitFileLines splits file text into lines, dropping the terminator of the last
// one (a file ending in "\n" has no extra empty line) and any "\r".
func splitFileLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil // an empty file has no line (a lone "\n" is one empty line, kept)
	}
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

// selectListingLines applies the ranges of o to a file's lines and returns the
// chosen lines with the number each carries in the margin. With no range, a
// firstline/lastline pair gives one; with neither, the whole file.
func selectListingLines(all []string, o lstOptions) ([]string, []int) {
	ranges := o.lineRanges
	if len(ranges) == 0 {
		r := lstRange{first: 1, last: 0}
		if o.firstLine > 0 {
			r.first = o.firstLine
		}
		if o.lastLine > 0 {
			r.last = o.lastLine
		}
		ranges = []lstRange{r}
	}
	var lines []string
	var nums []int
	// listings reads the file in ONE pass (\lst@MSkipToFirst, listings.dtx 3947-3954):
	// a range whose first line is already behind the cursor prints from the cursor
	// on, so ranges never overlap and the output is bounded by the file's length.
	cursor := 1 // next source line not yet passed
	start := ranges[0].first
	if o.hasFirstNumber {
		start = o.firstNumber
	}
	const maxNum = 1 << 30 // a number listings' TeX counter could not hold is refused
	if start < 0 || start > maxNum-len(all) {
		start = 1
	}
	for _, r := range ranges {
		last := r.last
		if last == 0 || last > len(all) {
			last = len(all)
		}
		first := max(r.first, cursor)
		for n := first; n <= last; n++ {
			lines = append(lines, all[n-1])
			if o.nonConsecutive {
				// source line numbers (\lst@DisplayConsecutiveNumbersOrNot)
				nums = append(nums, n)
			} else {
				nums = append(nums, start+len(nums))
			}
		}
		cursor = max(cursor, last+1)
	}
	return lines, nums
}

// doLstinputlisting consumes \lstinputlisting[opts]{file} and typesets the chosen
// lines. A file the document may not read, or that is not there, typesets nothing
// (and is tallied as a missing file) — the same shape \input gives.
func (e *Engine) doLstinputlisting() {
	var opts, file string
	if len(e.lists) > 0 {
		// Inside a float, a minipage or a macro body the text was captured as TOKENS
		// and the character buffer's cursor sits past it: read the arguments from the
		// token lists (2402.02523 puts every listing in a figure).
		ts, _ := e.scanOptBracketToksNoExpand()
		opts = e.toksToString(ts)
		file = strings.TrimSpace(e.scanFileName())
	} else {
		opts, _ = e.scanRawOptBracket()
		file = strings.TrimSpace(e.scanRawBraceArg())
	}
	if file == "" {
		return
	}
	data, err := e.readInput(file)
	if err != nil {
		if e.tolerant() {
			e.recordMissingFile("lstinputlisting")
			return
		}
		e.fail("listing file not found: " + file)
		return
	}
	e.typesetListing(data, e.lstOptionsFor(opts))
}

// typesetListing typesets the lines of data that o selects. It is what
// \lstinputlisting and \inputminted do once they have read their file.
func (e *Engine) typesetListing(data []byte, o lstOptions) {
	lines, nums := selectListingLines(splitFileLines(string(data)), o)
	if len(lines) == 0 {
		return
	}
	o.lineNums = nums
	line, _ := e.lineColAt(e.bpos)
	e.renderVerbatimBlock(strings.Join(lines, "\n"), line, o)
}
