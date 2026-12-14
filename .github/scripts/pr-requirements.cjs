// Parse the repository templates as plain text. Never execute PR or issue content.
function parseBody(body) {
  const sections = new Map();
  const issues = new Set();
  let section;
  let fence;
  for (const line of (body || '').replace(/<!--[\s\S]*?(?:-->|$)/g, '').split(/\r?\n/)) {
    const marker = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line);
    if (fence) {
      if (marker && marker[1].startsWith(fence) && !marker[2].trim()) fence = undefined;
      continue;
    }
    if (marker) {
      fence = marker[1];
      continue;
    }
    if (/^(?: {4}|\t|\s*>)/.test(line)) continue;
    const text = line.trim();
    const heading = /^#{1,6}\s+(.+)$/.exec(text);
    if (heading) {
      section = heading[1].toLowerCase();
      if (!sections.has(section)) sections.set(section, []);
      continue;
    }
    const closes = /^Closes #([1-9]\d*)$/i.exec(text);
    if (closes) issues.add(Number(closes[1]));
    else if (section && text && !/^Closes #/i.test(text)) sections.get(section).push(text);
  }
  return { sections, issues };
}

function hasText(text) {
  const words = text.trim().replace(/^(?:[-*+] *)?\[[ xX]\]/, '').replace(/[^\p{L}\p{N}]/gu, '');
  return words.length > 0 && !/^(?:todo|tbd|na|none|pending)$/i.test(words);
}

function validIssueTitle(title) {
  const match = /^(?:feat|fix|deps|chore|epic)(?:\(([a-z0-9][a-z0-9-]*)\))?!?: (\S.*)$/.exec(title?.trim() || '');
  return match && !['backend', 'frontend', 'euroscope-plugin', 'docs'].includes(match[1]) &&
    hasText(match[2]) && !match[2].endsWith('.');
}

function needsVisualCheck(path) {
  if (path === 'frontend/index.html' || path?.startsWith('euroscope-plugin/src/plugin/graphics/')) return true;
  return /^frontend\/(src|public)\//.test(path) && !/\.(test|spec)\./.test(path) &&
    /\.(tsx|jsx|css|scss|svg|png|jpe?g|webp|html|ico|gif|woff2?)$/i.test(path);
}

async function checkRequirements({ pr, files, loadIssue }) {
  if (pr.base.ref !== 'main' && !(pr.stack?.position > 1 && pr.stack.base?.ref === 'main')) {
    return 'Use gh stack to link this PR into a native stack rooted at main.';
  }
  const { sections, issues } = parseBody(pr.body);
  if (!issues.size) return 'Add a standalone Closes #123 line with the actual issue number.';
  if (issues.size > 10) return 'GitHub supports at most ten linked issues per PR.';
  for (const name of ['Problem', 'Fix', 'Verification']) {
    if (!sections.get(name.toLowerCase())?.some(hasText)) return `Fill in the PR section "## ${name}".`;
  }
  if (files.some(file => needsVisualCheck(file.filename) || needsVisualCheck(file.previous_filename)) &&
      !sections.get('visual verification')?.some(hasText)) {
    return 'Describe the UI checks or explain why nothing visible changed under "## Visual verification".';
  }
  const rounds = sections.get('subagent reviews') || [];
  for (const round of [1, 2]) {
    const prefix = new RegExp(`^[-*] +Round ${round} *[—–:-] *`, 'i');
    if (!rounds.some(line => prefix.test(line) && hasText(line.replace(prefix, '')))) {
      return `Summarize Round ${round} under "## Subagent reviews" using the PR template.`;
    }
  }
  for (const number of issues) {
    if (!Number.isSafeInteger(number)) return 'Invalid issue number in Closes reference.';
    const issue = await loadIssue(number);
    if (!issue || issue.pull_request || issue.number !== number) {
      return `Closes #${number} must reference an existing issue in this repository.`;
    }
    if (!validIssueTitle(issue.title)) {
      return `Retitle #${number} using feat, fix, deps, chore or epic, an optional domain scope and a short subject.`;
    }
    const { sections: details } = parseBody(issue.body);
    if (!details.get('problem')?.some(hasText)) return `Describe the problem under "## Problem" on issue #${number}.`;
    if (!details.get('acceptance criteria')?.some(line => {
      const item = /^[-*] +\[[ xX]\] +(.+)$/.exec(line);
      return item && hasText(item[1]);
    })) return `Add a checklist under "## Acceptance criteria" on issue #${number}.`;
  }
}

module.exports = { parseBody, checkRequirements };
