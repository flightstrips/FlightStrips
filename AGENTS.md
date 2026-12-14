# Agent workflow

Keep each implementation issue and each PR, including every stack layer, focused
on one logical change. Split independent features, fixes and cleanup into separate
issues and PRs, even when they touch the same component. One logical change can
span multiple components.

If a change is too large to review comfortably in one PR, split it into smaller,
independently reviewable changes, each with its own issue and PR. Prefer stacked
PRs when those changes build on each other. Use an epic to group related issues
when useful.

## Before implementation

1. Search open and closed GitHub issues using the symptoms, domain terms and
   affected component. Read likely matches and reuse the relevant issue. Check
   for duplicates even when you already have a proposed title.
2. If no issue covers the work, create one using the [issue template](.github/ISSUE_TEMPLATE/problem.md)
   before changing files. Every implementation needs a tracked issue. Describe
   the problem, who it affects and the expected behavior. Include a checklist of
   observable acceptance criteria. Keep implementation choices out of the issue.
   Use the [commit title format](docs/commit-messages.md) for issue titles with
   `feat`, `fix`, `deps` or `chore` and an optional domain scope. For umbrella
   issues only, use `epic`. Examples include `fix(strip): keep strip order consistent
   after reconnect` and `epic(cdm): support coordinated departures`.
3. Investigate the root cause of bugs and reproduce them where possible. Trace the
   affected paths and search for existing implementations before adding abstractions.
4. Share the issue number and an implementation plan with the user before editing.
   Identify the changes, compatibility risks and how to verify the acceptance
   criteria. Update the plan if the investigation changes the scope.

## Implementation

- Keep the diff focused on the issue's acceptance criteria.
- Preserve compatibility with deployed frontend and EuroScope versions. Prefer
  additive changes, handle older payloads, and test both sides of changed contracts.
- Edit the generator inputs and regenerate outputs. Never hand-edit generated files,
  including sqlc-generated Go code and Go or C++ protobuf bindings.
- Never weaken assertions, disable tests or bypass checks to make CI pass. When
  intended behavior changes, explain the change and test the new requirement.

## Shared state and frontend behavior

- Put business rules, validation, and shared state transitions in the backend.
  Send the user's intent to the backend and synchronize the result with all affected
  clients in the same session. Preserve EuroScope's authority over the data it supplies.
- Keep frontend logic local to presentation and responsiveness, such as colors,
  hover state, and optimistic rendering. Reconcile optimistic changes with backend
  updates, including rejected actions and reconnects.
- For example, the frontend can preview a strip move immediately. The backend decides
  whether the move is allowed and publishes the resulting order.

## Before opening a PR

1. Check the change against the issue's acceptance criteria. Run relevant tests and
   add regression coverage for bug fixes. For shared state changes, verify that a
   second client sees the same result and that reconnecting restores it.
2. For UI changes, run the interface and visually inspect the affected states
   and layouts. Record what you saw and include screenshots when useful.
3. Run at least two rounds of subagent review for each PR, including drafts.
   Review each PR in a stack separately. Give reviewers that PR's issue and its
   diff against its immediate base. In the first round, ask for missed requirements,
   regressions, and gaps in test coverage.
4. Address valid findings and rerun affected checks. Have a fresh subagent review
   the updated diff and verify the fixes in the second round. Repeat after further
   fixes until no blocking findings remain.

Subagent reviews are separate from the [code owner review policy](docs/review-policy.md).

## Pull requests and stacks

- Use the [PR template](.github/pull_request_template.md) for every PR, including
  drafts and each stack layer. Briefly explain the problem and fix, summarize both
  review rounds, report verification results and disclose skipped or failed checks.
- Never merge or deploy without explicit user authorization for that action.
  Opening a PR or passing checks does not grant authorization.
- Include a standalone `Closes #123` line in every PR body, replacing `123` with
  the number of the issue that PR resolves.
- Target `main` for standalone PRs. Any PR targeting another branch must belong
  to a native GitHub stack managed with `gh stack`. Complete the steps above for
  each new PR before running `gh stack submit`.
- Keep each layer independently reviewable. Never merge an upper PR into a lower
  PR's branch. When authorized to merge, use `gh stack merge` to land the approved
  layers on `main` in dependency order. Check which layers will be included first.
- Verify issue closure after the stack lands. GitHub only processes
  [closing keywords](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/linking-a-pull-request-to-an-issue)
  for PRs targeting the default branch.

# Production Deployment

Production runs on Docker Swarm, deployed by Portainer from the separate
[flightstrips/infrastructure](https://github.com/flightstrips/infrastructure) repository.
The authoritative stack is [`stacks/flightstrips.yml`](https://github.com/flightstrips/infrastructure/blob/main/stacks/flightstrips.yml).
This repository's `docker-compose.prod.yml` is a legacy configuration and is not used for production.
When changing production image tags, environment variables, resource paths, or mounts,
update the infrastructure stack as needed; changing the legacy Compose file alone does not update production.

# Commit Messages

When asked to write a commit message, use Release Please compatible Conventional Commits so the message is suitable for release notes.

- Format as `<type>(<scope>): <subject>` or `<type>: <subject>`.
- Use `feat`, `fix`, and `deps` for releasable changes.
- Use `chore` when a commit should not show up in release notes.
- Use scope when it adds meaning, but never use product scopes such as `backend`, `frontend`, `euroscope-plugin`, or `docs`.
- Prefer domain scopes such as `cdm`, `pdc`, `ecfmp`, `strip`, `clearance`, `session`, `websocket`, or `private-message`.
- Keep the subject imperative, concise, and without a trailing period.
- Use `!` for breaking changes when needed.
- Do not use other generic types such as `docs`, `refactor`, `test`, `build`, `ci`, `perf`, or `revert`.

Canonical examples and wording live in `docs/commit-messages.md`.
