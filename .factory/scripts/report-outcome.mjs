// Comments the outcome of a factory-implement run on the change's pull request, and writes it to
// the job summary.
//
// Runs in the workflow's `report` job, which runs no agent code. It reads:
//   - the implement and push job results, as GitHub recorded them (trusted);
//   - the implement job's step results, from the Actions API (trusted): which check failed;
//   - tasks.md on the change branch, from the contents API (the branch as pushed);
//   - the implementer-report artifact: the agent's final message and its step count and cost.
//     That text is written by the agent: it is untrusted data. It is redacted again, cut, and
//     shown only inside a code block, where GitHub renders no @mention, link or HTML. It is never
//     printed to the log, where a line such as ::error:: would be read as a workflow command.
//
// One new comment per run: GitHub notifies on new comments, not on edits.
//
// Then it moves the pull request's labels on (labelsFor): factory:ready always goes, so adding it
// again starts a new run; factory:review comes after DONE, factory:needs-human after any outcome
// a person must look at. Labels change with the workflow's GITHUB_TOKEN (LABEL_TOKEN), not the
// App's: GitHub starts no workflow for its events, so the label workflows do not run (and get
// blocked by the Actions policy) for every label the factory sets. The comment stays the App's,
// so that it shows up in notifications.
//
// The pure functions are exported for the tests in report-outcome.test.mjs (node --test).

