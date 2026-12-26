const { parseBody, checkRequirements } = require('./pr-requirements.cjs');

const REVIEW_CHECK_NAME = 'Code owner review';
const REQUIREMENTS_CHECK_NAME = 'PR requirements';
const REVIEW_EVENTS_WORKFLOW = '.github/workflows/review-policy-events.yml';
const RELEASE_BRANCH = 'release-please--branches--main';
const RELEASE_REQUIRED_CHECKS = ['AMAN publisher-consumer contract', 'Running-system E2E'];
const RELEASE_FILES = new Set([
  '.release-please-manifest.json',
  ...['backend', 'frontend', 'euroscope-plugin', 'docs'].flatMap(component =>
    [`${component}/CHANGELOG.md`, `${component}/version.txt`]),
]);

function parseOwnership(contents) {
  const rules = contents.split(/\r?\n/)
    .map(line => line.split('#')[0].trim()).filter(Boolean);
  if (!rules.length || rules[0].split(/\s+/)[0] !== '*') {
    throw new Error('Review policy requires a global CODEOWNERS rule first.');
  }
  const overrides = [];
  let defaultOwners;
  for (const [index, rule] of rules.entries()) {
    const [pattern, ...owners] = rule.split(/\s+/);
    if (owners.length === 0 || owners.some(owner => !/^@[a-z\d](?:[a-z\d-]*[a-z\d])?$/i.test(owner))) {
      throw new Error('CODEOWNERS rules require individual GitHub usernames.');
    }
    const logins = new Set(owners.map(owner => owner.slice(1).toLowerCase()));
    if (index === 0) {
      defaultOwners = logins;
    } else if (/^\/(?:[a-z\d_.-]+\/)*[a-z\d_.-]+\/?$/i.test(pattern) &&
        !pattern.split('/').some(part => part === '.' || part === '..')) {
      overrides.push({ path: pattern.slice(1), owners: logins });
    } else {
      throw new Error('CODEOWNERS overrides must be rooted file or directory paths.');
    }
  }
  return { defaultOwners, overrides };
}

function ownersForPath(ownership, filename) {
  // Keep the trailing slash so directory rules match only descendants.
  const rule = ownership.overrides.findLast(({ path }) =>
    path.endsWith('/') ? filename.startsWith(path) : filename === path);
  return rule?.owners ?? ownership.defaultOwners;
}

function isDependabotPullRequest(pr, repository) {
  return pr.base.ref === 'main' && pr.head.ref.startsWith('dependabot/') &&
    pr.head.repo?.full_name.toLowerCase() === repository.toLowerCase() &&
    pr.user.type === 'Bot' && pr.user.login === 'dependabot[bot]';
}

function isReleasePullRequest(pr, repository) {
  return pr.base.ref === 'main' && pr.head.ref === RELEASE_BRANCH &&
    pr.head.repo?.full_name.toLowerCase() === repository.toLowerCase() &&
    pr.user.login.toLowerCase() === 'github-actions[bot]';
}

function releaseMetadataOnly(pr, files) {
  return files.length === pr.changed_files && files.length > 0 && files.every(file =>
    RELEASE_FILES.has(file.filename) && !file.previous_filename &&
    ['added', 'modified'].includes(file.status));
}

function evaluate({ pr, ownership, reviews, files, repository }) {
  if (isReleasePullRequest(pr, repository) && !releaseMetadataOnly(pr, files)) {
    return { state: 'failure', description: 'Release PR contains changes beyond generated release metadata; use a regular branch.' };
  }
  if (files.length !== pr.changed_files || files.length === 0) {
    return { state: 'failure', description: 'Unable to verify ownership of every changed file.' };
  }
  // A rename requires ownership of both the old and new paths.
  const changedPaths = files.flatMap(file => [file.filename, file.previous_filename].filter(Boolean));
  const ownerGroups = changedPaths.map(path => ownersForPath(ownership, path));
  const owners = new Set(ownerGroups.flatMap(group => [...group]));
  const author = pr.user.login.toLowerCase();

  // Authoring a change exempts it only when the author owns the affected file.
  if (ownerGroups.every(group => group.has(author))) {
    return { state: 'success', description: 'PR author owns all changed files.' };
  }
  // Review events execute the notifier from the PR merge tree. An approval-
  // dependent PR must leave it intact, or it could suppress later revocation
  // events after this check passes. Fully owner-authored PRs need no approval
  // to revoke and may maintain the notifier under the exemption above.
  if (changedPaths.includes(REVIEW_EVENTS_WORKFLOW)) {
    return { state: 'failure', description: 'Review notifier changes require an author who owns every changed file.' };
  }

  // The API returns reviews in chronological order. Comments and pending reviews
  // do not replace a decision; a dismissed decision must not revive an old one.
  const decisions = new Map();
  for (const review of reviews) {
    const login = review.user?.login.toLowerCase();
    if (owners.has(login) && ['APPROVED', 'CHANGES_REQUESTED', 'DISMISSED'].includes(review.state)) {
      decisions.set(login, review);
    }
  }
  if ([...decisions.values()].some(review => review.state === 'CHANGES_REQUESTED')) {
    return { state: 'failure', description: 'A code owner has requested changes.' };
  }
  if (ownerGroups.every(group => group.has(author) || [...group].some(login => {
    const review = decisions.get(login);
    return review?.state === 'APPROVED' && review.commit_id === pr.head.sha;
  }))) {
    return { state: 'success', description: 'Code owners approved the latest commit for all changed files.' };
  }
  return { state: 'failure', description: 'Code owners must approve the latest commit for all changed files.' };
}

