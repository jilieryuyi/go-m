package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUnicodeCategorySets(t *testing.T) {
	for _, category := range []string{"Lu", "Ll", "Lt", "Lm", "Lo", "Nl"} {
		if !isStartCategory(category) {
			t.Errorf("%s should be an identifier-start category", category)
		}
	}
	for _, category := range []string{"Nd", "Pc", "Mn", "Mc", "Cf"} {
		if !isContinueOnlyCategory(category) {
			t.Errorf("%s should be an identifier-continuation category", category)
		}
	}
	for _, category := range []string{"L", "M", "N", "P", "S"} {
		if !isGraphicCategory(category + "u") {
			t.Errorf("%su should be Graphic", category)
		}
	}
	if !isGraphicCategory("Zs") || isGraphicCategory("Cf") || isGraphicCategory("Cc") {
		t.Fatal("Graphic category membership is incorrect")
	}
}

func TestMergeCombinesAdjacentAndOverlappingRanges(t *testing.T) {
	got := merge([]interval{{lo: 8, hi: 10}, {lo: 1, hi: 3}, {lo: 3, hi: 5}, {lo: 6, hi: 7}, {lo: 12, hi: 12}})
	want := []interval{{lo: 1, hi: 10}, {lo: 12, hi: 12}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merge() = %#v, want %#v", got, want)
	}
}

func TestReadUnicodeDataExpandsFirstLastRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "UnicodeData.txt")
	data := "0041;LATIN CAPITAL LETTER A;Lu;0;L;;;;;N;;;;0061;\n" +
		"3400;<CJK Ideograph Extension A, First>;Lo;0;L;;;;;N;;;;;\n" +
		"3402;<CJK Ideograph Extension A, Last>;Lo;0;L;;;;;N;;;;;\n" +
		"2000;EN QUAD;Zs;0;WS;;;;;N;;;;;\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	tables, err := readUnicodeData(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tables.start, []interval{{lo: 0x41, hi: 0x41}, {lo: 0x3400, hi: 0x3402}}) {
		t.Fatalf("start ranges = %#v", tables.start)
	}
	if !reflect.DeepEqual(tables.spaceSep, []interval{{lo: 0x2000, hi: 0x2000}}) {
		t.Fatalf("space separator ranges = %#v", tables.spaceSep)
	}
}

func TestReadUnicodeDataRejectsMismatchedFirstLastCategories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "UnicodeData.txt")
	data := "3400;<CJK Ideograph Extension A, First>;Lo;0;L;;;;;N;;;;;\n" +
		"3402;<CJK Ideograph Extension A, Last>;So;0;L;;;;;N;;;;;\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readUnicodeData(path); err == nil {
		t.Fatal("expected mismatched First/Last categories to be rejected")
	}
}

func TestReadUnicodeDataRejectsLastWithoutFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "UnicodeData.txt")
	data := "3402;<CJK Ideograph Extension A, Last>;Lo;0;L;;;;;N;;;;;\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readUnicodeData(path); err == nil {
		t.Fatal("expected Last without First to be rejected")
	}
}


func TestReadUnicodeDataRejectsMismatchedFirstLastNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "UnicodeData.txt")
	data := "3400;<CJK Ideograph Extension A, First>;Lo;0;L;;;;;N;;;;;\n" +
		"3402;<CJK Ideograph Extension B, Last>;Lo;0;L;;;;;N;;;;;\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readUnicodeData(path); err == nil {
		t.Fatal("expected mismatched First/Last names to be rejected")
	}
}

func TestReadUnicodeDataRejectsEmptyFirstLastRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "UnicodeData.txt")
	data := "3400;<CJK Ideograph Extension A, First>;Lo;0;L;;;;;N;;;;;\n" +
		"3400;<CJK Ideograph Extension A, Last>;Lo;0;L;;;;;N;;;;;\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readUnicodeData(path); err == nil {
		t.Fatal("expected empty First/Last range to be rejected")
	}
}

func TestReadUnicodeDataAllowsSurrogateCategoryRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "UnicodeData.txt")
	data := "D800;<Non Private Use High Surrogate>;Cs;0;L;;;;;N;;;;;\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	tables, err := readUnicodeData(path)
	if err != nil {
		t.Fatalf("surrogate category records are present in UnicodeData: %v", err)
	}
	if len(tables.start) != 0 || len(tables.cont) != 0 || len(tables.graphic) != 0 || len(tables.spaceSep) != 0 {
		t.Fatalf("Cs must not enter M lexical character classes: %#v", tables)
	}
}

func TestReadUnicodeDataRejectsOutOfRangeCodePoints(t *testing.T) {
	for _, codePoint := range []string{"110000", "FFFFFF"} {
		t.Run(codePoint, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "UnicodeData.txt")
			data := codePoint + ";INVALID CODE POINT;Lo;0;L;;;;;N;;;;;\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := readUnicodeData(path); err == nil {
				t.Fatalf("expected out-of-range U+%s to be rejected", codePoint)
			}
		})
	}
}

func TestReadUnicodeDataRejectsUnterminatedFirstRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "UnicodeData.txt")
	data := "3400;<CJK Ideograph Extension A, First>;Lo;0;L;;;;;N;;;;;\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readUnicodeData(path); err == nil {
		t.Fatal("expected unterminated First range to be rejected")
	}
}
