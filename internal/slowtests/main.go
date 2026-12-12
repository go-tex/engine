// Command slowtests reads `go test -json` output and prints the slowest
// top-level tests, the package totals and the sum of top-level test time.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

type event struct {
	Action  string
	Package string
	Test    string
	Elapsed float64
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: slowtests <json> <topN>")
		os.Exit(2)
	}
	n, _ := strconv.Atoi(os.Args[2])
	f, err := os.Open(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	type row struct {
		name string
		sec  float64
	}
	var tests []row
	pkgs := map[string]float64{}
	var sum float64
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		var e event
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if e.Action != "pass" && e.Action != "fail" && e.Action != "skip" {
			continue
		}
		if e.Test == "" {
			pkgs[e.Package] = e.Elapsed
			continue
		}
		if strings.Contains(e.Test, "/") {
			continue
		}
		tests = append(tests, row{e.Package + "." + e.Test, e.Elapsed})
		sum += e.Elapsed
	}
	sort.Slice(tests, func(i, j int) bool { return tests[i].sec > tests[j].sec })
	fmt.Printf("top-level tests: %d, summed elapsed %.1f s\n", len(tests), sum)
	for pkg, s := range pkgs {
		fmt.Printf("package %s %.1f s\n", pkg, s)
	}
	var acc float64
	for i, t := range tests {
		if i >= n {
			break
		}
		acc += t.sec
		fmt.Printf("%4d %8.1f s  cum %8.1f  %s\n", i+1, t.sec, acc, t.name)
	}
}
