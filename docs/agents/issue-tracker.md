# Local Markdown issue tracker

Use one directory per feature under `.scratch/<feature-slug>/`.

## Specs and issues

- Publish the spec as `spec.md` in the feature directory.
- Write one ticket per file in `issues/<NN>-<slug>.md`. Number tickets from `01` in dependency order.
- Create directories as needed. Fetch a ticket by path or by number within its feature.
- Record `Status:` near the top of each issue using a value from [Triage labels](triage-labels.md).
- Append discussion under `## Comments` at the end of the issue.

## Wayfinding

- Keep the map in `.scratch/<effort>/map.md` with `## Notes`, `## Decisions so far`, and `## Fog of war`.
- Store each question in `issues/<NN>-<slug>.md` under the effort directory, starting at `01`.
- Record `Type:` as `research`, `prototype`, `grilling`, or `task`. List dependencies near the top as `Blocked by: NN, NN`.
- Pick the lowest-numbered open, unclaimed ticket whose dependencies are all resolved. Save `Status: claimed` before starting work.
- Append the result under `## Answer` and set `Status: resolved`. Add a summary and ticket link under `## Decisions so far` in the map.
