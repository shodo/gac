// Summarizes the implementer's run from OpenCode's JSON events, for people and for the report job.
//
// Usage: SECRET=<key> node summarize-agent-run.mjs <events.jsonl> <report-dir>
//
// Writes:
//   - the job summary ($GITHUB_STEP_SUMMARY): tools used, errors, tokens and cost, and the end of
//     the agent's text;
//   - <report-dir>/final-report.txt and stats.json, uploaded for the report job, which comments
//     the outcome on the pull request: the agent's last message, its step count and its cost.
//
// The agent has the API key, so its raw events are never printed, and its text is never written
// to the log, where a line such as ::error:: would be read as a workflow command. Its text is
// redacted, and left out entirely when it contains the key itself (lib/text.mjs). Artifacts of a
// public repository can be downloaded by any signed-in user.
//
// Runs in the implement job, after the agent and before any agent-written test. It still runs
// after agent code (the agent runs make check), so its output is a convenience, not evidence:
// the push job's checks decide what is pushed.

import { readFileSync, writeFileSync, appendFileSync, mkdirSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { logError } from './lib/log.mjs';
import { redact, containsKey, cut, fence } from './lib/text.mjs';

const SUMMARY_TEXT_LINES = 40;
const SUMMARY_TEXT_CHARS = 6000;
const ERROR_MESSAGE_CHARS = 300;
const LEFT_OUT = '[report left out: it contained the API key]';

// The events, one JSON object per line. Lines that are not JSON objects are skipped: a run cut
// short can leave a half-written last line.
export function parseEvents(jsonl) {
  const events = [];
  for (const line of jsonl.split('\n')) {
    if (line.trim() === '') continue;
    try {
      const event = JSON.parse(line);
      if (event !== null && typeof event === 'object') events.push(event);
    } catch {
      // skipped
    }
  }
  return events;
}

const num = (value) => (typeof value === 'number' && Number.isFinite(value) ? value : 0);

// What the job summary and the report job need, from the events.
export function summarize(events) {
  const finishes = events.filter((e) => e.type === 'step_finish').map((e) => e.part ?? {});
  const tools = new Map();
  for (const e of events.filter((e) => e.type === 'tool_use')) {
    const name = String(e.part?.tool ?? 'unknown');
    tools.set(name, (tools.get(name) ?? 0) + 1);
  }
  const errors = events.filter((e) => e.type === 'error').map((e) => e.error ?? {});
  const texts = events.filter((e) => e.type === 'text').map((e) => String(e.part?.text ?? ''));
  return {
    steps: finishes.length,
    tokens: {
      input: finishes.reduce((sum, p) => sum + num(p.tokens?.input), 0),
      cacheRead: finishes.reduce((sum, p) => sum + num(p.tokens?.cache?.read), 0),
      output: finishes.reduce((sum, p) => sum + num(p.tokens?.output) + num(p.tokens?.reasoning), 0),
    },
    costUsd: finishes.reduce((sum, p) => sum + num(p.cost), 0),
    tools: [...tools.entries()].sort(([a], [b]) => a.localeCompare(b)),
    errors: errors.map((err) => ({
      type: String(err.type ?? 'unknown'),
      status: err.status ?? '-',
      message: String(err.data?.message ?? err.message ?? ''),
    })),
    allText: texts.join('\n'),
    lastText: texts.length > 0 ? texts[texts.length - 1] : '',
  };
}

// Where the agent's time went, from the events' times (milliseconds):
//   - total: from the first event (or tool start) to the last;
//   - tools: the time tools were running, overlaps counted once (tools can run side by side);
//   - model: the rest, which is mostly the model generating its next step.
// Per tool and per command: how many calls and how long they took in all. A bash command is
// grouped by its first two words (`make check`, `go test`), so that repeated verifications add
// up. Events without times are left out of the sums.
const COMMAND_WORDS = 2;
const MAX_COMMANDS = 10;

function toolTime(event) {
  const time = event.part?.state?.time ?? {};
  const start = num(time.start);
  const end = num(time.end);
  return start > 0 && end >= start ? { start, end } : null;
}

// The total length of the intervals, overlaps counted once.
export function unionLength(intervals) {
  let total = 0;
  let current = null;
  for (const { start, end } of [...intervals].sort((a, b) => a.start - b.start)) {
    if (current && start <= current.end) {
      current.end = Math.max(current.end, end);
    } else {
      if (current) total += current.end - current.start;
      current = { start, end };
    }
  }
  return current ? total + current.end - current.start : total;
}

function commandKey(event) {
  const command = event.part?.state?.input?.command;
  if (typeof command !== 'string') return null;
  return command.trim().split(/\s+/).slice(0, COMMAND_WORDS).join(' ');
}

function addTo(map, key, ms) {
  const entry = map.get(key) ?? { calls: 0, ms: 0 };
  entry.calls += 1;
  entry.ms += ms;
  map.set(key, entry);
}

const byTimeDesc = (map) => [...map.entries()]
  .map(([name, { calls, ms }]) => ({ name, calls, ms }))
  .sort((a, b) => b.ms - a.ms || a.name.localeCompare(b.name));

export function summarizeTimes(events) {
  const intervals = [];
  const byTool = new Map();
  const byCommand = new Map();
  for (const event of events.filter((e) => e.type === 'tool_use')) {
    const time = toolTime(event);
    if (!time) continue;
    const ms = time.end - time.start;
    intervals.push(time);
    addTo(byTool, String(event.part?.tool ?? 'unknown'), ms);
    const key = commandKey(event);
    if (key) addTo(byCommand, key, ms);
  }
  // A tool event is stamped when the tool ends: its start counts too.
  const stamps = [
    ...events.map((e) => num(e.timestamp)).filter((t) => t > 0),
    ...intervals.map((i) => i.start),
  ];
  const totalMs = stamps.length > 0 ? Math.max(...stamps) - Math.min(...stamps) : 0;
  const toolsMs = Math.min(unionLength(intervals), totalMs);
  return {
    totalMs,
    toolsMs,
    modelMs: totalMs - toolsMs,
    byTool: byTimeDesc(byTool),
    byCommand: byTimeDesc(byCommand).slice(0, MAX_COMMANDS),
  };
}

const seconds = (ms) => `${Math.round(ms / 1000)}s`;
const share = (ms, totalMs) => (totalMs > 0 ? `${Math.round((100 * ms) / totalMs)}%` : '-');

// The time section of the job summary. Command words are agent text: redacted, and shown only in
// a code block by the caller.
export function renderTimes(times, key, keep = []) {
  const rows = (entries) => entries
    .map(({ name, calls, ms }) => `${seconds(ms).padStart(6)} ${String(calls).padStart(4)}x  ${safeText(name, key, keep).slice(0, 60)}`)
    .join('\n');
  return [
    `total ${seconds(times.totalMs)}: model ${seconds(times.modelMs)} (${share(times.modelMs, times.totalMs)}), tools ${seconds(times.toolsMs)} (${share(times.toolsMs, times.totalMs)})`,
    '',
    'by tool:',
    rows(times.byTool) || '(none)',
    '',
    'bash commands, by first two words:',
    rows(times.byCommand) || '(none)',
  ].join('\n');
}

// Agent text made safe to show: left out if it contains the key, otherwise redacted, except the
// words in `keep` (the change name).
export function safeText(text, key, keep = []) {
  return containsKey(text, key) ? LEFT_OUT : redact(text, keep);
}

// The job summary, in markdown. Everything that could come from the agent or the provider is
// inside a code block.
export function renderSummary({ change, model, summary, key, times = summarizeTimes([]), role = 'Implementer' }) {
  const tools = summary.tools.map(([name, count]) => `${String(count).padStart(5)} ${name}`).join('\n');
  const errorLines = summary.errors.map((e) => `${e.type} (status ${e.status})`);
  // The messages only when the agent never ran: then they come from OpenCode or the provider
  // alone, with no agent text in them. Redacted before cutting, so that a cut cannot leave a
  // short, unredacted piece of a key.
  if (summary.steps === 0) {
    for (const e of summary.errors) {
      if (e.message !== '') errorLines.push(safeText(e.message, key).slice(0, ERROR_MESSAGE_CHARS));
    }
  }
  const stats = {
    steps: summary.steps,
    input: summary.tokens.input,
    cache_read: summary.tokens.cacheRead,
    output: summary.tokens.output,
    cost_usd: summary.costUsd,
  };
  const text = cut(safeText(summary.allText, key, [change]), SUMMARY_TEXT_LINES, SUMMARY_TEXT_CHARS);
  return [
    `## ${role}: ${change}`,
    '',
    // A workflow input, typed by a maintainer: shown as inline code, with no backtick to close it.
    `Model: \`${model.replace(/[`\r\n]/g, '')}\``,
    '',
    '### Tools used',
    fence(tools),
    '### Errors',
    fence(errorLines.join('\n')),
    '### Tokens and cost',
    fence(JSON.stringify(stats, null, 2)),
    '### Time',
    fence(renderTimes(times, key, [change])),
    '### Final report (long tokens redacted)',
    fence(text),
    '',
  ].join('\n');
}

