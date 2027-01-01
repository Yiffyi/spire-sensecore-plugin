## Workspace Guideline

- Preserve intermediate analysis files for follow-up work in `./analysis`. These files are not meant to be commited.
- `.scratch` is exclusively used for issue tracker & skills. Do not use it as a temp/work folder.
- Contain all your work in designated session workspace.
- See `COMMITS.md` for git commit message guidelines.

## General Guideline

- Search online for documents before taking action or if you are uncertain about something.
- Do not preserve backward compatibility. Remove obsolete paths instead of adding compatibility layers, fallbacks, or migrations.
- Prefer simple implementation that meets the requirements. Avoid speculative abstractions, configuration, and indirection.
- Keep components modular and concerns clearly separated.
- Prefer established, well-maintained libraries when they reduce overall complexity or improve reliability. Do not reimplement common functionality without a clear reason.
- Lean on the dependencies already in the project before writing your own implementation or adding packages. Do not assume a library lacks a capability without checking its documentation and types.
- Make architectural decisions for the long term. Do not accept a stopgap that only works for now and is meant to be replaced later.
- Do not sacrifice robustness for unnecessary or overly strict checks and constraints. Design for fault tolerance, graceful degradation, and self-healing on transient or recoverable faults; reserve hard failures for genuine safety or integrity invariants.
- Try fd/ripgrep. **Do not perform full disk search** like `find /`. Limit your search scope.

## Testing

- Inspect existing coverage first. Prefer updating an existing test over adding another test for the same behavior.
- Add tests only for meaningful coverage gaps. Keep the smallest set that provides confidence; test count and coverage percentage are not goals.
- Test module contracts rather than implementation details. Avoid tests that mirror the code, assert private call sequences, or repeat the same guarantee at multiple layers without a distinct risk.
- Run focused tests first. Run broader checks when required by the task or justified by integration risk; repeat them only after relevant changes or new evidence. Report what was run and any remaining validation gaps.
- Don't write tests that **make assumption or mock behavior of external services**. Test relevant code in real environment.

## Agent skills

### Issue tracker

Track issues and specs as local Markdown under `.scratch/<feature-slug>/`. See `docs/agents/issue-tracker.md`.

### Triage labels

Use the five default triage labels as issue statuses. See `docs/agents/triage-labels.md`.

### Domain docs

Use a single-context layout with `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
