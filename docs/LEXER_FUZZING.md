# Lexer Fuzzing and Acceptance

The lexer fuzz target is a termination, progress, span, and source-position invariant check. It is not a semantic oracle for the M grammar; grammar-derived unit fixtures remain the primary conformance evidence.

## Local commands

Run the ordinary test suite and static analysis:

```sh
gofmt -w .
go test ./...
go vet ./...
```

Run the same five-minute fuzz campaign used by CI:

```sh
go test ./lexer -run=^$ -fuzz=FuzzLexerTerminatesAndAdvances -fuzztime=5m
```

For a longer local soak, increase `-fuzztime` (for example, `30m`) and preserve any useful generated corpus entries as deterministic regression tests before changing scanner behavior.

## Invariants

The fuzz target checks that:

- scanning arbitrary byte input terminates;
- every non-EOF token advances the byte offset;
- token spans stay within the normalized source;
- source offsets do not move backwards;
- line and column coordinates remain positive and monotonic;
- EOF is eventually returned.

The document normalizer is part of the scanner contract, so span bounds are checked against the normalized source, not only the original input.

## Acceptance boundary

A successful bounded fuzz run does not prove complete lexical conformance. P1 acceptance additionally requires review of every lexical grammar production and alternative in [LEXER_CONFORMANCE.md](LEXER_CONFORMANCE.md), deterministic positive/negative fixtures for the reviewed boundaries, and a successful CI run on the exact acceptance commit.
