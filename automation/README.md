# Automation task runtime

A small standard-library-only task lifecycle package for browser-hosted workflows.

- Explicit state transitions reject impossible jumps.
- JSON persistence uses a temporary file, fsync, and atomic rename.
- Recovery marks in-flight tasks as interrupted. It intentionally does not resend prompts: the browser must first be reconciled to avoid duplicate work.
- The package is independent of the M evaluator and can later be exposed through a native host capability.