import { readFileSync, appendFileSync, existsSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { logSafe } from './lib/log.mjs';
import { redact, cut as cutText, fence } from './lib/text.mjs';

// The agent's final message is cut to its last lines and characters, so a runaway report cannot
// flood the pull request.
const MAX_REPORT_LINES = 60;
const MAX_REPORT_CHARS = 6000;

// Kept as exports of this module for its tests; defined in lib/text.mjs.
export { redact, fence };
export function cut(text, maxLines = MAX_REPORT_LINES, maxChars = MAX_REPORT_CHARS) {
  return cutText(text, maxLines, maxChars);
}

// The status the implementer declared in its final message: the last STATUS line wins.
export function parseStatus(report) {
  const matches = [...report.matchAll(/^STATUS: (DONE|BLOCKED)\b/gm)];
  return matches.length > 0 ? matches[matches.length - 1][1] : null;
}

// Unticked task lines, as the workflow counts them.
export function countOpenTasks(tasksMarkdown) {
  return (tasksMarkdown.match(/^\s*- \[ \]/gm) ?? []).length;
}

// Steps that may fail without failing the job (continue-on-error): never the failed check.
const MAY_FAIL = new Set(['Run the implementer']);

// The first failed step of the implement job, from the Actions API's jobs list.
export function failedStep(jobs) {
  const implement = jobs.find((job) => job.name === 'implement');
  const step = implement?.steps?.find((s) => s.conclusion === 'failure' && !MAY_FAIL.has(s.name));
  return step ? step.name : null;
}

// What happened and what to do next. `agentSteps` is null when the agent report is missing,
// which means the implement job failed before the agent ran.
export function decideOutcome({ implementResult, pushResult, failed, agentSteps, status, openTasks, branch }) {
  if (implementResult === 'cancelled' || pushResult === 'cancelled') {
    return { label: 'CANCELLED', text: 'The run was cancelled. Nothing more was pushed.' };
  }
  if (agentSteps === null) {
    return {
      label: 'FAILED',
      text: `The run failed before the implementer started${failed ? `, at step "${failed}"` : ''}. Nothing was pushed: see the run log.`,
    };
  }
  if (agentSteps === 0) {
    return { label: 'FAILED', text: 'The implementer did not run (no model step). Nothing was pushed: see the errors in the run summary.' };
  }
  if (implementResult !== 'success') {
    return {
      label: 'CHECKS FAILED',
      text: `The implementer ran, but ${failed ? `the step "${failed}"` : 'a check'} failed. Nothing was pushed: see the run log.`,
    };
  }
  if (pushResult === 'failure') {
    return { label: 'PUSH FAILED', text: 'The checks passed, but the push job failed. Nothing was pushed: see the run log.' };
  }
  if (status === 'BLOCKED') {
    return {
      label: 'BLOCKED',
      text: `The implementer needs an answer: read its question below, update the change (design, specs or tasks) on \`${branch}\`, then add the \`factory:ready\` label again.`,
    };
  }
  if (openTasks !== null && openTasks > 0) {
    return {
      label: 'INCOMPLETE',
      text: `${openTasks} open tasks, and the implementer did not report itself blocked. Add the \`factory:ready\` label again: the implementer picks up from the first open task.`,
    };
  }
  if (status !== 'DONE') {
    return { label: 'UNCLEAR', text: 'Every task is ticked, but the implementer did not report `STATUS: DONE`. Read its report below before going on.' };
  }
  return { label: 'DONE', text: 'Every task is ticked and every check passed.' };
}

// The factory's labels. factory:ready starts a run (the workflow's trigger); the others say who
// acts next.
export const LABEL_READY = 'factory:ready';
export const LABEL_REVIEW = 'factory:review';
export const LABEL_NEEDS_HUMAN = 'factory:needs-human';

// The labels to take off and put on the pull request after a run with this outcome. A cancelled
// run was stopped by a person, who decides what comes next: it only loses factory:ready.
export function labelsFor(outcomeLabel) {
  if (outcomeLabel === 'DONE') return { remove: [LABEL_READY], add: [LABEL_REVIEW] };
  if (outcomeLabel === 'CANCELLED') return { remove: [LABEL_READY], add: [] };
  return { remove: [LABEL_READY], add: [LABEL_NEEDS_HUMAN] };
}

// An inline code span for a value the workflow passes in (model id): no backticks inside.
function code(value) {
  return `\`${String(value).replaceAll('`', '')}\``;
}

export function renderComment({ outcome, change, model, runUrl, runId, pushResult, openTasks, agentSteps, costUsd, report }) {
  const pushed = pushResult === 'success' ? 'yes' : 'no';
  const rows = [
    ['Run', `[${runId}](${runUrl})`],
    ['Model', code(model)],
    ['Commits pushed', pushed],
    ['Open tasks', openTasks === null ? 'unknown' : String(openTasks)],
    ['Agent steps', agentSteps === null ? '-' : String(agentSteps)],
    ['Cost', costUsd === null ? '-' : `$${costUsd.toFixed(4)}`],
  ];
  const parts = [
    `### Factory implement \`${change}\`: ${outcome.label}`,
    '',
    outcome.text,
    '',
    '| | |',
    '|---|---|',
    ...rows.map(([k, v]) => `| ${k} | ${v} |`),
  ];
  if (report && report.trim() !== '') {
    parts.push(
      '',
      '<details open><summary>Implementer\'s final report (agent output, long tokens redacted)</summary>',
      '',
      fence(cut(redact(report.trim(), [change]))),
      '',
      '</details>',
    );
  }
  return `${parts.join('\n')}\n`;
}

// --- I/O: everything below talks to GitHub or the file system ---------------------------------

const API = 'https://api.github.com';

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
  if (!res.ok) {
    // Only the status: the body is GitHub's, but there is no need to print it.
    throw new Error(`GitHub API ${init.method ?? 'GET'} ${path.split('?')[0]}: HTTP ${res.status}`);
  }
  return res.json();
}

// The stats come from the implement job, which ran agent code: unreadable stats count as an agent
// that made no step. The parse error is not printed, since it can quote the file.
export function parseStats(text) {
  try {
    const stats = JSON.parse(text);
    return stats !== null && typeof stats === 'object' ? stats : {};
  } catch {
    return {};
  }
}

// Kept as an export of this module for its tests; defined in lib/log.mjs.
export { logSafe };

