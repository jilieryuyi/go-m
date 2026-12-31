# P7-797 — Variance-aware nested generic unification

## Problem

Generic function signatures and callback values occupy different inference contexts. Declared parameters of a root generic function signature must provide ordinary argument evidence (for example, list<T> can infer T). A function value nested inside one of those parameter types is a callback: its parameter domains must not provide covariant evidence, while its return positions may.

## Change

The root unifier now distinguishes a function signature from a nested callback type. Root signature parameter types continue to participate in inference, and nested function types encountered within records, lists, or parameter types are handled as callbacks. Nested callbacks validate arity, optionality, and return presence without binding variables from their parameter domains; their return positions are recursively unified through the covariant evidence path.

## Regression coverage

- Existing root-signature inference retains data-parameter evidence while inferring callback result variables.
- A generic variable appearing only in a nested callback parameter remains unresolved.
- A generic variable in a nested callback return is inferred from the actual callback result.

## Verification

Source and regression tests are committed to main. Exact-HEAD formatting, semantic package tests, full test suite, race detector, vet, and CI have not yet been verified.
