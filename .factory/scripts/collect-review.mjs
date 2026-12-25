// Collects the reviewer's run for the conclude job of factory-round.yml.
//
// Usage: SECRET=<key> CHANGE=<name> MODEL=<id> \
//          node collect-review.mjs <events.jsonl> <checks-dir> <keep-file> <out-dir>
//
//   <events.jsonl>  OpenCode's JSON events of the reviewer run
//   <checks-dir>    make-check.{exit,log} and service-test.{exit,log}: the logs of the check jobs
//                   and their results as exit codes
//   <keep-file>     the long words of the branch's tracked files, one per line: redact() leaves
//                   them in the text
//   <out-dir>       gets review.json, uploaded for the verify and conclude jobs
//
// Writes the job summary (tools, tokens, cost, time) like the implementer's, and review.json:
// the reviewer's final message, the step count, the cost and the checks' exit codes and log tails.
// The final message is not parsed here: the conclude job, which runs no code of the branch, parses
// and validates it. Like the implementer's report, every text that reaches review.json is
// redacted, and the agent's message is left out whole when it contains the key: the artifact of a
// public repository can be downloaded by any signed-in user.
//
// Runs in the review job, after the agent. The logs were written by the branch's code and the
// message by the agent: the conclude and finish jobs validate and redact them again.

import { readFileSync, writeFileSync, appendFileSync, mkdirSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { logError } from './lib/log.mjs';
import { containsKey, redact } from './lib/text.mjs';
import { parseEvents, summarize, summarizeTimes, renderSummary } from './summarize-agent-run.mjs';

export const CHECKS = ['make-check', 'service-test'];
const LOG_TAIL_LINES = 80;
const LOG_TAIL_CHARS = 8000;
const MAX_MESSAGE_CHARS = 60000;
const LEFT_OUT = '[left out: it contained the API key]';

// The last lines of a check's log.
export function tail(text, maxLines = LOG_TAIL_LINES, maxChars = LOG_TAIL_CHARS) {
  const lines = text.split('\n');
  const last = lines.slice(-maxLines).join('\n');
  return last.length > maxChars ? last.slice(-maxChars) : last;
}

// A check's result: its exit code (null when it did not run) and the tail of its log.
export function checkResult(dir, name) {
  const exitFile = join(dir, `${name}.exit`);
  const logFile = join(dir, `${name}.log`);
  const exitText = existsSync(exitFile) ? readFileSync(exitFile, 'utf8').trim() : '';
  const exit = /^\d+$/.test(exitText) ? Number(exitText) : null;
  const log = existsSync(logFile) ? tail(readFileSync(logFile, 'utf8')) : '';
  return { name, exit, log };
}

// review.json's content. `keep` is the set of public long words.
export function reviewFile({ summary, checks, key, keep }) {
  const safe = (text) => (containsKey(text, key) ? LEFT_OUT : redact(text, keep));
  return {
    steps: summary.steps,
    cost_usd: summary.costUsd,
    message: safe(summary.lastText).slice(0, MAX_MESSAGE_CHARS),
    checks: checks.map((c) => ({ name: c.name, exit: c.exit, log: safe(c.log) })),
  };
}

function main() {
  const [eventsFile, checksDir, keepFile, outDir] = process.argv.slice(2);
  if (!eventsFile || !checksDir || !keepFile || !outDir) {
    logError('usage: collect-review.mjs <events.jsonl> <checks-dir> <keep-file> <out-dir>');
    process.exit(2);
  }
  const env = process.env;
  const key = env.SECRET ?? '';
  const change = env.CHANGE ?? '';
  const keep = new Set([change, ...(existsSync(keepFile) ? readFileSync(keepFile, 'utf8').split('\n') : [])]);
  const events = existsSync(eventsFile) ? parseEvents(readFileSync(eventsFile, 'utf8')) : [];
  const summary = summarize(events);
  const times = summarizeTimes(events);
  const checks = CHECKS.map((name) => checkResult(checksDir, name));

  if (env.GITHUB_STEP_SUMMARY) {
    appendFileSync(env.GITHUB_STEP_SUMMARY, renderSummary({ change, model: env.MODEL ?? '', summary, key, times, role: env.PASS ? `Reviewer, ${env.PASS} pass` : 'Reviewer' }));
  }
  mkdirSync(outDir, { recursive: true });
  writeFileSync(join(outDir, 'review.json'), `${JSON.stringify(reviewFile({ summary, checks, key, keep }))}\n`);
  if (containsKey(summary.allText, key)) {
    console.log('::warning::the reviewer\'s text contains the API key: it is left out of the review; rotate the key');
  }
  // Numbers only: nothing the agent or the branch's tests wrote reaches the log.
  const exits = checks.map((c) => `${c.name} ${c.exit ?? 'not run'}`).join(', ');
  console.log(`reviewer run: ${summary.steps} steps, $${summary.costUsd.toFixed(4)}; checks: ${exits}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  try {
    main();
  } catch (err) {
    logError(`collecting the review failed: ${err.message}`);
    process.exit(1);
  }
}