function readAgentReport(dir) {
  const statsFile = `${dir}/stats.json`;
  if (!existsSync(statsFile)) return { agentSteps: null, costUsd: null, report: '' };
  const stats = parseStats(readFileSync(statsFile, 'utf8'));
  const reportFile = `${dir}/final-report.txt`;
  const report = existsSync(reportFile) ? readFileSync(reportFile, 'utf8') : '';
  const steps = Number.isInteger(stats.steps) && stats.steps >= 0 ? stats.steps : 0;
  const cost = typeof stats.cost_usd === 'number' && Number.isFinite(stats.cost_usd) ? stats.cost_usd : null;
  return { agentSteps: steps, costUsd: cost, report };
}

async function main() {
  const env = process.env;
  const repo = env.GITHUB_REPOSITORY;
  const [owner] = repo.split('/');
  const branch = `change/${env.CHANGE}`;

  const { jobs } = await github(`/repos/${repo}/actions/runs/${env.GITHUB_RUN_ID}/jobs?per_page=100`, env.READ_TOKEN);
  const { agentSteps, costUsd, report } = readAgentReport(env.REPORT_DIR);

  let openTasks = null;
  try {
    const tasksPath = `openspec/changes/${env.CHANGE}/tasks.md`;
    const file = await github(`/repos/${repo}/contents/${tasksPath}?ref=${encodeURIComponent(branch)}`, env.READ_TOKEN);
    openTasks = countOpenTasks(Buffer.from(file.content, 'base64').toString('utf8'));
  } catch {
    openTasks = null;
  }

  const outcome = decideOutcome({
    implementResult: env.IMPLEMENT_RESULT,
    pushResult: env.PUSH_RESULT,
    failed: failedStep(jobs),
    agentSteps,
    status: parseStatus(report),
    openTasks,
    branch,
  });
  const body = renderComment({
    outcome,
    change: env.CHANGE,
    model: env.MODEL,
    runUrl: `${env.GITHUB_SERVER_URL}/${repo}/actions/runs/${env.GITHUB_RUN_ID}`,
    runId: env.GITHUB_RUN_ID,
    pushResult: env.PUSH_RESULT,
    openTasks,
    agentSteps,
    costUsd,
    report,
  });

  // The summary file is rendered as markdown, never read as workflow commands.
  if (env.GITHUB_STEP_SUMMARY) appendFileSync(env.GITHUB_STEP_SUMMARY, body);
  console.log(`outcome: ${outcome.label}`);

  const pulls = await github(`/repos/${repo}/pulls?state=open&head=${encodeURIComponent(`${owner}:${branch}`)}`, env.READ_TOKEN);
  if (pulls.length === 0) {
    console.log(`no open pull request for ${branch}: the outcome is only in the job summary`);
    return;
  }
  const number = pulls[0].number;
  await github(`/repos/${repo}/issues/${number}/comments`, env.WRITE_TOKEN, {
    method: 'POST',
    body: JSON.stringify({ body }),
  });
  console.log(`commented on pull request #${number}`);

  const labels = labelsFor(outcome.label);
  for (const name of labels.remove) {
    try {
      await github(`/repos/${repo}/issues/${number}/labels/${encodeURIComponent(name)}`, env.LABEL_TOKEN, { method: 'DELETE' });
    } catch (err) {
      // HTTP 404: the label was not on the pull request (a manual run, or a person removed it).
      if (!err.message.endsWith('HTTP 404')) throw err;
    }
  }
  if (labels.add.length > 0) {
    await github(`/repos/${repo}/issues/${number}/labels`, env.LABEL_TOKEN, {
      method: 'POST',
      body: JSON.stringify({ labels: labels.add }),
    });
  }
  console.log(`labels: removed ${labels.remove.join(', ')}; added ${labels.add.join(', ') || 'none'}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main().catch((err) => {
    console.log(`::error::reporting the outcome failed: ${logSafe(err.message)}`);
    process.exit(1);
  });
}
