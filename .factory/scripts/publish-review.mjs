// Publishes the reviewer's review on the change's pull request, for factory-review.yml.
//
// Usage: node publish-review.mjs, from the root of a fresh checkout of the reviewed commit, with:
//   REVIEW_PASSES the passes that ran, a JSON list chosen by review-passes.mjs
//   REVIEW_DIR  the review artifacts: reviewer-report-<pass>/review.json for each pass that ran,
//               from collect-review.mjs
//   PR          the pull request number
//   COMMIT      the commit the reviewer reviewed (the pull request's head when the run started)
//   BASE        where the branch left main (git merge-base), for the diff
//   MAKE_CHECK_OUTCOME, SERVICE_TEST_OUTCOME  the results GitHub recorded for the two check jobs
//               (success, failure, ...): what counts, not the exit codes in review.json, which
//               come from a file of the review job
//   CHANGE, MODEL, SECRET (the model API key, only to check that no text contains it)
//   WRITE_TOKEN a token with pull-requests: write (the workflow's GITHUB_TOKEN)
//
// Runs in the publish job, which runs no code of the branch. review.json comes from the review
// job, where the agent ran, and holds the checks' logs, written by the branch's code: everything
// in it is untrusted. The agent's message
// is parsed and validated here (parseReview): an unknown category, a path outside the repository
// or a line that is not a number drops the finding. Agent text is redacted again, with the long
// words of this checkout kept, and shown only inside code blocks, where GitHub renders no
// @mention, link or HTML. Nothing the agent wrote is printed to the log.
//
// The review runs as focused passes (PASSES), each its own agent; their findings are merged into
// one review, marked with their pass. For now the review is a dry run: it is always posted as a
// COMMENT review, whatever the verdict, and no label changes. A failed check makes the verdict request_changes whatever the agent says.
// Findings on a line of the diff become comments on that line; the others go in the review body.

