// Ends a factory run (factory.yml): one review on the change's pull request with what is still
// open after the last round, and the label that says who acts next.
//
// Usage: node finish-run.mjs, from the root of a fresh checkout of the change branch (full
// history), with:
//   PR            the pull request number
//   CHANGE, MODEL the change and the model id the run used
//   ROUNDS        the rounds the run could make
//   LAST_ROUND    the last round that concluded (0 for none)
//   FAILED_ROUND  the first round that failed, or empty
//   STATE_DIR     the last round's state (state.json), when LAST_ROUND is not 0
//   SECRET        the model API key, only to check that no text shown contains it
//   TOKEN         the workflow's GITHUB_TOKEN: pull-requests: write, contents: write (to resolve
//                 review threads), actions: read
//
// What it does:
//   - a run whose rounds all concluded: hides the factory's earlier reviews, their line comments
//     and its failure comments as outdated, and resolves the threads they started (they belong to
//     a state of the branch the new review replaces), so that only the new review is in view. Then
//     posts the review of the last round's state, only what is left to fix: why the run ended, a
//     summary table linking to a comment on the code for each finding (on its line, followed to
//     the reviewed commit, when the line is in the diff and nobody changed it since the finding was
//     found; otherwise in the body), what the implementer said when it did not finish, the checks and the cost. It never
//     mentions rounds: how many the agents made is their business. What each round did, the
//     implementer's last report and the findings the verification rejected go to the job summary;
//   - a run that failed: a comment naming the job and step that failed, no review;
//   - then the labels: factory:ready (and the labels of an earlier run) come off, factory:complete
//     or factory:needs-human goes on.
// The labels and the review are set with GITHUB_TOKEN: GitHub starts no workflow for their events.
//
// Runs in the finish job, which runs no code of the branch. The state comes from the conclude job
// of the last round, which validated the agents' output, but the text in it is still the agents':
// it is redacted again and shown only inside code blocks and code spans. Nothing an agent wrote is
// printed to the log.

