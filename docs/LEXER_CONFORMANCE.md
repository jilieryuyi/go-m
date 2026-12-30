# Lexer Conformance Matrix

This document maps the lexical productions in the published M specification to
the current scanner behavior and regression fixtures. It is an implementation
audit, not a claim that the complete M language is implemented.

Primary references:

- https://learn.microsoft.com/en-us/powerquery-m/m-spec-lexical-structure
- https://learn.microsoft.com/en-us/powerquery-m/m-spec-consolidated-grammar

## Production-to-fixture mapping

| Specification area | Implementation | Regression fixtures | Audit status |
|---|---|---|---|
| Document normalization | Remove a final Control-Z; append CR unless the final character is CR, LF, LS or PS | `TestDocumentEOFNormalization`, `TestDocumentFinalNewlineNormalizationMatchesMGrammar` | Covered |
| Whitespace | Unicode 3.0 Zs plus HT, VT, FF and specified newline characters | `TestAllNewlineSequencesAdvanceOneLine`, `TestUnicode30SpaceSeparatorClassification`, `TestUnicode30WhitespaceCategoryBoundaries`, `TestUnicode30RangeTablesAreCanonical` | Covered |
| Single-line comments | `//` through, but not including, the next newline character | `TestLineCommentsTerminateAtEverySpecifiedNewline`, `TestInvalidUTF8InTriviaIsReported` | Covered |
| Delimited comments | First `*/` closes; comments do not nest | `TestDelimitedCommentsUseFirstClosingDelimiter`, `TestDelimitedCommentEmptyAndAsteriskProductions`, `TestUnterminatedDelimitedCommentIsIllegal` | Covered |
| Reserved keywords | Exact, case-sensitive keyword inventory | `TestReservedKeywordInventory`, `TestKeywordAndIntrinsicKeywordBoundaries` | Covered |
| Intrinsic keywords | Exact intrinsic spellings with identifier-continuation boundary | `TestIntrinsicKeywordInventory`, `TestIntrinsicKeywordRequiresIdentifierBoundary` | Covered |
| Regular identifiers | Unicode 3.0 start/continuation categories; dotted regular identifiers | `TestUnicodeIdentifierCategories`, `TestIdentifierUnicodeCategoryBoundaries`, `TestIdentifierRejectsCharactersAddedAfterUnicode30`, `TestDottedRegularIdentifiers`, `TestRegularIdentifierSegmentBoundaries`, `TestUnicode30RangeTablesAreCanonical` | Covered |
| Quoted identifiers | `#"` form, text escapes, doubled quotes, empty identifier | `TestScanTextAndQuotedIdentifier`, `TestQuotedIdentifierEscapeAndEmptyIdentifier` | Covered |
| Generalized identifiers | Token components remain separate and byte spans preserve the exact source gap; only U+0020 blanks may join parts contextually | `TestGeneralizedIdentifierLexicalPartsRemainSeparate`, `TestReservedWordsRemainAvailableForGeneralizedIdentifierParsing`, `TestGeneralizedIdentifierSourceSeparatorsRemainRecoverable`, `TestGeneralizedIdentifierDigitAndDottedSegments`, `TestGeneralizedIdentifierNonBlankTriviaDoesNotJoinSegments` | Lexer boundary covered; parser pending |
| Number literals | Decimal, leading-dot decimal, exponent and hexadecimal forms | `TestNumberGrammarBoundaries`, `TestNumberLiteralProductionAlternatives`, `TestCommentsAndNumberRangeOperator`, Fuzz seeds | Covered for representative boundaries |
| Text literals | Unicode 3.0 Graphic source characters, doubled quotes and escape-list decoding | `TestMTextEscapes`, `TestTextLiteralUnicode30GraphicCategoryMatrix`, `TestUnicode30GraphicCharacterClassification`, `TestUnicode30RangeTablesAreCanonical` | Covered |
| Character escapes | Exact `cr`/`lf`/`tab` terminals, escaped hash, 4/8-digit hex and comma-composed sequences | `TestMTextEscapes`, `TestMalformedCharacterEscapeSequences`, `TestMalformedEscapeListBoundaries`, `TestControlCharacterEscapeSpellingsAreExact` | Covered for specified forms |
| Verbatim literals | `#!"` plus text-literal character rules | `TestVerbatimAndIntrinsicKeywords`, `TestMalformedLiteralRecoveryConsumesLiteralTail` | Covered |
| Operators and punctuators | Longest-match handling for adjacent multi-character operators and dotted-identifier/dot/range/ellipsis boundaries | `TestAllOperatorAndPunctuatorTokens`, `TestScanKeywordsAndOperators`, `TestAdjacentOperatorAndDotLongestMatch` | Covered |
| Invalid source encoding | Invalid UTF-8 reported as illegal, including trivia and literal bodies | `TestInvalidUTF8IsIllegal`, `TestInvalidUTF8InTriviaIsReported`, `TestMalformedLiteralRecoveryConsumesLiteralTail` | Covered |
| Source positions | Byte offsets with 1-based rune columns and normalized newline accounting | `TestPositionsAcrossUnicodeAndNewlines`, `TestAllNewlineSequencesAdvanceOneLine`, `TestCRLFAndUnicodeNewlinePositions` | Representative coverage |
| Scanner progress | Arbitrary byte input must terminate, every non-EOF token must advance, and token offsets/positions must remain within normalized-source bounds and line/column positions must be monotonic | `FuzzLexerTerminatesAndAdvances` (expanded corpus across lexical productions; asserts progress, normalized-source span bounds, positive positions, and monotonic line/column coordinates) | Bounded CI fuzz passed; longer campaign pending |

## Deliberate boundaries

- Generalized identifiers are context-sensitive. The lexer preserves their
  components and byte spans; the parser must inspect the original source gap,
  combining adjacent components only in record-field and field-access grammar
  positions, and joining separated components only across U+0020 blanks (not
  tabs, newlines, or comments).
- The scanner reports malformed input as `ILLEGAL` tokens. Diagnostic wording
  and recovery policy are implementation APIs, not a claim of Microsoft's
  diagnostic compatibility.
- Unicode category membership is pinned to Unicode 3.0.0 as required by the M
  lexical specification. Escaped code points are decoded separately from the
  direct-text Graphic-character check.
- The 60-second CI fuzz campaign is a bounded regression campaign; it is still not a substitute for a longer acceptance run or review of discovered corpus cases. P1
  acceptance still requires a longer run and review of discovered corpus cases.

## P1 exit criteria still open

1. Review every row against the full lexical grammar and ensure no production
   or alternative has been omitted.
2. Add any missing negative fixtures discovered during that review.
3. Run a longer fuzz campaign and retain useful regression seeds.
4. Obtain a successful CI run for the exact P1 acceptance commit.

Parser, AST, semantic analysis and Runtime work must not be described as
complete until their own production and behavior matrices are added.
