# Pull request and code owner review policy

The review policy publishes two required commit statuses.

- `Code owner review` checks file ownership and approval of the latest commit.
- `PR requirements` checks the PR description, linked issues and native stack
  membership. A missing `Closes` line fails this check even when ownership passes.

Policy changes on `main` refresh existing PRs too, including drafts,
owner-authored changes, Dependabot updates and individual stack layers.
[Verified Release Please PRs](#release-prs) and Dependabot updates skip the
description and linked issue requirements. The Dependabot exception applies
only when `dependabot[bot]` opens a PR from a `dependabot/` branch in this
repository targeting `main`. Code owner review and normal CI still apply.

## PR requirements

1. Follow [the agent workflow](../AGENTS.md). Search open and closed issues,
   reuse a matching issue or [create one](../.github/ISSUE_TEMPLATE/problem.md),
   then plan the implementation before editing.
2. Use a title such as `fix(strip): restore order after reconnect`. Allowed types
   are `feat`, `fix`, `deps`, `chore` and, for umbrella issues, `epic`. Use an optional
   lowercase domain scope and optional `!` for breaking changes. Omit a trailing
   period. The issue needs a **Problem** section and at least one Markdown
   checkbox with text under **Acceptance criteria**.
3. Fill in the [PR template](../.github/pull_request_template.md). Include
   **Problem**, **Fix**, **Verification**, and **Subagent reviews** with
   a separate summary for each round. Start each summary with `Round 1` or
   `Round 2` on its own line. Both `- Round 1 — Found missing coverage.` and
   `- Round 2 confirmed the fix.` work. Use Markdown headings for the sections.
   Include **Visual verification** for UI changes. The check looks for common
   component, stylesheet and image files in `frontend/src` and `frontend/public`,
   `frontend/index.html` and EuroScope plugin graphics, including renamed or
   removed files. Explain nonvisual edits to those files.
4. Put `Closes #123` on its own line for each issue resolved. Use real numbers
   from this repository. Each reference is checked against the Issues API.
   A PR number, commented example or fenced code sample does not count.
5. For a non-`main` target, use `gh stack` to link the PR into a native stack
   rooted at `main`. The status checks GitHub's stack metadata. If the stack was
   linked after submission, refresh the policy as described below.

The `PR requirements` status reports the first failing requirement. Edit the PR body or linked
issue to refresh the result. A policy failure stays on the commit even when
the job publishing statuses succeeds. Repository rulesets determine which
branches require the status. A failing status alone cannot prevent a direct
merge into an unprotected feature branch.

Reviewers still need to confirm the issue matches the work, the plan and reviews
preceded implementation and submission respectively, and the reported checks
actually ran. Check business logic placement, protocol compatibility, test
quality and visual results. GitHub cannot establish which CLI created a stack
or whether the user authorized a merge or deployment.

The required AMAN contract job also runs
[`check-generated.sh`](../.github/scripts/check-generated.sh) on a read-only
permission workflow. It regenerates sqlc and EuroScope protobuf outputs in a
temporary directory and compares them with the checkout, ignoring CRLF differences.
To reproduce on Linux x86_64 with Go, Python 3 and curl, run
`bash .github/scripts/check-generated.sh` from the repository root.

## Code ownership

[`.github/CODEOWNERS`](../.github/CODEOWNERS) assigns all files to
`@frederikrosenberg`. Simon (`@bjerrecs`) co-owns the playback app, historical
strip board, dedicated controller recording files, playback metrics, dashboard
and session recording documentation. Both also own the release manifest and
each component's changelog and version file.

The global `*` rule comes first. Overrides use individual usernames and rooted
paths. A trailing slash, as in `/frontend/playback/`, covers all files under
that directory, including new subdirectories. Other paths match exact files.
The last matching rule wins. Unsupported rules fail the check.

The `Code owner review` commit status checks every changed file. Each file must
be owned by the PR author or have an owner's approving review whose `commit_id`
matches the PR's current head SHA. Renames check both the old and new paths.
Either owner can author or approve playback-only changes. A change that also
touches shared application code still needs Frederik as author or approver.
An incomplete file listing fails the ownership check.
Comments do not erase decisions. Dismissed approvals and approvals of older
commits do not count; an owner's outstanding request for changes blocks approval.

The trusted `Review policy` workflow runs on PR changes, ownership/policy changes
on main, manual dispatch, an hourly fallback schedule, and completion of
`Release Please` or `Review policy events`. The latter is a read-only notification
on review submission, editing or dismissal, including fork reviews.
Automatic events only execute code from current `main`. A maintainer can explicitly
select a revision for manual dispatch to validate a policy change before merging.
Every run loads CODEOWNERS from an
immutable snapshot of current `main`. A PR's recorded `base.sha` can predate the
current rules, and a stack's direct parent branch is not an approved source of
ownership rules. Automatic events never execute code or download artifacts from the PR.
PR events evaluate the affected PR's current head and any open PRs sharing that
commit. Synchronize and closed events also refresh PRs remaining on the old head.
Title-only PR edits make no API calls. Body edits and base changes refresh the
check. Issue edits, transfers and deletions refresh PRs referencing that issue
and any others sharing those heads. Review notifications use the associated PR numbers. When GitHub omits
fork PR metadata, the run's head SHA and branch name select candidate PRs whose
live state is then verified. Release Please completion refreshes only its release
PR and any shared head. A lightweight paginated list of open PRs finds shared
heads and stack layers; unrelated PRs' reviews, files and statuses are not read.
Ownership/policy pushes, manual dispatch and the hourly fallback reevaluate all
open PRs. Status writers share one concurrency group with `queue: max`, so pending
targeted events for different PRs do not replace one another. GitHub allows up to
100 pending runs; the hourly fallback reconciles missed events.
See [GitHub's concurrency queue documentation](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency).
For each status, all PRs sharing a commit must pass that check. For example,
approval updates the ownership result even while a linked issue is incomplete.
The workflow reads only the latest status per context through the combined-status
endpoint, avoiding pagination through historical decisions. It publishes a
commit status only when its decision or explanation changes. New commits start
pending; unchanged refreshes append nothing, avoiding the 1,000-status limit per
context and commit. API failures for one commit do not prevent evaluating the other PRs.

Older PR branches can lack the review-event workflow. The scheduled run on `main`
still picks up their approvals, dismissals, and change requests without changing
their head commits or requiring a new approval. GitHub may delay scheduled runs;
the hourly interval is not a guaranteed update deadline. Polling leaves an
unchanged check alone. The `Refresh code owner checks` job reports updater health;
missing approvals fail only the affected PR's `Code owner review` check, not the
batch job running on another PR. Technical API failures still fail the updater
job and the affected PR's check.

Both commit statuses are independent of workflow check-suite association,
event eligibility and canceled runs, including on stack layers. Each Details
link opens the workflow run that last changed that decision. An issue API
outage affects `PR requirements`, and a review API outage affects `Code owner
review`. Failures reading shared data can affect both.

The workflows use the built-in `GITHUB_TOKEN` to read issues and PR data and publish statuses
(`statuses: write`) and release CI skip checks (`checks: write`).
No custom GitHub App, secrets, variables, or deployment environment are needed.
The required checks use the shared GitHub Actions identity and are intended for
trusted collaborators who do not deliberately spoof workflow check results.

## Stacked PRs

Both required checks belong in the `main` ruleset only. GitHub's native stacks
inherit their stack base's branch protections and required checks at every
layer; workflows filtered to `main` also run for each layer of a stack based on
`main`. The script lists all open PRs without a `base=main` filter so event routing
can find each layer and PRs sharing its head. GitHub can omit stack membership
from an individual PR response. For non-main targets, the check takes membership
from the open PR list and lists the target branch's PRs again before publishing.
The same PR, head, target and stack membership must still match.
Each PR's changed-file list is used
independently, with ownership taken from trusted `main`.

See [GitHub's stack rules and Actions behavior](https://docs.github.com/en/pull-requests/reference/stacked-pull-requests).

## Review notifier integrity

GitHub evaluates `pull_request_review` workflows from the PR merge tree. To keep
review dismissal and change-request notifications working, any PR that depends
on another owner's approval must leave `.github/workflows/review-policy-events.yml`
unchanged. Changing, deleting, adding or renaming that file fails the gate even
after an owner approves the latest commit. Renames check both the old and new
paths, and incomplete file listings fail before this safeguard is evaluated.

To maintain the notifier, use a separate PR authored by a person who owns every
changed file. Such PRs already qualify for the owner-author exemption and do not
depend on an approval that could later be revoked. This also prevents a partial
owner from combining notifier changes with files that still need another
owner's approval.

## Release PRs

PRs by `github-actions[bot]` from this repository's
`release-please--branches--main` branch targeting `main` skip the component builds,
AMAN contract, airport configuration and browser E2E jobs. Job-level skipping
keeps existing required checks satisfied without allocating build runners.
PRs created using `GITHUB_TOKEN` do not trigger normal PR workflows. Once Release
Please completes, the gate also explicitly reports AMAN and E2E as skipped on the
verified release head, so these PRs do not wait for missing required checks.
Normal PRs, forks with a matching branch name, and merge queue entries still run CI.

The review gate checks every file in a release PR. Only added or modified
`.release-please-manifest.json` and `CHANGELOG.md` / `version.txt` in the four
configured component directories are allowed. Renames, deletions, source changes,
workflow changes and incomplete file listings fail the gate. Release PRs still
need either `@frederikrosenberg` or `@bjerrecs` to approve their latest commit.

Main pushes containing only release metadata skip redundant CI. Actual release
builds and publishing in `release-please.yml` still run after the release is merged.

## Enable enforcement

1. In the [main ruleset](https://github.com/flightstrips/FlightStrips/rules/300063),
   require both `Code owner review` and `PR requirements` from **GitHub Actions**
   (integration ID `15368`). Keep the existing owner check required throughout
   the transition from the combined check.
2. Immediately run `Review policy` manually on the reviewed revision to populate
   both statuses on open PRs. New heads will wait for this status until the
   updated policy lands on `main`. Verify both checks on the policy PR before
   merging. The push to `main` refreshes all open PRs again.
3. Keep the existing AMAN and E2E required checks, required PRs, and conversation
   resolution. Set native required approvals to zero, code-owner review disabled,
   and last-push approval disabled so owner-authored PRs use the custom exemption.

Any ruleset bypass actors retain their configured ability to bypass requirements.

The workflow uses `pull_request_target` for trusted, write-capable handling of
fork PR metadata. If the repository's Actions event policy blocks that event,
allow this workflow before enabling the required check. The repository currently
has no merge queue rule; enabling a merge queue also requires extending this
review check to validate the queue's synthetic commits.

To reevaluate existing PRs manually, run `Review policy` from the Actions tab or
`gh workflow run review-policy.yml --ref main`.

## Validate locally

```powershell
node --test .github/scripts/review-policy.test.cjs
docker run --rm -v "${PWD}:/repo" -w /repo rhysd/actionlint:1.7.12 -shellcheck= -ignore 'unexpected key "queue" for "concurrency" section'
```

The narrow actionlint exception covers its
[unsupported `concurrency.queue` key](https://github.com/rhysd/actionlint/issues/657).
The policy tests check `queue: max` together with `cancel-in-progress: false`.