import { readFileSync, appendFileSync, existsSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { git } from './lib/git.mjs';
import { logError, logSafe } from './lib/log.mjs';
import { fence, wrap } from './lib/text.mjs';
import {
  commentableLines, sortFindings, renderRejected, foldComments, limitBody, safeText, forWhom,
  isForAPerson, CHECK_TITLES,
} from './lib/review.mjs';
import { publicTokens } from './lib/public-tokens.mjs';
import { PASS_TITLES } from './lib/review-passes.mjs';

export const LABEL_READY = 'factory:ready';
export const LABEL_COMPLETE = 'factory:complete';
export const LABEL_NEEDS_HUMAN = 'factory:needs-human';
// factory:review is the label of the workflows before factory.yml: an old run may have left it.
const OLD_LABELS = ['factory:review'];

// Steps that may fail without failing their job (continue-on-error): never the cause of a failure.
const MAY_FAIL = new Set(['Run the implementer', 'Run the reviewer', 'Run the verifier']);

const isBlocking = (finding) => finding.severity !== 'minor';
const usd = (value) => `$${(value ?? 0).toFixed(2)}`;

// Whether the last round leaves the run complete: nothing left, or the implementer had no round
// left for what is only minor (ifLast, conclude-round.mjs).
const endsComplete = (state) => state.next === 'complete' || (state.next === 'implement' && state.ifLast === 'complete');

// The outcome of the run: { title, label }.
export function decideOutcome({ state, failedRound }) {
  if (failedRound || !state) return { title: 'FAILED', label: LABEL_NEEDS_HUMAN };
  if (endsComplete(state)) return { title: 'COMPLETE', label: LABEL_COMPLETE };
  return { title: 'NEEDS HUMAN', label: LABEL_NEEDS_HUMAN };
}

// Why the run ended as it did, in one line. The rounds are the agents' business: the line says what
// is left, never in which round it was found or how many rounds the run made.
export function finalReason(state) {
  const blocking = state.findings.filter(isBlocking);
  const forYou = blocking.filter(isForAPerson).length;
  const forImplementer = blocking.length - forYou;
  const minor = state.findings.length - blocking.length;
  const minorText = minor > 0 ? ` ${minor} minor finding(s) do not block.` : '';
  if (endsComplete(state)) return `**Why:** no blocking findings.${minorText}`;
  const reasons = [];
  const status = state.implementer?.status;
  if (state.implement && status === 'BLOCKED') reasons.push('the implementer is blocked and asks a question (below)');
  else if (state.implement && status !== 'DONE') reasons.push('the implementer did not report `STATUS: DONE` (its report is below)');
  const incomplete = Array.isArray(state.incomplete) ? state.incomplete.filter((p) => PASS_TITLES[p.pass]) : [];
  if (!state.review) reasons.push('the run did not review the work');
  else if (incomplete.length > 0) {
    const passes = incomplete.map((p) => `the ${PASS_TITLES[p.pass]} pass (${p.reason})`).join(', ');
    reasons.push(`no usable result from ${passes}: nobody looked at what it covers`);
  } else if (state.verdict === null) reasons.push(`${state.missing} review pass(es) left no usable result`);
  if (state.failed.length > 0) reasons.push(`${state.failed.map((c) => `\`${CHECK_TITLES[c.name]}\``).join(' and ')} failed`);
  if (forYou > 0) reasons.push(`${forYou} blocking finding(s) for you`);
  if (forImplementer > 0) reasons.push(`${forImplementer} blocking finding(s) the implementer did not fix`);
  if (state.openTasks) reasons.push(`${state.openTasks} task(s) still open`);
  if (state.unexplained > 0 && incomplete.length === 0) reasons.push(`${state.unexplained} pass(es) asked for changes with findings that could not be read`);
  return `**Why:** ${reasons.join('; ') || 'the review asks for changes'}.${minorText}`;
}

// What the run cost, all rounds together.
export function costLine(state) {
  const implementer = state.history.reduce((sum, h) => sum + (h.implementer?.cost ?? 0), 0);
  const review = state.history.reduce((sum, h) => sum + (h.review?.cost ?? 0), 0);
  return `Cost ${usd(implementer + review)} (implementer ${usd(implementer)}, review ${usd(review)}).`;
}

const NEXT_STEP = {
  COMPLETE: 'Next: read the minor findings, if any, then add `factory:archive`.',
  'NEEDS HUMAN': 'Next: decide on the findings for you, update the change if needed, then add `factory:ready` to start a new run from scratch; or fix by hand and add `factory:archive`.',
};

// One finding, as a comment on the code or in the body. Agent text only inside the code block.
export function renderFindingText(finding, safe, nearLine) {
  const lines = [];
  if (nearLine) lines.push(`Near line ${finding.line}: the line changed after this was found.`);
  if (finding.requirement) lines.push(`Requirement: ${finding.requirement}`);
  lines.push(`Problem: ${finding.problem}`);
  if (finding.fix) lines.push(`Fix: ${finding.fix}`);
  const severity = finding.severity === 'minor' ? 'minor' : '**blocking**';
  return `#${finding.number} · ${severity} · for ${forWhom(finding)} · **${finding.category}**\n\n${fence(wrap(safe(lines.join('\n'))))}`;
}

// Where a line of a file is after the changes of `diff` (git diff -U0 of that file): its new
// number, or null when the change touched the line itself or deleted the file. An empty diff
// leaves it where it was.
export function followLine(diff, line) {
  if (/^\+\+\+ \/dev\/null$/m.test(diff)) return null;
  let shift = 0;
  for (const match of diff.matchAll(/^@@ -(\d+)(?:,(\d+))? \+\d+(?:,(\d+))? @@/gm)) {
    const start = Number(match[1]);
    const removed = match[2] === undefined ? 1 : Number(match[2]);
    const added = match[3] === undefined ? 1 : Number(match[3]);
    // With no line removed, the lines are added after line `start`.
    if (removed === 0 ? line <= start : line < start) break;
    if (removed > 0 && line < start + removed) return null;
    shift += added - removed;
  }
  return line + shift;
}

