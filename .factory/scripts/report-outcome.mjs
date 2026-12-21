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
// The pure functions are exported for the tests in report-outcome.test.mjs (node --test).

import { readFileSync, appendFileSync, existsSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

// Same rule as the workflow's redact(): any run of 20 or more token characters could be a key.
// A second line of defence only: the implement job drops a report that contains the key itself.
const LONG_TOKEN = /[A-Za-z0-9_-]{20,}/g;
// The agent's final message is cut to its last lines and characters, so a runaway report cannot
// flood the pull request.
const MAX_REPORT_LINES = 60;
const MAX_REPORT_CHARS = 6000;
const MIN_FENCE = 3;

export function redact(text) {
  return text.replace(LONG_TOKEN, '[redacted]');
}

// The last lines and characters of text, marked as cut when they are.
export function cut(text, maxLines = MAX_REPORT_LINES, maxChars = MAX_REPORT_CHARS) {
  let lines = text.split('\n');
  let cutDone = false;
  if (lines.length > maxLines) {
    lines = lines.slice(-maxLines);
    cutDone = true;
  }
  let out = lines.join('\n');
  if (out.length > maxChars) {
    out = out.slice(-maxChars);
    cutDone = true;
  }
  return cutDone ? `[... cut ...]\n${out}` : out;
}

// A fenced code block that text cannot close: the fence is longer than any run of backticks in it.
export function fence(text) {
  const longest = Math.max(0, ...(text.match(/`+/g) ?? []).map((run) => run.length));
  const ticks = '`'.repeat(Math.max(MIN_FENCE, longest + 1));
  return `${ticks}text\n${text}\n${ticks}`;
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
      text: `The implementer needs an answer: read its question below, update the change (design, specs or tasks) on \`${branch}\`, then run the workflow again.`,
    };
  }
  if (openTasks !== null && openTasks > 0) {
    return {
      label: 'INCOMPLETE',
      text: `${openTasks} open tasks, and the implementer did not report itself blocked. Run the workflow again: it picks up from the first open task.`,
    };
  }
  if (status !== 'DONE') {
    return { label: 'UNCLEAR', text: 'Every task is ticked, but the implementer did not report `STATUS: DONE`. Read its report below before going on.' };
  }
  return { label: 'DONE', text: 'Every task is ticked and every check passed.' };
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
      fence(cut(redact(report.trim()))),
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

// An error message made safe for the log: one line, no workflow command marker.
export function logSafe(message) {
  return String(message).replace(/[\r\n]+/g, ' ').replaceAll('::', ': :');
}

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
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main().catch((err) => {
    console.log(`::error::reporting the outcome failed: ${logSafe(err.message)}`);
    process.exit(1);
  });
}