import { readFileSync, appendFileSync, existsSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { git, nulList } from './lib/git.mjs';
import { logError } from './lib/log.mjs';
import { containsKey, redact, fence, wrap } from './lib/text.mjs';
import { PASSES, PASS_TITLES, isTestFile, layerOf, knownPasses } from './lib/review-passes.mjs';
import { publicTokens } from './lib/public-tokens.mjs';

export const CATEGORIES = ['spec', 'bug', 'design', 'test-missing', 'test-unclear', 'test-useless', 'scope', 'check'];
// Findings the implementer cannot act on: defects of the specs or the design, which it may not
// change. They are marked for a person.
const FOR_A_PERSON = new Set(['design']);
const VERDICTS = ['approve', 'request_changes'];
export const SEVERITIES = ['blocking', 'minor'];
export const OUTCOMES = ['confirmed', 'reframed', 'rejected', 'duplicate'];
const MAX_FINDINGS = 30;
const MAX_EXAMINED = 500;
const MAX_UNEXAMINED_SHOWN = 30;
const MAX_FIELD_CHARS = 2000;
const MAX_TITLE_CHARS = 120;
const MAX_PATH_CHARS = 300;
const MAX_BODY_CHARS = 60000;
const LEFT_OUT = '[left out: it contained the API key]';
const CHECK_TITLES = { 'make-check': 'make check', 'service-test': 'make service-test' };

// The JSON object of the agent's final message: the last ```json block, or the whole message when
// it is a bare object. { review } or { error }.
export function extractJson(message) {
  const blocks = [...message.matchAll(/```json[^\n]*\n([\s\S]*?)\n\s*```/g)];
  const text = blocks.length > 0 ? blocks[blocks.length - 1][1] : message.trim();
  try {
    const value = JSON.parse(text);
    if (value === null || typeof value !== 'object' || Array.isArray(value)) return { error: 'the final message is not a JSON object' };
    return { review: value };
  } catch {
    return { error: 'the final message holds no valid JSON' };
  }
}

const str = (value) => (typeof value === 'string' ? value.slice(0, MAX_FIELD_CHARS) : '');

// A repository path: relative, no `..`, no backslash or control character.
export function validPath(path) {
  return typeof path === 'string' && path.length > 0 && path.length <= MAX_PATH_CHARS
    && !path.startsWith('/') && !path.split('/').includes('..')
    && !/[\\\u0000-\u001f]/.test(path);
}

// The review, validated: { verdict, summary, examined, findings, dropped } or { error }.
// `examined` keeps only valid paths: the files the agent says it read in full.
export function parseReview(message) {
  const { review, error } = extractJson(message);
  if (error) return { error };
  if (!VERDICTS.includes(review.verdict)) return { error: 'the verdict is neither approve nor request_changes' };
  const raw = Array.isArray(review.findings) ? review.findings : [];
  const findings = [];
  let dropped = 0;
  for (const f of raw.slice(0, MAX_FINDINGS)) {
    if (f === null || typeof f !== 'object' || !CATEGORIES.includes(f.category) || str(f.problem) === '') {
      dropped += 1;
      continue;
    }
    const finding = {
      category: f.category,
      severity: SEVERITIES.includes(f.severity) ? f.severity : 'blocking',
      title: str(f.title).slice(0, MAX_TITLE_CHARS),
      requirement: str(f.requirement),
      problem: str(f.problem),
      fix: str(f.fix),
    };
    if (f.path !== undefined && f.path !== null && f.path !== '') {
      if (!validPath(f.path)) { dropped += 1; continue; }
      finding.path = f.path;
      if (f.line !== undefined && f.line !== null) {
        if (!Number.isInteger(f.line) || f.line < 1) { dropped += 1; continue; }
        finding.line = f.line;
      }
    }
    findings.push(finding);
  }
  dropped += Math.max(0, raw.length - MAX_FINDINGS);
  const examined = Array.isArray(review.examined) ? review.examined.slice(0, MAX_EXAMINED).filter(validPath) : [];
  return { verdict: review.verdict, summary: str(review.summary), examined, findings, dropped };
}

// A path as git writes it in a diff header: as is, or C-quoted ("b/a\tb.go") when it holds a
// quote, a backslash or a control character, or bytes outside ASCII without core.quotePath=false.
export function unquotePath(text) {
  if (!text.startsWith('"') || !text.endsWith('"')) return text;
  const escapes = { n: '\n', t: '\t', '"': '"', '\\': '\\', a: '\u0007', b: '\b', f: '\f', r: '\r', v: '\v' };
  const bytes = [];
  const body = text.slice(1, -1);
  for (let i = 0; i < body.length; i += 1) {
    if (body[i] !== '\\') {
      bytes.push(...Buffer.from(body[i], 'utf8'));
    } else if (/[0-7]{3}/.test(body.slice(i + 1, i + 4))) {
      bytes.push(parseInt(body.slice(i + 1, i + 4), 8));
      i += 3;
    } else {
      bytes.push(...Buffer.from(escapes[body[i + 1]] ?? body[i + 1] ?? '', 'utf8'));
      i += 1;
    }
  }
  return Buffer.from(bytes).toString('utf8');
}

// The lines a review comment can be put on: the new side of the diff (added and context lines),
// per file. A comment on any other line is refused by GitHub.
export function commentableLines(diff) {
  const lines = new Map();
  let file = null;
  let next = 0;
  for (const line of diff.split('\n')) {
    if (line.startsWith('+++ ')) {
      const path = unquotePath(line.slice(4));
      file = path.startsWith('b/') ? path.slice(2) : null;
      if (file !== null && !lines.has(file)) lines.set(file, new Set());
      continue;
    }
    if (line.startsWith('--- ') || line.startsWith('diff --git ')) continue;
    const hunk = /^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
    if (hunk) { next = Number(hunk[1]); continue; }
    if (file === null || next === 0) continue;
    if (line.startsWith('+') || line.startsWith(' ')) {
      lines.get(file).add(next);
      next += 1;
    }
  }
  return lines;
}

// The files the reviewer has to read in full: every file the change adds or modifies (from
// `git diff --name-only`, binary files included, deleted files left out), except the change's own
// OpenSpec files, which it reads to compare specs and design. Sorted, for a stable review.
export function filesToRead(changedFiles) {
  return changedFiles.filter((path) => !path.startsWith('openspec/')).sort();
}

// The files to read that the reviewer did not list as examined.
export function unexamined(changedFiles, examined) {
  const read = new Set(examined);
  return filesToRead(changedFiles).filter((path) => !read.has(path));
}

// The checks that did not pass: a non-zero exit code, or no exit code (it did not run).
export function failedChecks(checks) {
  return (Array.isArray(checks) ? checks : [])
    .filter((c) => c && Object.hasOwn(CHECK_TITLES, c.name) && c.exit !== 0)
    .map((c) => ({ name: c.name, exit: Number.isInteger(c.exit) ? c.exit : null, log: typeof c.log === 'string' ? c.log : '' }));
}

// The checks with their exit code set from the result GitHub recorded for their job: success is 0; any other
// outcome is the exit code of the file when it is not 0, else 1; a check with no outcome did not
// run. The logs stay those of review.json.
export function applyOutcomes(checks, outcomes) {
  const byName = new Map((Array.isArray(checks) ? checks : []).filter((c) => c && typeof c.name === 'string').map((c) => [c.name, c]));
  return Object.keys(CHECK_TITLES).map((name) => {
    const check = byName.get(name) ?? {};
    const outcome = outcomes[name];
    const log = typeof check.log === 'string' ? check.log : '';
    if (outcome === 'success') return { name, exit: 0, log };
    if (!outcome || outcome === 'skipped' || outcome === 'cancelled') return { name, exit: null, log };
    return { name, exit: Number.isInteger(check.exit) && check.exit !== 0 ? check.exit : 1, log };
  });
}

export { PASSES, isTestFile };

// The files a pass must read in full: the production files of its layer for a layer pass, the test
// files for the tests pass. null for the passes that read what they need (specs, concurrency).
export function filesForPass(pass, changedFiles) {
  const files = filesToRead(changedFiles);
  if (pass === 'tests') return files.filter(isTestFile);
  if (['spec', 'concurrency'].includes(pass)) return null;
  return files.filter((path) => layerOf(path) === pass);
}

// The findings of every usable pass, each marked with its pass, without the duplicates two passes
// report at the same place in the same category (the first pass in PASSES keeps it).
export function mergeFindings(parsedByPass) {
  const seen = new Set();
  const merged = [];
  for (const pass of knownPasses(Object.keys(parsedByPass))) {
    const parsed = parsedByPass[pass];
    if (!parsed || parsed.error) continue;
    for (const finding of parsed.findings) {
      const key = finding.path && finding.line ? `${finding.path}:${finding.line}:${finding.category}` : null;
      if (key && seen.has(key)) continue;
      if (key) seen.add(key);
      merged.push({ ...finding, pass });
    }
  }
  return merged;
}

// Each pass's review.json parsed: { <pass>: parsed } for the passes that ran (`passes`), a missing
// one as a pass without result.
export function parsePasses(reviews, passes) {
  const parsedByPass = {};
  for (const pass of knownPasses(passes)) {
    const review = reviews[pass];
    parsedByPass[pass] = review ? parseReview(typeof review.message === 'string' ? review.message : '') : { error: 'the pass left no result' };
  }
  return parsedByPass;
}

// The verification agent's verdicts, validated against the merged findings it was given (ids 1 to
// `count`, in mergeFindings order): { verdicts: Map<id, verdict> } or { error }. A verdict with an
// unknown id or outcome is dropped, and so is a rejection without evidence and a duplicate that
// does not name a smaller id: the finding then stays as the pass reported it, not verified. A
// reframed finding without a new problem is kept as confirmed.
export function parseVerdicts(message, count) {
  const { review, error } = extractJson(message);
  if (error) return { error };
  if (!Array.isArray(review.verdicts)) return { error: 'the final message has no verdicts list' };
  const verdicts = new Map();
  for (const v of review.verdicts.slice(0, MAX_FINDINGS * 4)) {
    if (v === null || typeof v !== 'object' || !Number.isInteger(v.id) || v.id < 1 || v.id > count) continue;
    if (!OUTCOMES.includes(v.outcome) || verdicts.has(v.id)) continue;
    if (v.outcome === 'rejected' && str(v.evidence) === '') continue;
    if (v.outcome === 'duplicate' && !(Number.isInteger(v.duplicate_of) && v.duplicate_of >= 1 && v.duplicate_of < v.id)) continue;
    const outcome = v.outcome === 'reframed' && str(v.problem) === '' ? 'confirmed' : v.outcome;
    verdicts.set(v.id, {
      outcome,
      severity: SEVERITIES.includes(v.severity) ? v.severity : null,
      reason: str(v.reason),
      evidence: str(v.evidence),
      title: str(v.title).slice(0, MAX_TITLE_CHARS),
      problem: str(v.problem),
      fix: str(v.fix),
      duplicateOf: outcome === 'duplicate' ? v.duplicate_of : null,
    });
  }
  return { verdicts };
}

// The findings after verification: { kept, rejected, duplicates }. A rejected finding leaves the
// list with the reason and evidence; a duplicate leaves it, and the finding it repeats records its
// pass (alsoBy), when that finding is still in the list (otherwise the duplicate mark is ignored);
// a reframed one takes the new problem, fix and severity; a confirmed one may get a severity.
export function applyVerdicts(findings, verdicts) {
  const kept = [];
  const rejected = [];
  let duplicates = 0;
  const keptById = new Map();
  findings.forEach((finding, index) => {
    const id = index + 1;
    const v = verdicts?.get(id);
    if (!v) { const same = { ...finding, alsoBy: [] }; kept.push(same); keptById.set(id, same); return; }
    if (v.outcome === 'rejected') { rejected.push({ ...finding, reason: v.reason, evidence: v.evidence }); return; }
    if (v.outcome === 'duplicate') {
      const original = keptById.get(v.duplicateOf);
      if (original) {
        if (finding.pass && finding.pass !== original.pass && !original.alsoBy.includes(finding.pass)) original.alsoBy.push(finding.pass);
        duplicates += 1;
      } else {
        const same = { ...finding, alsoBy: [] };
        kept.push(same);
        keptById.set(id, same);
      }
      return;
    }
    const updated = { ...finding, verified: v.outcome, reason: v.reason, alsoBy: [] };
    if (v.severity) updated.severity = v.severity;
    if (v.outcome === 'reframed') {
      updated.problem = v.problem;
      if (v.fix) updated.fix = v.fix;
      if (v.title) updated.title = v.title;
    }
    kept.push(updated);
    keptById.set(id, updated);
  });
  return { kept, rejected, duplicates };
}

// The verdict that counts: a failed check always asks for changes, and so does any blocking finding
// left after verification. So does a pass that left out malformed findings, or asked for changes
// without a finding to say why: nothing was verified there, so verification cannot clear it.
// Approve when every pass gave a usable review and only minor findings, or none, are left; null
// when some pass gave none and nothing else asks for changes (incomplete).
export function decideVerdict(parsedList, failed, kept = parsedList.flatMap((p) => p.findings ?? [])) {
  if (failed.length > 0) return 'request_changes';
  if (kept.some((f) => f.severity !== 'minor')) return 'request_changes';
  const usable = parsedList.filter((p) => !p.error);
  if (usable.some((p) => p.dropped > 0 || (p.verdict === 'request_changes' && p.findings.length === 0))) return 'request_changes';
  return usable.length === parsedList.length && usable.length > 0 ? 'approve' : null;
}

// One finding as markdown. Agent text only inside the code block.
export function renderFinding(finding, safe, withPlace) {
  const lines = [];
  if (withPlace && finding.path) lines.push(`Where: ${finding.path}${finding.line ? `:${finding.line}` : ''}`);
  if (finding.requirement) lines.push(`Requirement: ${finding.requirement}`);
  lines.push(`Problem: ${finding.problem}`);
  if (finding.fix) lines.push(`Fix: ${finding.fix}`);
  if (finding.verified === 'reframed' && finding.reason) lines.push(`Reframed by verification: ${finding.reason}`);
  const passes = finding.pass ? [finding.pass, ...(finding.alsoBy ?? [])].map((p) => PASS_TITLES[p]) : [];
  const pass = passes.length > 0 ? ` · ${passes.join(', ')} pass${passes.length > 1 ? 'es' : ''}` : '';
  const number = Number.isInteger(finding.number) ? `#${finding.number} · ` : '';
  const severity = finding.severity === 'minor' ? 'minor' : '**blocking**';
  const verified = finding.verified ? ` · ${finding.verified}` : '';
  return `${number}${severity} · for ${forWhom(finding)} · **${finding.category}**${pass}${verified}\n\n${fence(wrap(safe(lines.join('\n'))))}`;
}

const VERDICT_TITLES = { approve: 'APPROVE', request_changes: 'REQUEST CHANGES' };

// Who acts on a finding: a person for the specs and the design, the implementer for the rest.
export function forWhom(finding) {
  return FOR_A_PERSON.has(finding.category) ? 'you (specs or design)' : 'the implementer';
}

// The order of the findings table and of the comments: blocking first, and within each, the
// findings for a person first; otherwise the merge order.
export function sortFindings(findings) {
  const rank = (f) => (f.severity === 'minor' ? 2 : 0) + (FOR_A_PERSON.has(f.category) ? 0 : 1);
  return findings.map((f, i) => ({ f, i })).sort((a, b) => rank(a.f) - rank(b.f) || a.i - b.i).map(({ f }, i) => ({ ...f, number: i + 1 }));
}

// Agent text in a table cell: one line, inside a code span (no markdown, links or mentions), with
// the table's pipe escaped.
function cell(text) {
  const line = text.replace(/[`\s]+/g, ' ').replace(/\|/g, '\\|').trim();
  return line === '' ? '' : `\`${line}\``;
}

// Every finding in one table, in the order of sortFindings, whether or not it has a line comment:
// the details stay in the comment (or below, for a finding not on a diff line).
function findingsTable(findings, safe) {
  if (findings.length === 0) return [];
  const rows = findings.map((f) => {
    const where = f.path ? cell(`${f.path}${f.line ? `:${f.line}` : ''}`) : '';
    const title = f.title || (f.problem.length > MAX_TITLE_CHARS ? `${f.problem.slice(0, MAX_TITLE_CHARS - 1)}…` : f.problem);
    const severity = f.severity === 'minor' ? 'minor' : '**blocking**';
    const who = FOR_A_PERSON.has(f.category) ? '**you**' : 'implementer';
    return `| ${f.number} | ${severity} | ${who} | ${f.category} | ${where} | ${cell(safe(title))} |`;
  });
  return ['| # | Severity | For | Category | Where | Problem |', '|---|---|---|---|---|---|', ...rows, ''];
}

// The one-line reason for the verdict, shown under the title.
export function verdictReason({ verdict, failed, findings, parsedList }) {
  const minor = findings.filter((f) => f.severity === 'minor').length;
  const minorText = minor > 0 ? ` ${minor} minor finding(s) do not block.` : '';
  const reasons = [];
  if (failed.length > 0) reasons.push(`${failed.map((c) => `\`${CHECK_TITLES[c.name]}\``).join(' and ')} failed`);
  const blocking = findings.filter((f) => f.severity !== 'minor');
  if (blocking.length > 0) {
    const person = blocking.filter((f) => FOR_A_PERSON.has(f.category)).length;
    reasons.push(`${blocking.length} blocking finding(s) (${person} for you, ${blocking.length - person} for the implementer)`);
  }
  const unexplained = parsedList.filter((p) => !p.error && (p.dropped > 0 || (p.verdict === 'request_changes' && p.findings.length === 0))).length;
  if (unexplained > 0) reasons.push(`${unexplained} pass(es) asked for changes with findings that could not be read`);
  if (verdict === 'request_changes') return `**Why:** ${reasons.join('; ') || 'changes requested'}.${minorText}`;
  if (verdict === 'approve') return `**Why:** no blocking findings.${minorText}`;
  const missing = parsedList.filter((p) => p.error).length;
  return `**Why:** ${missing} pass(es) left no usable result, and nothing else asks for changes.${minorText}`;
}

// A rejected finding, for the collapsed section of the review: what the pass said and why the
// verification rejected it. Agent text only inside the code block.
function renderRejected(finding, safe) {
  const lines = [];
  if (finding.path) lines.push(`Where: ${finding.path}${finding.line ? `:${finding.line}` : ''}`);
  lines.push(`Problem: ${finding.problem}`, `Rejected because: ${finding.reason || '(no reason given)'}`);
  if (finding.evidence) lines.push(`Evidence: ${finding.evidence}`);
  return `**${finding.category}** · ${PASS_TITLES[finding.pass]} pass\n\n${fence(wrap(safe(lines.join('\n'))))}`;
}
const money = (value) => (typeof value === 'number' && Number.isFinite(value) ? value : null);

// The review to post, from the review.json of each pass (`reviews`, by pass name; a pass with no
// file is missing): { body, comments, verdict }.
export function buildReview({ reviews, passes, verification, outcomes, commentable, changedFiles = [...commentable.keys()], key = '', keep = new Set(), change, model, runUrl }) {
  const safe = (text) => (containsKey(text, key) ? LEFT_OUT : redact(text, keep));
  // The passes that ran; with none given, a review that can never approve.
  const ran = knownPasses(passes);
  const parsedByPass = parsePasses(reviews, ran);
  // Every pass carries the same check logs: for each check, the first pass that has a log for it.
  const logs = [];
  for (const name of Object.keys(CHECK_TITLES)) {
    const found = ran.map((pass) => reviews[pass]?.checks)
      .filter(Array.isArray)
      .map((checks) => checks.find((c) => c && c.name === name && typeof c.log === 'string' && c.log !== ''))
      .find(Boolean);
    if (found) logs.push(found);
  }
  const checks = applyOutcomes(logs, outcomes);
  const failed = failedChecks(checks);
  const merged = mergeFindings(parsedByPass);
  // The verification pass, when it ran: its verdicts refer to the merged findings by position.
  const checked = verification ? parseVerdicts(typeof verification.message === 'string' ? verification.message : '', merged.length) : null;
  const { kept, rejected, duplicates } = applyVerdicts(merged, checked?.verdicts);
  const findings = sortFindings(kept);
  const verdict = decideVerdict(ran.map((pass) => parsedByPass[pass]), failed, findings);

  const comments = [];
  const elsewhere = [];
  for (const finding of findings) {
    if (finding.path && finding.line && commentable.get(finding.path)?.has(finding.line)) {
      comments.push({ path: finding.path, line: finding.line, side: 'RIGHT', body: renderFinding(finding, safe, false) });
    } else {
      elsewhere.push(renderFinding(finding, safe, true));
    }
  }

  let totalSteps = 0;
  let totalCost = 0;
  const passRows = [];
  const missingByPass = {};
  for (const pass of ran) {
    const review = reviews[pass] ?? {};
    const parsed = parsedByPass[pass];
    const steps = Number.isInteger(review.steps) ? review.steps : null;
    const cost = money(review.cost_usd);
    totalSteps += steps ?? 0;
    totalCost += cost ?? 0;
    const toRead = filesForPass(pass, changedFiles);
    let coverage = '-';
    if (toRead && !parsed.error) {
      const read = new Set(parsed.examined);
      missingByPass[pass] = toRead.filter((path) => !read.has(path));
      coverage = `${toRead.length - missingByPass[pass].length} of ${toRead.length}`;
    }
    const found = parsed.error ? 'no result' : String(parsed.findings.length);
    passRows.push(`| ${PASS_TITLES[pass]} | ${steps ?? '-'} | ${cost === null ? '-' : `$${cost.toFixed(4)}`} | ${found} | ${coverage} |`);
  }

  const checkLines = checks.map((c) => `- \`${CHECK_TITLES[c.name]}\`: ${c.exit === 0 ? 'passed' : Number.isInteger(c.exit) ? `failed (exit ${c.exit})` : 'did not run'}`);
  const parts = [
    `### Factory review \`${change}\`: ${verdict ? VERDICT_TITLES[verdict] : 'INCOMPLETE'}`,
    '',
    verdictReason({ verdict, failed, findings, parsedList: ran.map((pass) => parsedByPass[pass]) }),
    '',
    ...findingsTable(findings, safe),
    'Dry run: posted as a comment, no label changes.',
    '',
    `Run [${runUrl.split('/').pop()}](${runUrl}), model \`${String(model).replace(/[`\r\n|]/g, '')}\`, ${findings.length} finding(s) (${comments.length} on diff lines).`,
    '',
    ...checkLines,
    '',
    '| Pass | Agent steps | Cost | Findings | Files read in full |',
    '|---|---|---|---|---|',
    ...passRows,
    ...(verification ? [`| verification | ${Number.isInteger(verification.steps) ? verification.steps : '-'} | ${money(verification.cost_usd) === null ? '-' : `$${money(verification.cost_usd).toFixed(4)}`} | ${checked.error ? 'no result' : `${rejected.length} rejected`} | |`] : []),
    `| **total** | ${totalSteps + (Number.isInteger(verification?.steps) ? verification.steps : 0)} | $${(totalCost + (money(verification?.cost_usd) ?? 0)).toFixed(4)} | ${findings.length} | |`,
    '',
    verification
      ? (checked.error ? `Verification gave no usable result (${checked.error}): the findings below are not verified.` : `Verification: ${findings.filter((f) => f.verified === 'confirmed').length} confirmed, ${findings.filter((f) => f.verified === 'reframed').length} reframed, ${rejected.length} rejected, ${duplicates} merged as duplicates, ${findings.filter((f) => !f.verified).length} without a verdict. ${findings.filter((f) => f.severity === 'minor').length} of the findings left are minor.`)
      : 'Not verified.',
    '',
  ];
  for (const pass of ran) {
    const parsed = parsedByPass[pass];
    parts.push(`**${PASS_TITLES[pass]}**`, '');
    if (parsed.error) {
      parts.push(`No usable result: ${parsed.error}. See the run's job summary.`, '');
      continue;
    }
    parts.push(fence(wrap(safe(parsed.summary || '(no summary)'))), '');
    if (parsed.dropped > 0) parts.push(`${parsed.dropped} malformed finding(s) left out.`, '');
    const missing = missingByPass[pass] ?? [];
    if (missing.length > 0) {
      // Paths of the diff, from git: inside a code block all the same, like any text in this review.
      const shown = missing.slice(0, MAX_UNEXAMINED_SHOWN).join('\n');
      const more = missing.length > MAX_UNEXAMINED_SHOWN ? `\n... and ${missing.length - MAX_UNEXAMINED_SHOWN} more` : '';
      parts.push('Files of the diff this pass did not read in full:', '', fence(`${shown}${more}`), '');
    }
  }
  for (const check of failed) {
    parts.push(`**\`${CHECK_TITLES[check.name]}\` failed**: the end of its log`, '', fence(safe(check.log || '(no output)')), '');
  }
  if (elsewhere.length > 0) parts.push('**Findings not on a line of the diff**', '', ...elsewhere.flatMap((f) => [f, '']));
  if (rejected.length > 0) {
    parts.push('<details><summary>Findings rejected by verification</summary>', '', ...rejected.flatMap((f) => [renderRejected(f, safe), '']), '</details>', '');
  }
  let body = parts.join('\n');
  if (body.length > MAX_BODY_CHARS) body = `${body.slice(0, MAX_BODY_CHARS)}\n\n[... cut ...]`;
  return { body, comments, verdict };
}