// Where a finding goes: a comment on its line when that line is in the diff. A finding found on an
// earlier commit follows its line to the reviewed commit (`lineNow(commit, path, line)`, a number
// or null): when someone changed that line, it goes in the body, "near" its old line. Returns the
// findings with their lines now, { placed, comments: [{ number, path, line, side }], inBody }.
export function placeFindings({ findings, state, commentable, lineNow }) {
  const commitOf = new Map(state.history.map((h) => [h.round, h.commit]));
  const placed = [];
  const comments = [];
  const inBody = [];
  for (const finding of findings) {
    const foundAt = commitOf.get(finding.round) ?? state.commit;
    const line = !finding.path || !finding.line ? null : foundAt === state.commit ? finding.line : lineNow(foundAt, finding.path, finding.line);
    const now = line === null ? finding : { ...finding, line };
    placed.push(now);
    if (line !== null && commentable.get(finding.path)?.has(line)) {
      comments.push({ number: finding.number, path: finding.path, line, side: 'RIGHT' });
    } else {
      inBody.push({ ...now, nearLine: Boolean(finding.path && finding.line && line === null) });
    }
  }
  return { placed, comments, inBody };
}

// A path segment for a URL in markdown: also the characters encodeURIComponent leaves that would
// end the link.
const urlSegment = (text) => encodeURIComponent(text).replace(/[()!'*~]/g, (c) => `%${c.charCodeAt(0).toString(16).toUpperCase()}`);

// Where a finding is: the file name and line in a code span, linked to its comment on the code
// (`links`, by number, once posted) or to the line of the file in the reviewed commit. The path is
// the agent's text: it is linked only when it is a file of the diff (`files`) and redaction leaves
// it alone, otherwise shown redacted with no link.
function placeLink(finding, { links, blobUrl, safe, files }) {
  if (!finding.path) return '';
  const path = String(finding.path);
  const line = finding.line ? `:${finding.line}` : '';
  const shown = safe(path);
  if (shown !== path || !files.has(path)) return `\`${shown.replace(/[`\r\n|]/g, ' ')}${line}\``;
  const name = path.split('/').pop().replace(/[`\r\n|]/g, ' ');
  const url = links.get(finding.number) ?? `${blobUrl}/${path.split('/').map(urlSegment).join('/')}${finding.line ? `#L${finding.line}` : ''}`;
  return `[\`${name}${line}\`](${url})`;
}

// The summary table: every finding left, with the link to its comment.
export function summaryTable(findings, safe, place) {
  if (findings.length === 0) return [];
  const rows = findings.map((f) => {
    const title = f.title || (f.problem.length > 100 ? `${f.problem.slice(0, 99)}…` : f.problem);
    const severity = f.severity === 'minor' ? 'minor' : '**blocking**';
    const who = isForAPerson(f) ? '**you**' : 'implementer';
    const text = safe(title).replace(/[`\s]+/g, ' ').replace(/\|/g, '\\|').trim();
    return `| ${f.number} | ${severity} | ${who} | \`${text}\` | ${place(f)} |`;
  });
  return ['| # | Severity | For | Problem | Where |', '|---|---|---|---|---|', ...rows, ''];
}

// The review to post: { body, comments }. Only what is left to fix: a summary table with a link to
// each finding's comment on the code (`links`: comment URLs by finding number, known once the
// review is posted; until then the links go to the lines of the files), the findings that could not
// be put on a line, and the checks. Nothing about rounds.
export function renderFinal({ state, outcome, safe, commentable, lineNow, change, model, runUrl, blobUrl, links = new Map() }) {
  const { placed: findings, comments, inBody } = placeFindings({ findings: sortFindings(state.findings), state, commentable, lineNow });
  const byNumber = new Map(findings.map((f) => [f.number, f]));
  const place = (f, withLinks = links) => placeLink(f, { links: withLinks, blobUrl, safe, files: commentable });
  const parts = [
    `### Factory \`${change}\`: ${outcome.title}`,
    '',
    finalReason(state),
    '',
    ...summaryTable(findings, safe, place),
    NEXT_STEP[outcome.title],
    '',
  ];
  if (state.implementer && state.implementer.status !== 'DONE') {
    parts.push(`**Implementer**: \`${state.implementer.status ?? 'no status'}\``, '', fence(safe(state.implementer.report || '(no report)')), '');
  }
  if (state.review) {
    parts.push(...state.checks.map((c) => `- \`${CHECK_TITLES[c.name]}\`: ${c.exit === 0 ? 'passed' : Number.isInteger(c.exit) ? `failed (exit ${c.exit})` : 'did not run'}`), '');
    if (state.verificationError) parts.push(`Verification gave no usable result (${state.verificationError}): the last findings are not verified.`, '');
  }
  for (const check of state.failed) {
    parts.push(`**\`${CHECK_TITLES[check.name]}\` failed**: the end of its log`, '', fence(safe(check.log || '(no output)')), '');
  }
  if (inBody.length > 0) {
    parts.push('**Findings without a comment on the code**', '', ...inBody.flatMap((f) => [`${renderFindingText(f, safe, f.nearLine)}${f.path ? `\n\nIn ${place(f, new Map())}.` : ''}`, '']));
  }
  parts.push(`${costLine(state)} Run [${runUrl.split('/').pop()}](${runUrl}), model \`${String(model).replace(/[`\r\n|]/g, '')}\`, commit \`${state.commit.slice(0, 7)}\`.`, '');
  return {
    body: limitBody(parts.join('\n')),
    comments: comments.map((c) => ({ path: c.path, line: c.line, side: c.side, body: renderFindingText(byNumber.get(c.number), safe, false) })),
  };
}

// The comment URLs by finding number, from the review's comments as GitHub returns them: each
// comment starts with "#<number> ·".
export function commentLinks(comments) {
  const links = new Map();
  for (const c of comments) {
    const match = /^#(\d+) · /.exec(String(c.body ?? ''));
    if (match && typeof c.html_url === 'string' && c.html_url.startsWith('https://')) links.set(Number(match[1]), c.html_url);
  }
  return links;
}

// What the run looked at and rejected, for the job summary only: not for the pull request, which
// shows only what is left to fix.
export function renderRunDetails(state, safe) {
  const lines = ['### Run details', ''];
  for (const h of state.history) {
    const bits = [];
    if (h.implementer) bits.push(`implementer \`${h.implementer.status ?? 'no status'}\``);
    if (h.review) bits.push(`${h.review.forImplementer} blocking for the implementer, ${h.review.forYou} for you, ${h.review.minor} minor`);
    lines.push(`- round ${h.round} (\`${String(h.commit).slice(0, 7)}\`): ${bits.join(', ') || 'no review'}`);
  }
  lines.push('');
  if (state.implementer?.report) lines.push('**Implementer\'s last report**', '', fence(safe(state.implementer.report)), '');
  if (state.rejected.length > 0) lines.push('**Findings rejected by the last verification**', '', ...state.rejected.flatMap((f) => [renderRejected(f, safe), '']));
  return `${lines.join('\n')}\n`;
}

// The first job of the run that failed, and its first failed step: { job, step }, or null.
export function firstFailure(jobs) {
  for (const job of jobs) {
    if (job.conclusion !== 'failure') continue;
    const step = (job.steps ?? []).find((s) => s.conclusion === 'failure' && !MAY_FAIL.has(s.name));
    return { job: job.name, step: step?.name ?? null };
  }
  return null;
}

// The comment for a run that failed. Job and step names come from the Actions API: the workflow's
// own names, shown in code spans all the same.
// The job's name without its round ("round 2 / implement" is "implement"): rounds are the agents'
// business.
export function renderFailure({ change, failure, runUrl }) {
  const name = (text) => `\`${String(text).replace(/^round \d+ \/ /, '').replace(/[`\r\n]/g, '')}\``;
  const where = failure ? ` at ${name(failure.job)}${failure.step ? `, step ${name(failure.step)}` : ''}` : '';
  return [
    `### Factory \`${change}\`: FAILED`,
    '',
    `The run failed${where}. Commits it pushed before the failure stay on the branch; nothing was reviewed after it. See the [run](${runUrl}).`,
    '',
    'Next: look at the run, then add `factory:ready` to start again from scratch.',
    '',
  ].join('\n');
}