function selectPulls(pulls, context) {
  const payload = context.payload || {};
  if (['push', 'schedule', 'workflow_dispatch'].includes(context.eventName)) return pulls;

  const heads = new Set();
  const include = pr => { if (pr?.head?.sha) heads.add(pr.head.sha); };
  if (context.eventName === 'issues') {
    const number = payload.issue?.number;
    if (!number) throw new Error('Issue event is missing its issue number.');
    pulls.filter(pr => parseBody(pr.body).issues.has(number)).forEach(include);
  } else if (context.eventName === 'pull_request_target') {
    if (!payload.pull_request?.number) throw new Error('PR event is missing its pull request.');
    include(payload.pull_request);
    include(pulls.find(pr => pr.number === payload.pull_request.number));
    // A synchronized or closed PR may leave other open PRs on its old head.
    if (payload.before) heads.add(payload.before);
  } else if (context.eventName === 'workflow_run') {
    const workflow = payload.workflow_run;
    if (workflow?.name === 'Release Please') {
      const repository = `${context.repo.owner}/${context.repo.repo}`;
      pulls.filter(pr => isReleasePullRequest(pr, repository)).forEach(include);
    } else if (workflow?.name === 'Review policy events') {
      const notified = workflow.pull_requests || [];
      for (const pr of notified) {
        include(pr);
        include(pulls.find(current => current.number === pr.number));
      }
      if (!notified.length) {
        // Fork workflow runs can omit pull_requests. Branch names are only a
        // routing hint: evaluate every matching candidate against the live API,
        // including forks with the same branch name, without trusting PR code.
        if (!workflow.head_sha && !workflow.head_branch) {
          throw new Error('Review notification is missing its PR and head metadata.');
        }
        pulls.filter(pr => pr.head.sha === workflow.head_sha || pr.head.ref === workflow.head_branch)
          .forEach(include);
      }
    } else {
      throw new Error('Unexpected review policy workflow notification.');
    }
  } else {
    throw new Error(`Unsupported review policy event: ${context.eventName}`);
  }
  // Statuses belong to commits. All open PRs sharing an affected head must pass.
  return pulls.filter(pr => heads.has(pr.head.sha));
}