// The comments folded into the body, for when GitHub refuses one of them.
export function foldComments(body, comments) {
  if (comments.length === 0) return body;
  const folded = comments.map((c) => `\`${c.path}:${c.line}\`\n\n${c.body}`);
  return `${body}\n**Findings on lines of the diff**\n\n${folded.join('\n\n')}\n`;
}

// --- I/O ----------------------------------------------------------------------------------------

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
  if (!res.ok) throw new Error(`GitHub API ${init.method ?? 'GET'} ${path}: HTTP ${res.status}`);
  return res.json();
}

async function main() {
  const env = process.env;
  // One directory per pass, named after its artifact (reviewer-report-<pass>). The workflow posts
  // only when every pass succeeded; a missing or unreadable file still counts as a pass without
  // result, so that the review can never read as an approval.
  // The passes the setup job chose (REVIEW_PASSES, a JSON list); only known names are kept.
  let passes = [];
  try {
    passes = knownPasses(JSON.parse(env.REVIEW_PASSES ?? '[]'));
  } catch {
    passes = [];
  }
  const reviews = {};
  for (const pass of passes) {
    const file = `${env.REVIEW_DIR}/reviewer-report-${pass}/review.json`;
    try {
      const review = existsSync(file) ? JSON.parse(readFileSync(file, 'utf8')) : null;
      if (review !== null && typeof review === 'object' && !Array.isArray(review)) reviews[pass] = review;
    } catch {
      // unreadable: a pass without result
    }
  }
  // The verification pass (verifier-report/review.json); the workflow posts only when it succeeded.
  let verification;
  try {
    const file = `${env.REVIEW_DIR}/verifier-report/review.json`;
    const value = existsSync(file) ? JSON.parse(readFileSync(file, 'utf8')) : null;
    if (value !== null && typeof value === 'object' && !Array.isArray(value)) verification = value;
  } catch {
    verification = undefined;
  }
  const diff = git(['-c', 'core.quotePath=false', 'diff', '--no-color', '--no-ext-diff', env.BASE, env.COMMIT]);
  // NUL-separated, so that no name is quoted or split; added and modified files, renames as
  // their new name, deletions left out.
  const changedFiles = nulList(git(['diff', '--name-only', '--no-renames', '--diff-filter=d', '-z', env.BASE, env.COMMIT]));
  const { body, comments, verdict } = buildReview({
    reviews,
    passes,
    verification: verification ?? { message: '' },
    outcomes: { 'make-check': env.MAKE_CHECK_OUTCOME, 'service-test': env.SERVICE_TEST_OUTCOME },
    commentable: commentableLines(diff),
    changedFiles,
    key: env.SECRET ?? '',
    keep: new Set([env.CHANGE, ...publicTokens()]),
    change: env.CHANGE,
    model: env.MODEL ?? '',
    runUrl: `${env.GITHUB_SERVER_URL}/${env.GITHUB_REPOSITORY}/actions/runs/${env.GITHUB_RUN_ID}`,
  });
  if (env.GITHUB_STEP_SUMMARY) appendFileSync(env.GITHUB_STEP_SUMMARY, foldComments(body, comments));

  const path = `/repos/${env.GITHUB_REPOSITORY}/pulls/${env.PR}/reviews`;
  const post = (payload) => github(path, env.WRITE_TOKEN, { method: 'POST', body: JSON.stringify({ commit_id: env.COMMIT, event: 'COMMENT', ...payload }) });
  try {
    await post({ body, comments });
  } catch (err) {
    if (comments.length === 0) throw err;
    console.log(`::warning::posting the line comments failed (${err.message}): posting them in the review body`);
    await post({ body: foldComments(body, comments) });
  }
  console.log(`posted the review on pull request #${env.PR}: verdict ${verdict ?? 'none'}, ${comments.length} line comment(s)`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main().catch((err) => {
    logError(`publishing the review failed: ${err.message}`);
    process.exit(1);
  });
}
