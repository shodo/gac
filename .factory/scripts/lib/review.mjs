// The review of one change, as data: the passes' messages parsed and validated, their findings
// merged and verified, the verdict, and the pieces of markdown the final review is made of. For
// conclude-round.mjs (the outcome of one round), finish-run.mjs (the review posted at the end of a
// run) and prepare-verification.mjs (the findings the verifier checks).
//
// Everything here comes from the agents or from the checks' logs, which the branch's code wrote:
// it is untrusted. The agent's message is parsed and validated (parseReview): an unknown category,
// a path outside the repository or a line that is not a number drops the finding. Agent text is
// shown only inside code blocks or code spans, redacted, where GitHub renders no @mention, link or
// HTML.
//
// The review runs as focused passes (PASSES), each its own agent; their findings are merged into
// one list, each marked with its pass, then checked by the verifier. A failed check makes the
// verdict request_changes whatever the agents say.

import { containsKey, redact, fence, wrap } from './text.mjs';
import { PASSES, PASS_TITLES, isTestFile, layerOf, knownPasses } from './review-passes.mjs';

export const CATEGORIES = ['spec', 'bug', 'design', 'test-missing', 'test-unclear', 'test-useless', 'scope', 'check'];
// Findings the implementer cannot act on: defects of the specs or the design, which it may not
// change. They are marked for a person.
const FOR_A_PERSON = new Set(['design']);