// The files for the report job.
export function reportFiles({ summary, key, change = '' }) {
  return {
    'final-report.txt': safeText(summary.lastText, key, [change]),
    'stats.json': `${JSON.stringify({ steps: summary.steps, cost_usd: summary.costUsd })}\n`,
  };
}

function main() {
  const [eventsFile, reportDir] = process.argv.slice(2);
  if (!eventsFile || !reportDir) {
    logError('usage: SECRET=<key> summarize-agent-run.mjs <events.jsonl> <report-dir>');
    process.exit(2);
  }
  const env = process.env;
  const key = env.SECRET ?? '';
  // No events file: the agent never started. The report job then reports 0 steps.
  const events = existsSync(eventsFile) ? parseEvents(readFileSync(eventsFile, 'utf8')) : [];
  const summary = summarize(events);
  const times = summarizeTimes(events);

  if (env.GITHUB_STEP_SUMMARY) {
    appendFileSync(env.GITHUB_STEP_SUMMARY, renderSummary({ change: env.CHANGE ?? '', model: env.MODEL ?? '', summary, key, times }));
  }
  mkdirSync(reportDir, { recursive: true });
  for (const [name, content] of Object.entries(reportFiles({ summary, key, change: env.CHANGE ?? '' }))) {
    writeFileSync(join(reportDir, name), content);
  }
  if (containsKey(summary.allText, key)) {
    console.log('::warning::the implementer\'s text contains the API key: it is left out of the summary and of the PR comment; rotate the key');
  }
  // Numbers only: nothing the agent wrote reaches the log.
  console.log(`agent run: ${summary.steps} steps, ${summary.tools.reduce((n, [, c]) => n + c, 0)} tool calls, ${summary.errors.length} errors, $${summary.costUsd.toFixed(4)}; ${seconds(times.totalMs)}: model ${seconds(times.modelMs)}, tools ${seconds(times.toolsMs)}; details in the job summary`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  try {
    main();
  } catch (err) {
    logError(`summarizing the agent run failed: ${err.message}`);
    process.exit(1);
  }
}