async function run({ github, context, core }) {
  const repo = context.repo;
  const repository = `${repo.owner}/${repo.repo}`;
  const targetUrl = `${context.serverUrl || 'https://github.com'}/${repository}/actions/runs/${context.runId}`;
  // Body edits can add or remove a required section without changing the commit.
  if (context.eventName === 'pull_request_target' && context.payload?.action === 'edited' &&
      context.payload.changes?.title && !context.payload.changes.base && !context.payload.changes.body) return;
  const openPulls = await github.paginate(github.rest.pulls.list, {
    ...repo, state: 'open', per_page: 100,
  });
  const pulls = selectPulls(openPulls, context);
  core.info(`Refreshing ${pulls.length} of ${openPulls.length} open PRs (${context.eventName}).`);
  const issues = new Map();
  async function loadIssue(number) {
    if (!issues.has(number)) {
      try {
        const { data } = await github.rest.issues.get({ ...repo, issue_number: number });
        // A transferred issue can redirect to a different repository.
        const local = data.repository_url?.toLowerCase().endsWith(`/repos/${repository.toLowerCase()}`);
        issues.set(number, local ? data : null);
      } catch (error) {
        if (![404, 410].includes(error.status)) throw error;
        issues.set(number, null);
      }
    }
    return issues.get(number);
  }
  // PR base.sha is the PR's recorded base, not necessarily today's main. Stacks
  // also target unmerged branches, so ownership always comes from trusted main.
  let ownershipPromise;
  const loadOwnership = () => ownershipPromise ||= (async () => {
    const { data: branch } = await github.rest.repos.getBranch({ ...repo, branch: 'main' });
    const { data: file } = await github.rest.repos.getContent({
      ...repo, path: '.github/CODEOWNERS', ref: branch.commit.sha,
    });
    if (file.type !== 'file' || file.encoding !== 'base64') {
      throw new Error('Cannot read CODEOWNERS from main.');
    }
    return { sha: branch.commit.sha, ownership: parseOwnership(Buffer.from(file.content, 'base64').toString('utf8')) };
  })();
  function sameStack(a, b) {
    return a?.id === b?.id && a?.base?.ref === b?.base?.ref && a?.position === b?.position;
  }
  // GitHub includes native stack metadata in pulls.list but can omit it
  // in pulls.get. Only combine snapshots of the same layer and target.
  async function readPull(number, listed) {
    const { data: pr } = await github.rest.pulls.get({ ...repo, pull_number: number });
    if (pr.base.ref === 'main') return pr;
    if (!listed) {
      const candidates = await github.paginate(github.rest.pulls.list, {
        ...repo, state: 'open', base: pr.base.ref, per_page: 100,
      });
      listed = candidates.find(candidate => candidate.number === number);
    }
    if (!listed || listed.head.sha !== pr.head.sha || listed.base.ref !== pr.base.ref ||
        listed.base.sha !== pr.base.sha) return null;
    const requirementsChanged = listed.body !== pr.body || (pr.stack && !sameStack(pr.stack, listed.stack));
    return { ...pr, stack: listed.stack, requirementsChanged };
  }
  const heads = new Map();
  for (const pr of pulls) {
    if (!heads.has(pr.head.sha)) heads.set(pr.head.sha, []);
    heads.get(pr.head.sha).push(pr);
  }
  const statuses = new Map();
  const publish = async (sha, name, { state, description }) => {
    try {
      if (!statuses.has(sha)) {
        // The combined endpoint returns only the latest status per context,
        // so request cost does not grow with this commit's status history.
        // Octokit leaves this response object intact; extract each page's statuses.
        const latest = await github.paginate(github.rest.repos.getCombinedStatusForRef, {
          ...repo, ref: sha, per_page: 100,
        }, response => response.data.statuses);
        // Statuses are returned newest first. Unlike Actions-created check runs,
        // they do not inherit a workflow suite's event or cancellation state.
        statuses.set(sha, latest);
      }
      const existing = statuses.get(sha).find(status => status.context === name);
      // Commit status history is limited to 1,000 entries per context/SHA.
      // Do not append pending/final pairs on every event or scheduled refresh.
      if ((state === 'pending' && existing) ||
          (existing?.state === state && existing.description === description)) return true;
      const { data: status } = await github.rest.repos.createCommitStatus({
        ...repo, sha, context: name, state, description, target_url: targetUrl,
      });
      statuses.get(sha).unshift(status);
      return true;
    } catch (error) {
      core.error(`Commit ${sha}: unable to publish ${name}: ${error.message}`);
      core.setFailed('Unable to publish a review policy status. Other PRs will still be evaluated.');
      return false;
    }
  };

  // New heads start pending. Existing heads receive only changed decisions.
  // A publication failure for one head must not prevent checking the others.
  const checks = [REVIEW_CHECK_NAME, REQUIREMENTS_CHECK_NAME];
  const ready = new Set();
  const changed = { state: 'failure', description: 'PR changed during evaluation; refresh the review policy.' };
  const unavailable = { state: 'error', description: 'Unable to verify review policy. See workflow logs.' };
  for (const sha of heads.keys()) {
    let initialized = true;
    for (const name of checks) {
      if (!await publish(sha, name, { state: 'pending', description: `Checking ${name.toLowerCase()}.` })) {
        initialized = false;
      }
    }
    if (initialized) ready.add(sha);
  }

  for (const [sha, listedPulls] of heads) {
    if (!statuses.has(sha)) continue;
    try {
      const { ownership, sha: ownershipSha } = await loadOwnership();
      const entries = [];
      for (const listed of listedPulls) {
        const pr = await readPull(listed.number, listed);
        if (!pr || pr.state !== 'open' || pr.head.sha !== sha) {
          entries.push({ pr: listed, [REVIEW_CHECK_NAME]: changed, [REQUIREMENTS_CHECK_NAME]: changed });
          continue;
        }
        const files = await github.paginate(github.rest.pulls.listFiles, {
          ...repo, pull_number: pr.number, per_page: 100,
        });
        const metadataOnlyRelease = isReleasePullRequest(pr, repository) && releaseMetadataOnly(pr, files);
        const entry = { pr, metadataOnlyRelease };
        try {
          const reviews = await github.paginate(github.rest.pulls.listReviews, {
            ...repo, pull_number: pr.number, per_page: 100,
          });
          entry[REVIEW_CHECK_NAME] = evaluate({ pr, ownership, reviews, files, repository });
        } catch (error) {
          core.setFailed(`PR #${pr.number}: unable to verify ownership: ${error.message}`);
          entry[REVIEW_CHECK_NAME] = unavailable;
        }
        try {
          const problem = files.length !== pr.changed_files || !files.length
            ? 'Unable to check visual verification for every changed file.'
            : !metadataOnlyRelease && !isDependabotPullRequest(pr, repository) &&
              await checkRequirements({ pr, files, loadIssue });
          entry[REQUIREMENTS_CHECK_NAME] = problem
            ? { state: 'failure', description: `PR #${pr.number}: ${problem}` }
            : { state: 'success', description: 'PR requirements satisfied.' };
        } catch (error) {
          core.setFailed(`PR #${pr.number}: unable to verify PR requirements: ${error.message}`);
          entry[REQUIREMENTS_CHECK_NAME] = unavailable;
        }
        entries.push(entry);
      }

      // Recheck after API reads. Never publish success for a different revision
      // or target branch from the one whose reviews were evaluated.
      const { data: currentMain } = await github.rest.repos.getBranch({ ...repo, branch: 'main' });
      for (const entry of entries) {
        const latest = await readPull(entry.pr.number);
        if (!latest || latest.state !== 'open' || latest.head.sha !== sha ||
            latest.base.ref !== entry.pr.base.ref || latest.base.sha !== entry.pr.base.sha ||
            currentMain.commit.sha !== ownershipSha) {
          entry[REVIEW_CHECK_NAME] = entry[REQUIREMENTS_CHECK_NAME] = changed;
          entry.metadataOnlyRelease = false;
        } else if (entry.pr.requirementsChanged || latest.requirementsChanged ||
            latest.body !== entry.pr.body || !sameStack(latest.stack, entry.pr.stack)) {
          entry[REQUIREMENTS_CHECK_NAME] = changed;
        }
      }
      if (entries.some(entry => entry.metadataOnlyRelease)) {
        // GITHUB_TOKEN-created release PRs do not trigger pull_request workflows.
        // Report existing required jobs as skipped without running builds.
        const checks = await github.paginate(github.rest.checks.listForRef, { ...repo, ref: sha, per_page: 100 });
        for (const name of RELEASE_REQUIRED_CHECKS) {
          if (checks.some(check => check.name === name && check.app?.slug === 'github-actions' && check.conclusion === 'skipped')) continue;
          await github.rest.checks.create({
            ...repo, name, head_sha: sha, status: 'completed', conclusion: 'skipped',
            details_url: targetUrl,
            output: { title: 'Release metadata only', summary: 'Verified Release Please metadata; builds are skipped. Code owner review is still required.' },
          });
        }
      }
      // Aggregate each check across all PRs sharing the commit. Publish any
      // revocations before granting a success on the other check.
      const results = checks.map(name => {
        const decisions = entries.map(entry => entry[name]);
        const result = decisions.find(d => d.state === 'error') ||
          decisions.find(d => d.state === 'failure') || decisions[0];
        return { name, result };
      });
      for (const { name, result } of results.filter(item => item.result.state !== 'success')) {
        if (!await publish(sha, name, result)) throw new Error(`Failed to revoke ${name}.`);
      }
      for (const { name, result } of results.filter(item => item.result.state === 'success')) {
        if (ready.has(sha)) await publish(sha, name, result);
      }
      for (const entry of entries) {
        for (const name of checks) core.info(`PR #${entry.pr.number} (${sha}) ${name}: ${entry[name].description}`);
      }
      // Policy failures belong to each PR's check. A batch refresh must not fail
      // the triggering owner's workflow because another PR awaits approval.
    } catch (error) {
      core.error(`Commit ${sha}: ${error.message}`);
      for (const name of checks) await publish(sha, name, unavailable);
      core.setFailed('Unable to verify review policy. Other PRs will still be evaluated.');
    }
  }
}

module.exports = { REVIEW_CHECK_NAME, RELEASE_BRANCH, RELEASE_FILES, parseOwnership, isReleasePullRequest, releaseMetadataOnly, evaluate, selectPulls, run };
