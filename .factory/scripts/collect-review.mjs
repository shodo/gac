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
// With ANSWER_CHECK=review (the review passes, not the verifier), also says whether the conclude
// job will be able to read the message, in GITHUB_OUTPUT: readable=true|false, error=<why not>
// (fixed texts of parseReview, never the agent's), session=<the OpenCode session id> and
// retry=true|false, so that the workflow can ask the agent, once, to send its answer again.
// FIRST_REVIEW names the review.json of the first answer, when this one was sent again: an answer
// sent again that reports less than the first is left out (guardRetry), so the pass has no usable
// result and runs again in full in the next round.
//
// Runs in the review job, after the agent. The logs were written by the branch's code and the
// message by the agent: the conclude and finish jobs validate and redact them again.

import { readFileSync, writeFileSync, appendFileSync, mkdirSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { logError } from './lib/log.mjs';
import { containsKey, redact } from './lib/text.mjs';
import { parseEvents, summarize, summarizeTimes, renderSummary } from './summarize-agent-run.mjs';
import { parseReview } from './lib/review.mjs';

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

const SESSION_ID = /^ses_[A-Za-z0-9]{1,64}$/;
const TURNED = '[left out: the answer sent again reports less than the first]';

// Whether the conclude job can read the review's message (the one written to review.json), and
// the session to continue when it cannot: { readable, error, session, retry }. The session id comes
// from the events, and only an id of the expected form is kept. retry only when the message is an
// attempt at the review's JSON: not when the agent ended with something else, such as a question
// or a note that it could not finish; and not when the message was cut at MAX_MESSAGE_CHARS, which
// an answer sent again would be as well, and which leaves guardRetry less to count.
//
// The guard compares answers of the same agent, which reads the branch's code and is untrusted in
// both: an agent steered by that code could approve in its first answer as well. It is there for an
// answer sent again that loses findings by mistake, not to stop such an agent.
export function answerCheck(file, events) {
  const { error } = parseReview(file.message);
  const ids = events.map((e) => e.sessionID).filter((id) => typeof id === 'string' && SESSION_ID.test(id));
  const session = ids.length > 0 ? ids[ids.length - 1] : '';
  const attempt = (/```json/.test(file.message) || /"verdict"\s*:/.test(file.message)) && file.message.length < MAX_MESSAGE_CHARS;
  return { readable: !error, error: error ?? '', session, retry: Boolean(error) && session !== '' && attempt };
}

// The review file of an answer sent again, checked against the first answer's message, which could
// not be parsed: its findings and verdict are counted by their keys. The answer sent again is kept
// only when it reports at least as much: an approval only when the first plainly approved with no
// finding; otherwise at least as many findings, and as many not marked minor, as the first has.
// Anything else is left out: it fails closed, the pass running again in full in the next round.
export function guardRetry(file, firstMessage) {
  const parsed = parseReview(file.message);
  if (parsed.error) return file;
  const first = firstMessage ?? '';
  const count = (pattern) => (first.match(pattern) ?? []).length;
  const findings = count(/["']?problem["']?\s*:/g);
  const minor = count(/["']?severity["']?\s*:\s*["']minor["']/g);
  const blocking = Math.max(0, findings - minor);
  const resentBlocking = parsed.findings.filter((f) => f.severity !== 'minor').length;
  const kept = parsed.verdict === 'approve'
    ? findings === 0 && /"verdict"\s*:\s*"approve"/.test(first) && !/request_changes/i.test(first)
    : parsed.findings.length >= findings && resentBlocking >= blocking;
  return kept ? file : { ...file, message: TURNED };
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
  let file = reviewFile({ summary, checks, key, keep });
  if (env.FIRST_REVIEW && existsSync(env.FIRST_REVIEW)) {
    file = guardRetry(file, String(JSON.parse(readFileSync(env.FIRST_REVIEW, 'utf8')).message ?? ''));
  }
  writeFileSync(join(outDir, 'review.json'), `${JSON.stringify(file)}\n`);
  if (env.ANSWER_CHECK === 'review') {
    const check = answerCheck(file, events);
    if (env.GITHUB_OUTPUT) appendFileSync(env.GITHUB_OUTPUT, `readable=${check.readable}\nerror=${check.error}\nsession=${check.session}\nretry=${check.retry}\n`);
    console.log(check.readable ? 'the review can be read' : `the review cannot be read: ${check.error}`);
  }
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
