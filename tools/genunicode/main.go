// Command genunicode generates the Unicode 3.0 category tables used by lexer.
// It intentionally reads the official UnicodeData.txt supplied by the caller;
// the source data is not fetched at build time and is not a runtime dependency.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/format"
	"os"
	"sort"
	"strconv"
	"strings"
)

type interval struct {
	lo rune
	hi rune
}

type pendingRange struct {
	lo       rune
	name     string
	category string
}

func main() {
	input := flag.String("input", "", "path to Unicode 3.0.0 UnicodeData.txt")
	output := flag.String("output", "lexer/unicode_3_0.go", "generated Go file")
	flag.Parse()
	if *input == "" {
		fmt.Fprintln(os.Stderr, "genunicode: -input is required")
		os.Exit(2)
	}
	tables, err := readUnicodeData(*input)
	if err != nil {
		fmt.Fprintln(os.Stderr, "genunicode:", err)
		os.Exit(1)
	}
	source, err := render(tables)
	if err != nil {
		fmt.Fprintln(os.Stderr, "genunicode:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*output, source, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "genunicode:", err)
		os.Exit(1)
	}
}

type categoryTables struct {
	start    []interval
	cont     []interval
	graphic  []interval
	spaceSep []interval
}

func readUnicodeData(path string) (categoryTables, error) {
	file, err := os.Open(path)
	if err != nil {
		return categoryTables{}, err
	}
	defer file.Close()

	var tables categoryTables
	var pending *pendingRange
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		fields := strings.Split(scanner.Text(), ";")
		if len(fields) < 3 {
			return categoryTables{}, fmt.Errorf("%s:%d: expected at least three fields", path, lineNo)
		}
		codePoint, err := strconv.ParseInt(fields[0], 16, 32)
		if err != nil {
			return categoryTables{}, fmt.Errorf("%s:%d: invalid code point: %w", path, lineNo, err)
		}
		// UnicodeData contains records for surrogate code points (category Cs).
		// They are valid code-point records but not Unicode scalar values, and
		// none of the M lexical category sets includes Cs. Preserve those rows
		// while rejecting values outside the Unicode code-point range.
		if codePoint < 0 || codePoint > 0x10FFFF {
			return categoryTables{}, fmt.Errorf("%s:%d: code point U+%X is outside the Unicode range", path, lineNo, codePoint)
		}
		name, category := fields[1], fields[2]
		firstSuffix, lastSuffix := ", First>", ", Last>"
		if strings.HasSuffix(name, firstSuffix) {
			if pending != nil {
				return categoryTables{}, fmt.Errorf("%s:%d: nested First range", path, lineNo)
			}
			baseName := strings.TrimSuffix(name, firstSuffix)
			if baseName == "" {
				return categoryTables{}, fmt.Errorf("%s:%d: empty First range name", path, lineNo)
			}
			pending = &pendingRange{lo: rune(codePoint), name: baseName, category: category}
			continue
		}

		lo, hi := rune(codePoint), rune(codePoint)
		if strings.HasSuffix(name, lastSuffix) {
			if pending == nil {
				return categoryTables{}, fmt.Errorf("%s:%d: Last without First", path, lineNo)
			}
			baseName := strings.TrimSuffix(name, lastSuffix)
			if pending.name != baseName || pending.category != category || pending.lo >= rune(codePoint) {
				return categoryTables{}, fmt.Errorf("%s:%d: mismatched First/Last range", path, lineNo)
			}
			lo, pending = pending.lo, nil
		} else if pending != nil {
			return categoryTables{}, fmt.Errorf("%s:%d: expected Last after First range", path, lineNo)
		}

		if isStartCategory(category) {
			tables.start = append(tables.start, interval{lo, hi})
		}
		if isStartCategory(category) || isContinueOnlyCategory(category) {
			tables.cont = append(tables.cont, interval{lo, hi})
		}
		if isGraphicCategory(category) {
			tables.graphic = append(tables.graphic, interval{lo, hi})
		}
		if category == "Zs" {
			tables.spaceSep = append(tables.spaceSep, interval{lo, hi})
		}
	}
	if err := scanner.Err(); err != nil {
		return categoryTables{}, err
	}
	if pending != nil {
		return categoryTables{}, fmt.Errorf("%s: unterminated First/Last range", path)
	}

	tables.start = merge(tables.start)
	tables.cont = merge(tables.cont)
	tables.graphic = merge(tables.graphic)
	tables.spaceSep = merge(tables.spaceSep)
	return tables, nil
}

func isStartCategory(category string) bool {
	switch category {
	case "Lu", "Ll", "Lt", "Lm", "Lo", "Nl":
		return true
	default:
		return false
	}
}

func isContinueOnlyCategory(category string) bool {
	switch category {
	case "Nd", "Pc", "Mn", "Mc", "Cf":
		return true
	default:
		return false
	}
}

func isGraphicCategory(category string) bool {
	if category == "Zs" {
		return true
	}
	if len(category) != 2 {
		return false
	}
	switch category[0] {
	case 'L', 'M', 'N', 'P', 'S':
		return true
	default:
		return false
	}
}

func merge(ranges []interval) []interval {
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].lo < ranges[j].lo })
	merged := make([]interval, 0, len(ranges))
	for _, current := range ranges {
		n := len(merged)
		if n > 0 && current.lo <= merged[n-1].hi+1 {
			if current.hi > merged[n-1].hi {
				merged[n-1].hi = current.hi
			}
			continue
		}
		merged = append(merged, current)
	}
	return merged
}

func render(tables categoryTables) ([]byte, error) {
	var b strings.Builder
	b.WriteString("// Code generated by tools/genunicode; DO NOT EDIT.\n")
	b.WriteString("// Source: unicode-org/unicodetools, commit 013a5971c6dd7b2129a4048a58a0db38d289f2dd\n")
	b.WriteString("// Path: unicodetools/data/ucd/3.0.0-Update/UnicodeData.txt\n")
	b.WriteString("// Input: UnicodeData-3.0.0.txt\n")
	b.WriteString("// M lexical Unicode categories are pinned to Unicode 3.0.0.\n")
	b.WriteString("package lexer\n\n")
	b.WriteString("type runeRange struct { lo, hi rune }\n\n")
	writeTable(&b, "unicode30IdentifierStart", tables.start)
	writeTable(&b, "unicode30IdentifierContinue", tables.cont)
	b.WriteString(`func inRuneRanges(r rune, ranges []runeRange) bool {
	lo, hi := 0, len(ranges)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if r < ranges[mid].lo { hi = mid } else if r > ranges[mid].hi { lo = mid+1 } else { return true }
	}
	return false
}

// Unicode 3.0 Graphic characters are categories L, M, N, P, S and Zs.
`)
	writeTable(&b, "unicode30Graphic", tables.graphic)
	b.WriteString("// Unicode 3.0 space separators (Zs), used by M whitespace classification.\n")
	writeTable(&b, "unicode30SpaceSeparator", tables.spaceSep)
	return format.Source([]byte(b.String()))
}

func writeTable(b *strings.Builder, name string, ranges []interval) {
	fmt.Fprintf(b, "var %s = [...]runeRange{\n", name)
	for _, r := range ranges {
		fmt.Fprintf(b, "\t{0x%X, 0x%X},\n", r.lo, r.hi)
	}
	b.WriteString("}\n\n")
}
