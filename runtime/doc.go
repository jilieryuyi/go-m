// Package runtime implements evaluation of Power Query M syntax trees.
//
// Evaluation is lazy. An Evaluator interprets expressions and section members;
// a top-level result may be a record whose fields are forced independently.
// A Thunk memoizes one computation and provides the retry, cancellation, and
// concurrency semantics used by lazy values throughout the runtime.
//
// EvaluationSession is an immutable execution generation. Construction clones
// the caller's AST and captures a stable snapshot of the visible lexical
// Environment. For section programs, its dependency graph is built from that
// same cloned AST generation. Callers must not mutate an AST concurrently
// with session construction, and must treat a published session's AST and
// dependency graph as immutable.
//
// A session's top-level evaluation thunk memoizes program initialization;
// section member values may remain lazy and are evaluated on demand. Session
// statistics and member-status APIs are observational: they do not force
// pending members.
//
// Incremental sessions compare dependency graph snapshots and may inherit
// completed immutable scalar member values when declaration identity,
// dependency invalidation, and host-environment fingerprints all permit it.
// Composite values, closures, and other values that may capture mutable or
// generation-specific state are not eligible for cross-session scalar reuse.
// Every incremental execution remains subject to the correctness invariant
// that its observable values match a fresh evaluation of the same source and
// host environment.
//
// The dependency graph records possible member dependencies. It is an
// invalidation and scheduling structure, not a promise that every edge is
// eagerly evaluated. Graph and session snapshots detach their mutable
// containers while retaining canonical references to the AST generation they
// describe.
package runtime