// The unresolved review threads the factory started: their first comment is by the workflow's bot.
export function factoryThreads(threads, bot) {
  return threads.filter((t) => !t.isResolved && t.comments?.nodes?.[0]?.author?.login === bot).map((t) => t.id);
}

// What the factory posted on the pull request and is not hidden yet: its reviews and their line
// comments, and its failure comments. Its own by author (the workflow's bot) and by title (every
// review and failure comment starts with "### Factory `"), so that other bots' comments stay.
export function factoryPosts({ reviews, comments }, bot) {
  const ours = (node) => node?.author?.login === bot && String(node.body ?? '').startsWith('### Factory `');
  const ids = [];
  for (const review of reviews.filter(ours)) {
    if (!review.isMinimized) ids.push(review.id);
    for (const comment of review.comments?.nodes ?? []) if (!comment.isMinimized) ids.push(comment.id);
  }
  for (const comment of comments.filter(ours)) if (!comment.isMinimized) ids.push(comment.id);
  return ids;
}

// --- I/O ----------------------------------------------------------------------------------------

const API = 'https://api.github.com';
// The login of GITHUB_TOKEN's bot in the GraphQL API.
const BOT = 'github-actions';

async function github(path, token, init = {}) {
  const res = await fetch(`${API}${path}`, {
    ...init,
    headers: {
      Accept: 'application/vnd.github+json',
      Authorization: `Bearer ${token}`,
      'X-GitHub-Api-Version': '2022-11-28',
      ...(init.headers ?? {}),
    },
  });
  if (!res.ok) throw new Error(`GitHub API ${init.method ?? 'GET'} ${path}: HTTP ${res.status}`);
  return res.status === 204 ? null : res.json();
}