// Whether a person, not the implementer, acts on a finding.
export function isForAPerson(finding) {
  return FOR_A_PERSON.has(finding.category);
}
const VERDICTS = ['approve', 'request_changes'];
export const SEVERITIES = ['blocking', 'minor'];
export const OUTCOMES = ['confirmed', 'reframed', 'rejected', 'duplicate'];
const MAX_FINDINGS = 30;
const MAX_EXAMINED = 500;
const MAX_FIELD_CHARS = 2000;
const MAX_TITLE_CHARS = 120;
const MAX_PATH_CHARS = 300;
const MAX_BODY_CHARS = 60000;
const LEFT_OUT = '[left out: it contained the API key]';
export { CHECK_TITLES, FOR_A_PERSON };
const CHECK_TITLES = Object.freeze({ 'make-check': 'make check', 'service-test': 'make service-test' });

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
// files for the tests pass. null for the passes that read what they need (specs, concurrency,
// fixes).
export function filesForPass(pass, changedFiles) {
  const files = filesToRead(changedFiles);
  if (pass === 'tests') return files.filter(isTestFile);
  if (['spec', 'concurrency', 'fixes'].includes(pass)) return null;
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
// pass (alsoBy), when that finding is still in the list. A duplicate of a rejected finding is
// rejected with it, for the same reason: the same problem, reported by another pass, must not come
// back unverified. A duplicate of a finding that is neither (an unknown id) stays, as it was; a
// reframed one takes the new problem, fix and severity; a confirmed one may get a severity.
export function applyVerdicts(findings, verdicts) {
  const kept = [];
  const rejected = [];
  let duplicates = 0;
  const keptById = new Map();
  const rejectedById = new Map();
  findings.forEach((finding, index) => {
    const id = index + 1;
    const v = verdicts?.get(id);
    if (!v) { const same = { ...finding, alsoBy: [] }; kept.push(same); keptById.set(id, same); return; }
    if (v.outcome === 'rejected') {
      rejected.push({ ...finding, reason: v.reason, evidence: v.evidence });
      rejectedById.set(id, v);
      return;
    }
    if (v.outcome === 'duplicate') {
      const original = keptById.get(v.duplicateOf);
      const refused = rejectedById.get(v.duplicateOf);
      if (refused) {
        rejected.push({ ...finding, reason: refused.reason, evidence: refused.evidence });
        rejectedById.set(id, refused);
      } else if (original) {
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
export function findingsTable(findings, safe) {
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

// A rejected finding, for the collapsed section of the review: what the pass said and why the
// verification rejected it. Agent text only inside the code block.
export function renderRejected(finding, safe) {
  const lines = [];
  if (finding.path) lines.push(`Where: ${finding.path}${finding.line ? `:${finding.line}` : ''}`);
  lines.push(`Problem: ${finding.problem}`, `Rejected because: ${finding.reason || '(no reason given)'}`);
  if (finding.evidence) lines.push(`Evidence: ${finding.evidence}`);
  return `**${finding.category}** · ${PASS_TITLES[finding.pass]} pass\n\n${fence(wrap(safe(lines.join('\n'))))}`;
}

const money = (value) => (typeof value === 'number' && Number.isFinite(value) ? value : 0);
const count = (value) => (Number.isInteger(value) && value >= 0 ? value : 0);

// Agent text made safe to show: left out when it holds the key, otherwise redacted, with the
// public words of the repository (`keep`) left alone.
export function safeText(key, keep) {
  return (text) => (containsKey(text, key) ? LEFT_OUT : redact(text, keep));
}

// A review body within GitHub's limit.
export function limitBody(body) {
  return body.length > MAX_BODY_CHARS ? `${body.slice(0, MAX_BODY_CHARS)}\n\n[... cut ...]` : body;
}

// The outcome of one round's review, from the review.json of each pass (`reviews`, by pass name; a
// pass with no file is missing), the verifier's (`verification`) and the results GitHub recorded
// for the check jobs (`outcomes`):
//   verdict      approve, request_changes, or null when some pass gave no usable result
//   findings     the findings left after verification, in merge order
//   rejected     the findings the verifier rejected, with its reason and evidence
//   duplicates   how many findings were merged into another
//   failed       the checks that did not pass, with the end of their log
//   unexplained  the passes that asked for changes with findings that could not be read
//   missing      the passes that gave no usable result
//   incomplete   the passes counted in missing or unexplained, each with why: { pass, reason }
//   passes       per pass: steps, cost, number of findings, files of its own it did not read
//   verification steps, cost and the error when its message could not be read
// Why a parsed pass cannot be relied on, or null when it can: no usable result, or a request for
// changes whose findings could not all be read. Fixed texts only, never the agent's.
export function incompleteReason(parsed) {
  if (parsed.error) return parsed.error;
  if (parsed.dropped > 0) return `${parsed.dropped} of its findings could not be read`;
  if (parsed.verdict === 'request_changes' && parsed.findings.length === 0) return 'it asked for changes without findings';
  return null;
}

export function concludeReview({ reviews, passes, verification, outcomes, changedFiles = [] }) {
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
  // The verifier's verdicts refer to the merged findings by position.
  const checked = verification ? parseVerdicts(typeof verification.message === 'string' ? verification.message : '', merged.length) : null;
  const { kept, rejected, duplicates } = applyVerdicts(merged, checked?.verdicts);
  const parsedList = ran.map((pass) => parsedByPass[pass]);
  const verdict = decideVerdict(parsedList, failed, kept);
  const passRows = ran.map((pass) => {
    const parsed = parsedByPass[pass];
    const toRead = filesForPass(pass, changedFiles);
    return {
      pass,
      steps: count(reviews[pass]?.steps),
      cost: money(reviews[pass]?.cost_usd),
      findings: parsed.error ? null : parsed.findings.length,
      error: parsed.error ?? null,
      summary: parsed.error ? '' : parsed.summary,
      unread: toRead && !parsed.error ? unexamined(toRead, parsed.examined) : [],
    };
  });
  return {
    verdict,
    checks,
    findings: kept,
    rejected,
    duplicates,
    failed,
    unexplained: parsedList.filter((p) => !p.error && (p.dropped > 0 || (p.verdict === 'request_changes' && p.findings.length === 0))).length,
    missing: parsedList.filter((p) => p.error).length,
    incomplete: ran.map((pass) => ({ pass, reason: incompleteReason(parsedByPass[pass]) })).filter((p) => p.reason !== null),
    passes: passRows,
    verification: verification
      ? { steps: count(verification.steps), cost: money(verification.cost_usd), error: checked?.error ?? null }
      : null,
  };
}

// The comments folded into the body, for when GitHub refuses one of them.
export function foldComments(body, comments) {
  if (comments.length === 0) return body;
  const folded = comments.map((c) => `\`${c.path}:${c.line}\`\n\n${c.body}`);
  return `${body}\n**Findings on lines of the diff**\n\n${folded.join('\n\n')}\n`;
}
