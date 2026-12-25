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
//     a state of the branch the new review replaces), so that only the new review is in view; then
//     posts the review of the
//     last round's state: the verdict and why, a table of the open findings, a comment on the line
//     of each one (when the line is in the diff and its file has not changed since the round that
//     found it), what the implementer said when it did not finish, and one line per round;
//   - a run where a round failed: a comment naming the job and step that failed, no review;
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
import { git, gitRaw } from './lib/git.mjs';
import { logError, logSafe } from './lib/log.mjs';
import { fence } from './lib/text.mjs';
import {
  commentableLines, sortFindings, findingsTable, renderFinding, renderRejected, foldComments, limitBody, safeText,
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

// Why the run ended as it did, in one line.
export function finalReason(state, rounds) {
  const blocking = state.findings.filter(isBlocking);
  const forYou = blocking.filter(isForAPerson).length;
  const forImplementer = blocking.length - forYou;
  const minor = state.findings.length - blocking.length;
  const minorText = minor > 0 ? ` ${minor} minor finding(s) do not block.` : '';
  if (endsComplete(state)) {
    const noRound = state.next === 'implement' ? ` The implementer had no round left for them (${state.round} of ${rounds}).` : '';
    return `**Why:** no blocking findings.${minorText}${noRound}`;
  }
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
  if (forImplementer > 0) reasons.push(`${forImplementer} blocking finding(s) for the implementer`);
  if (state.openTasks) reasons.push(`${state.openTasks} task(s) still open`);
  if (state.unexplained > 0 && incomplete.length === 0) reasons.push(`${state.unexplained} pass(es) asked for changes with findings that could not be read`);
  const exhausted = state.next === 'implement' ?` after the last round (${state.round} of ${rounds})` : '';
  return `**Why:** ${reasons.join('; ') || 'the review asks for changes'}${exhausted}.${minorText}`;
}

// One line per round: what the implementer reported and what blocked after the review.
export function roundsLine(state, rounds) {
  const parts = state.history.map((h) => {
    const bits = [];
    if (h.implementer) bits.push(`implementer \`${h.implementer.status ?? 'no status'}\``);
    if (h.review) {
      const unusable = (h.review.incomplete ?? []).filter((pass) => PASS_TITLES[pass]);
      bits.push(`${h.review.forImplementer} blocking for the implementer, ${h.review.forYou} for you${h.review.failed.length > 0 ? `, ${h.review.failed.length} check(s) failed` : ''}${unusable.length > 0 ? `, no usable result from ${unusable.map((pass) => PASS_TITLES[pass]).join(', ')}` : ''}`);
    }
    else bits.push('no review');
    return `round ${h.round}: ${bits.join(', ')}`;
  });
  const implementer = state.history.reduce((sum, h) => sum + (h.implementer?.cost ?? 0), 0);
  const review = state.history.reduce((sum, h) => sum + (h.review?.cost ?? 0), 0);
  return `Rounds: ${state.round} of ${rounds} (${parts.join('; ')}). Cost ${usd(implementer + review)} (implementer ${usd(implementer)}, review ${usd(review)}).`;
}

const NEXT_STEP = {
  COMPLETE: 'Next: read the minor findings, if any, then add `factory:archive`.',
  'NEEDS HUMAN': 'Next: decide on the findings for you, update the change if needed, then add `factory:ready` to start a new run from scratch; or fix by hand and add `factory:archive`.',
};

// The review to post: { body, comments }. A finding becomes a comment on its line when that line
// is in the diff (`commentable`) and its file has not changed since the round that found it
// (`unchangedSince(commit, path)`); otherwise it goes in the body, with the round's commit.
export function renderFinal({ state, rounds, outcome, safe, commentable, unchangedSince, change, model, runUrl }) {
  const findings = sortFindings(state.findings);
  const commitOf = new Map(state.history.map((h) => [h.round, h.commit]));
  const comments = [];
  const elsewhere = [];
  for (const finding of findings) {
    const foundAt = commitOf.get(finding.round) ?? state.commit;
    const stillThere = foundAt === state.commit || (finding.path && unchangedSince(foundAt, finding.path));
    if (finding.path && finding.line && stillThere && commentable.get(finding.path)?.has(finding.line)) {
      comments.push({ path: finding.path, line: finding.line, side: 'RIGHT', body: renderFinding(finding, safe, false) });
    } else {
      const asOf = foundAt !== state.commit ? ` (as of round ${finding.round}, \`${foundAt.slice(0, 7)}\`)` : '';
      elsewhere.push(`${renderFinding(finding, safe, true)}${asOf ? `\n\nLine${asOf}.` : ''}`);
    }
  }
  const parts = [
    `### Factory \`${change}\`: ${outcome.title}`,
    '',
    finalReason(state, rounds),
    '',
    ...findingsTable(findings, safe),
    NEXT_STEP[outcome.title],
    '',
  ];
  if (state.implementer && state.implementer.status !== 'DONE') {
    parts.push(`**Implementer, round ${state.round}**: \`${state.implementer.status ?? 'no status'}\``, '', fence(safe(state.implementer.report || '(no report)')), '');
  } else if (state.implementer?.report) {
    parts.push(`<details><summary>Implementer's report, round ${state.round}</summary>`, '', fence(safe(state.implementer.report)), '', '</details>', '');
  }
  parts.push(
    roundsLine(state, rounds),
    '',
    `Run [${runUrl.split('/').pop()}](${runUrl}), model \`${String(model).replace(/[`\r\n|]/g, '')}\`, commit \`${state.commit.slice(0, 7)}\`.`,
    '',
  );
  if (state.review) {
    parts.push(...state.checks.map((c) => `- \`${CHECK_TITLES[c.name]}\`: ${c.exit === 0 ? 'passed' : Number.isInteger(c.exit) ? `failed (exit ${c.exit})` : 'did not run'}`), '');
    if (state.verificationError) parts.push(`Verification gave no usable result (${state.verificationError}): the findings of round ${state.round} are not verified.`, '');
  }
  for (const check of state.failed) {
    parts.push(`**\`${CHECK_TITLES[check.name]}\` failed**: the end of its log`, '', fence(safe(check.log || '(no output)')), '');
  }
  if (elsewhere.length > 0) parts.push('**Findings not on a line of the diff**', '', ...elsewhere.flatMap((f) => [f, '']));
  if (state.rejected.length > 0) {
    parts.push(`<details><summary>Findings rejected by verification in round ${state.round}</summary>`, '', ...state.rejected.flatMap((f) => [renderRejected(f, safe), '']), '</details>', '');
  }
  return { body: limitBody(parts.join('\n')), comments };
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
export function renderFailure({ change, failedRound, failure, runUrl }) {
  const name = (text) => `\`${String(text).replace(/[`\r\n]/g, '')}\``;
  const where = failure ? ` at ${name(failure.job)}${failure.step ? `, step ${name(failure.step)}` : ''}` : '';
  const round = failedRound ? `Round ${failedRound} failed${where}.` : `The run failed${where} before any round concluded.`;
  return [
    `### Factory \`${change}\`: FAILED`,
    '',
    `${round} Commits pushed by earlier rounds stay on the branch; nothing was reviewed after the failure. See the [run](${runUrl}).`,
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
  const rounds = Number(env.ROUNDS);
  const lastRound = Number(env.LAST_ROUND);
  const failedRound = env.FAILED_ROUND ? Number(env.FAILED_ROUND) : null;
  const runUrl = `${env.GITHUB_SERVER_URL}/${repo}/actions/runs/${env.GITHUB_RUN_ID}`;
  const state = lastRound > 0 ? readState(env.STATE_DIR) : null;
  if (state && state.round !== lastRound) throw new Error(`the state is of round ${state.round}, not ${lastRound}`);
  const outcome = decideOutcome({ state, failedRound });

  if (outcome.title === 'FAILED') {
    const { jobs } = await github(`/repos/${repo}/actions/runs/${env.GITHUB_RUN_ID}/jobs?per_page=100`, env.TOKEN);
    const body = renderFailure({ change: env.CHANGE, failedRound, failure: firstFailure(jobs), runUrl });
    if (env.GITHUB_STEP_SUMMARY) appendFileSync(env.GITHUB_STEP_SUMMARY, body);
    await github(`/repos/${repo}/issues/${pr}/comments`, env.TOKEN, { method: 'POST', body: JSON.stringify({ body }) });
  } else {
    const safe = safeText(env.SECRET ?? '', new Set([env.CHANGE, ...publicTokens()]));
    const diff = git(['-c', 'core.quotePath=false', 'diff', '--no-color', '--no-ext-diff', state.base, state.commit]);
    const unchangedSince = (commit, path) => {
      try {
        gitRaw(['diff', '--quiet', commit, state.commit, '--', path]);
        return true;
      } catch {
        return false;
      }
    };
    const { body, comments } = renderFinal({
      state, rounds, outcome, safe, commentable: commentableLines(diff), unchangedSince, change: env.CHANGE, model: env.MODEL ?? '', runUrl,
    });
    if (env.GITHUB_STEP_SUMMARY) appendFileSync(env.GITHUB_STEP_SUMMARY, foldComments(body, comments));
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
    try {
      await post({ body, comments });
    } catch (err) {
      if (comments.length === 0) throw err;
      console.log(`::warning::posting the line comments failed (${logSafe(err.message)}): posting them in the review body`);
      await post({ body: foldComments(body, comments) });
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