async function graphql(query, variables, token) {
  const result = await github('/graphql', token, { method: 'POST', body: JSON.stringify({ query, variables }) });
  if (result.errors?.length) throw new Error(`GitHub GraphQL: ${result.errors.map((e) => e.message).join('; ')}`);
  return result.data;
}

async function resolveFactoryThreads(repo, pr, token) {
  const [owner, name] = repo.split('/');
  const data = await graphql(
    `query($owner: String!, $name: String!, $pr: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $pr) {
        reviewThreads(first: 100) { nodes { id isResolved comments(first: 1) { nodes { author { login } } } } }
      } }
    }`,
    { owner, name, pr },
    token,
  );
  const ids = factoryThreads(data.repository.pullRequest.reviewThreads.nodes, BOT);
  for (const id of ids) {
    await graphql('mutation($id: ID!) { resolveReviewThread(input: { threadId: $id }) { thread { id } } }', { id }, token);
  }
  return ids.length;
}

// Hides what the factory posted earlier as outdated: the new review replaces it.
async function hideFactoryPosts(repo, pr, token) {
  const [owner, name] = repo.split('/');
  const data = await graphql(
    `query($owner: String!, $name: String!, $pr: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $pr) {
        reviews(first: 100) { nodes { id isMinimized body author { login } comments(first: 100) { nodes { id isMinimized } } } }
        comments(first: 100) { nodes { id isMinimized body author { login } } }
      } }
    }`,
    { owner, name, pr },
    token,
  );
  const pull = data.repository.pullRequest;
  const ids = factoryPosts({ reviews: pull.reviews.nodes, comments: pull.comments.nodes }, BOT);
  for (const id of ids) {
    await graphql('mutation($id: ID!) { minimizeComment(input: { subjectId: $id, classifier: OUTDATED }) { minimizedComment { isMinimized } } }', { id }, token);
  }
  return ids.length;
}

async function setLabels(repo, pr, add, token) {
  for (const label of [LABEL_READY, LABEL_COMPLETE, LABEL_NEEDS_HUMAN, ...OLD_LABELS].filter((l) => l !== add)) {
    try {
      await github(`/repos/${repo}/issues/${pr}/labels/${encodeURIComponent(label)}`, token, { method: 'DELETE' });
    } catch (err) {
      // HTTP 404: the label was not on the pull request.
      if (!err.message.endsWith('HTTP 404')) throw err;
    }
  }
  await github(`/repos/${repo}/issues/${pr}/labels`, token, { method: 'POST', body: JSON.stringify({ labels: [add] }) });
}

function readState(dir) {
  try {
    const file = `${dir}/state.json`;
    const value = dir && existsSync(file) ? JSON.parse(readFileSync(file, 'utf8')) : null;
    return value !== null && typeof value === 'object' && Array.isArray(value.findings) && Array.isArray(value.history) ? value : null;
  } catch {
    return null;
  }
}

