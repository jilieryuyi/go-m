# AGENTS.md

This repository uses the shared development rules in
[docs/DEVELOPMENT_RULES.md](docs/DEVELOPMENT_RULES.md). Read that document before
making changes and follow its quality, validation, documentation, and reporting
requirements.

## Mandatory workflow after every change

- After completing all code or documentation changes, automatically create a
  git commit and push it to the configured remote without waiting for an
  additional user prompt.
- Stage only files related to the completed change. Never commit unrelated
  working-tree changes, secrets, credentials, or temporary/generated artifacts.
- Push the current branch to `origin` with `git push origin HEAD` (or
  `git push -u origin <branch>` when the branch has no upstream). If `origin`
  is unavailable, use the repository's configured remote and report the remote
  and branch used.
- Never force-push or rewrite shared history.
- If validation, commit, or push fails, report the exact command and error;
  do not claim success.

## Validation and reporting

- Follow the validation gates in `docs/DEVELOPMENT_RULES.md` and report each
  command's actual result separately.
- Every user-facing completion response must include the current HEAD, the
  workstream status, the whole-project progress estimate, and the actual
  validation/CI state.
