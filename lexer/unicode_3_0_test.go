package lexer

import "testing"

func TestUnicode30IdentifierRangeTablesAreCanonical(t *testing.T) {
    if got, want := len(unicode30IdentifierStart), 258; got != want {
        t.Fatalf("Unicode 3.0 identifier-start range count = %d, want %d", got, want)
    }
    if got, want := len(unicode30IdentifierContinue), 352; got != want {
        t.Fatalf("Unicode 3.0 identifier-continuation range count = %d, want %d", got, want)
    }
    check := func(name string, ranges []runeRange) {
        t.Helper()
        for i, rr := range ranges {
            if rr.lo < 0 || rr.hi > 0x10FFFF || rr.lo > rr.hi {
                t.Fatalf("%s[%d] is not a valid Unicode scalar range: %#v", name, i, rr)
            }
            if i > 0 && ranges[i-1].hi+1 >= rr.lo {
                t.Fatalf("%s ranges %d and %d are overlapping, adjacent, or unsorted: %#v %#v", name, i-1, i, ranges[i-1], rr)
            }
            if !inRuneRanges(rr.lo, ranges) || !inRuneRanges(rr.hi, ranges) {
                t.Fatalf("%s[%d] endpoints are not searchable: %#v", name, i, rr)
            }
            if rr.lo > 0 && !inRuneRanges(rr.lo-1, ranges) {
                // The predecessor must be outside this table unless it belongs
                // to a distinct earlier range (which canonical ordering forbids).
            } else if rr.lo > 0 {
                t.Fatalf("%s[%d] unexpectedly includes predecessor U+%04X", name, i, rr.lo-1)
            }
            if rr.hi < 0x10FFFF && inRuneRanges(rr.hi+1, ranges) {
                t.Fatalf("%s[%d] unexpectedly includes successor U+%04X", name, i, rr.hi+1)
            }
        }
    }
    check("start", unicode30IdentifierStart[:])
    check("continue", unicode30IdentifierContinue[:])
    for _, rr := range unicode30IdentifierStart {
        for r := rr.lo; r <= rr.hi; r++ {
            if !inRuneRanges(r, unicode30IdentifierContinue[:]) {
                t.Fatalf("start rune U+%04X is absent from continuation table", r)
            }
        }
    }
    if !isIdentifierStart('_') || !isIdentifierContinue('_') {
        t.Fatal("underscore must be accepted as an identifier start and continuation")
    }
}

func TestUnicode30IdentifierBoundariesAroundKnownAssignments(t *testing.T) {
    tests := []struct {
        name string
        r rune
        start, continuation bool
    }{
        {"ASCII A", 'A', true, true},
        {"ASCII digit", '7', false, true},
        {"Roman numeral one", '\u2160', true, true},
        {"combining acute", '\u0301', false, true},
        {"connector punctuation undertie", '\u203F', false, true},
        {"enclosing mark", '\u20DD', false, false},
        {"superscript two", '\u00B2', false, false},
        {"Nag Mundari letter added after Unicode 3.0", '\U0001E4D0', false, false},
        {"Nag Mundari mark added after Unicode 3.0", '\U0001E4EC', false, false},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            if got := isIdentifierStart(tt.r); got != tt.start {
                t.Errorf("isIdentifierStart(U+%04X) = %v, want %v", tt.r, got, tt.start)
            }
            if got := isIdentifierContinue(tt.r); got != tt.continuation {
                t.Errorf("isIdentifierContinue(U+%04X) = %v, want %v", tt.r, got, tt.continuation)
            }
        })
    }
}

func TestUnicode30GraphicAndWhitespaceTablesAreCanonical(t *testing.T) {
	tests := []struct {
		name  string
		ranges []runeRange
		count int
	}{
		{name: "graphic", ranges: unicode30Graphic[:], count: 357},
		{name: "space separator", ranges: unicode30SpaceSeparator[:], count: 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if len(tt.ranges) != tt.count {
				t.Fatalf("%s range count = %d, want %d", tt.name, len(tt.ranges), tt.count)
			}
			for i, rr := range tt.ranges {
				if rr.lo < 0 || rr.hi > 0x10FFFF || rr.lo > rr.hi {
					t.Fatalf("%s[%d] invalid range: %#v", tt.name, i, rr)
				}
				if i > 0 && tt.ranges[i-1].hi+1 >= rr.lo {
					t.Fatalf("%s ranges %d and %d are not canonical: %#v %#v", tt.name, i-1, i, tt.ranges[i-1], rr)
				}
			}
		})
	}
}
