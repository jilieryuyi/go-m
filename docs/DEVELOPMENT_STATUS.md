## P10-1710 — Randomized signature workspace differential

Added the original 512-state deterministic differential with reverse map-insertion reconstruction, plus a separate 2,048-state lifecycle stress test that reuses one workspace across unrelated state shapes and compares every result with a fresh encoder. The lifecycle test checks scratch slices are empty after each call and retained capacities stay within the configured bound. This is regression coverage only; signature encoding and cache policy are unchanged. Latest observed push run `48338429913` exposed no job steps or logs: unit, fuzz, runner-smoke, and Unicode jobs failed, while static-analysis/race remained queued at inspection. Go execution remains unverified. Details: `docs/P10-1710.md`.