async function main() {
  const env = process.env;
  const repo = env.GITHUB_REPOSITORY;
  const pr = Number(env.PR);
  const lastRound = Number(env.LAST_ROUND);
  const failedRound = env.FAILED_ROUND ? Number(env.FAILED_ROUND) : null;
  const runUrl = `${env.GITHUB_SERVER_URL}/${repo}/actions/runs/${env.GITHUB_RUN_ID}`;
  const state = lastRound > 0 ? readState(env.STATE_DIR) : null;
  if (state && state.round !== lastRound) throw new Error(`the state is of round ${state.round}, not ${lastRound}`);
  const outcome = decideOutcome({ state, failedRound });

  if (outcome.title === 'FAILED') {
    const { jobs } = await github(`/repos/${repo}/actions/runs/${env.GITHUB_RUN_ID}/jobs?per_page=100`, env.TOKEN);
    const body = renderFailure({ change: env.CHANGE, failure: firstFailure(jobs), runUrl });
    if (env.GITHUB_STEP_SUMMARY) appendFileSync(env.GITHUB_STEP_SUMMARY, body);
    await github(`/repos/${repo}/issues/${pr}/comments`, env.TOKEN, { method: 'POST', body: JSON.stringify({ body }) });
  } else {
    const safe = safeText(env.SECRET ?? '', new Set([env.CHANGE, ...publicTokens()]));
    const diff = git(['-c', 'core.quotePath=false', 'diff', '--no-color', '--no-ext-diff', state.base, state.commit]);
    const lineNow = (commit, path, line) => {
      try {
        return followLine(git(['-c', 'core.quotePath=false', 'diff', '-U0', '--no-color', '--no-ext-diff', commit, state.commit, '--', path]), line);
      } catch {
        return null;
      }
    };
    const blobUrl = `${env.GITHUB_SERVER_URL}/${repo}/blob/${state.commit}`;
    const render = (links) => renderFinal({
      state, outcome, safe, commentable: commentableLines(diff), lineNow, change: env.CHANGE, model: env.MODEL ?? '', runUrl, blobUrl, links,
    });
    const { body, comments } = render(new Map());
    if (env.GITHUB_STEP_SUMMARY) appendFileSync(env.GITHUB_STEP_SUMMARY, `${foldComments(body, comments)}\n${renderRunDetails(state, safe)}`);
    // Tidying only: a failure here must not keep the review from being posted.
    try {
      const hidden = await hideFactoryPosts(repo, pr, env.TOKEN);
      console.log(`hid ${hidden} earlier factory review(s) and comment(s) as outdated`);
    } catch (err) {
      console.log(`::warning::hiding the earlier factory reviews failed: ${logSafe(err.message)}`);
    }
    try {
      const resolved = await resolveFactoryThreads(repo, pr, env.TOKEN);
      console.log(`resolved ${resolved} thread(s) of earlier factory reviews`);
    } catch (err) {
      console.log(`::warning::resolving the threads of earlier factory reviews failed: ${logSafe(err.message)}`);
    }
    const post = (payload) => github(`/repos/${repo}/pulls/${pr}/reviews`, env.TOKEN, {
      method: 'POST', body: JSON.stringify({ commit_id: state.commit, event: 'COMMENT', ...payload }),
    });
    let review;
    try {
      review = await post({ body, comments });
    } catch (err) {
      if (comments.length === 0) throw err;
      console.log(`::warning::posting the line comments failed (${logSafe(err.message)}): posting them in the review body`);
      review = await post({ body: foldComments(body, comments) });
      comments.length = 0;
    }
    // The table links to the comments, whose URLs exist only now. A failure here leaves the links
    // to the lines of the files.
    if (comments.length > 0) {
      try {
        const posted = await github(`/repos/${repo}/pulls/${pr}/reviews/${review.id}/comments?per_page=100`, env.TOKEN);
        const linked = render(commentLinks(posted));
        await github(`/repos/${repo}/pulls/${pr}/reviews/${review.id}`, env.TOKEN, { method: 'PUT', body: JSON.stringify({ body: linked.body }) });
      } catch (err) {
        console.log(`::warning::linking the table to the comments failed: ${logSafe(err.message)}`);
      }
    }
    console.log(`posted the review: ${outcome.title}, ${comments.length} line comment(s)`);
  }
  await setLabels(repo, pr, outcome.label, env.TOKEN);
  console.log(`label: ${outcome.label}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main().catch((err) => {
    logError(`finishing the run failed: ${err.message}`);
    process.exit(1);
  });
}
