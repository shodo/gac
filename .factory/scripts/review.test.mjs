// Tests for lib/review.mjs, and for the review that a run of one round posts (concludeReview, then
// conclude-round.mjs and finish-run.mjs). Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  sortFindings, forWhom, concludeReview, safeText,
  extractJson, validPath, parseReview, commentableLines, unquotePath, unexamined, failedChecks, applyOutcomes, decideVerdict,
  foldComments, filesForPass, mergeFindings, isTestFile, parseVerdicts, applyVerdicts, renderFinding,
} from './lib/review.mjs';
import { concludeRound } from './conclude-round.mjs';
import { renderFinal, renderRunDetails, decideOutcome } from './finish-run.mjs';

const KEY = 'zen-key-0123456789abcdefghijklmnop';
const PASSED = [{ name: 'make-check', exit: 0, log: '' }, { name: 'service-test', exit: 0, log: '' }];
const finding = (extra = {}) => ({ category: 'bug', problem: 'the error is ignored', fix: 'return it', ...extra });
const message = (review) => `Done.\n\n\`\`\`json\n${JSON.stringify(review)}\n\`\`\``;
const OK = { 'make-check': 'success', 'service-test': 'success' };
// A pass that found nothing.
const clean = (examined = []) => ({ steps: 2, cost_usd: 0.01, checks: PASSED, message: message({ verdict: 'approve', summary: 'clean', examined, findings: [] }) });
// The review a run of one round, with no implementer, posts: concludeReview, the round's state,
// then the final review. { body, comments, verdict, outcome }.
const reviewOf = ({ reviews, passes, verification, outcomes = OK, commentable = new Map(), changedFiles = [], key = '', keep = new Set() }) => {
  const outcome = concludeReview({ reviews, passes, verification, outcomes, changedFiles });
  const state = concludeRound({ round: 1, implement: false, review: true, commit: 'c'.repeat(40), base: 'b'.repeat(40), implementer: null, openTasks: 0, outcome, previous: null });
  const { body, comments } = renderFinal({
    state, outcome: decideOutcome({ state }), safe: safeText(key, keep), commentable, lineNow: (c, p, line) => line,
    change: 'add-x', model: 'opencode/m', runUrl: 'https://github.com/o/r/actions/runs/7', blobUrl: `https://github.com/o/r/blob/${'c'.repeat(40)}`,
  });
  return { body, comments, verdict: outcome.verdict, outcome, details: renderRunDetails(state, safeText(key, keep)) };
};
// A review where `review` is the code pass and the other passes found nothing.
const build = (review, extra = {}) => reviewOf({
  reviews: { spec: clean(), code: review, concurrency: clean(), tests: clean(), ...(extra.reviews ?? {}) },
  passes: ['spec', 'code', 'concurrency', 'tests'],
  ...Object.fromEntries(Object.entries(extra).filter(([k]) => k !== 'reviews')),
});

// The agent may write text before its block; the last block is the answer.
test('extractJson takes the last json block of the message', () => {
  // SUT
  const { review } = extractJson('```json\n{"verdict":"approve"}\n```\nthen\n```json\n{"verdict":"request_changes"}\n```');
  // Assert
  assert.equal(review.verdict, 'request_changes');
});

test('extractJson accepts a bare object and refuses anything else', () => {
  // SUT and Assert
  assert.equal(extractJson(' {"verdict":"approve"} ').review.verdict, 'approve');
  assert.ok(extractJson('looks good to me').error);
  assert.ok(extractJson('```json\n[1, 2]\n```').error);
});

// A path from the agent ends up in a URL and a comment: it must stay inside the repository.
test('validPath refuses absolute paths, .. and control characters', () => {
  // SUT and Assert
  assert.equal(validPath('internal/authz/domain/resource.go'), true);
  for (const path of ['/etc/passwd', '../x', 'a/../../x', 'a\\b', 'a\nb', '', 42]) {
    assert.equal(validPath(path), false, String(path));
  }
});

test('parseReview keeps valid findings and counts the dropped ones', () => {
  // Setup
  const review = {
    verdict: 'request_changes',
    summary: 'two problems',
    findings: [
      finding({ path: 'a.go', line: 3 }),
      finding({ category: 'style' }),
      finding({ path: '../a.go' }),
      finding({ path: 'a.go', line: 0 }),
      finding({ problem: '' }),
      finding({ path: 'b.go' }),
    ],
  };
  // SUT
  const parsed = parseReview(message(review));
  // Assert
  assert.equal(parsed.verdict, 'request_changes');
  assert.deepEqual(parsed.findings.map((f) => [f.path, f.line]), [['a.go', 3], ['b.go', undefined]]);
  assert.equal(parsed.dropped, 4);
});

test('parseReview refuses an unknown verdict', () => {
  // SUT
  const parsed = parseReview(message({ verdict: 'lgtm', findings: [] }));
  // Assert
  assert.ok(parsed.error);
});

// GitHub refuses a comment on a line outside the diff's hunks.
test('commentableLines lists the added and context lines of the new side', () => {
  // Setup
  const diff = [
    'diff --git a/a.go b/a.go',
    '--- a/a.go',
    '+++ b/a.go',
    '@@ -1,3 +1,4 @@',
    ' package a',
    '-var x = 1',
    '+var x = 2',
    '+var y = 3',
    ' // end',
    'diff --git a/gone.go b/gone.go',
    '--- a/gone.go',
    '+++ /dev/null',
    '@@ -1 +0,0 @@',
    '-package gone',
  ].join('\n');
  // SUT
  const lines = commentableLines(diff);
  // Assert
  assert.deepEqual([...lines.get('a.go')], [1, 2, 3, 4]);
  assert.equal(lines.has('gone.go'), false);
});

test('failedChecks reports failed and missing checks, not passed ones', () => {
  // SUT
  const failed = failedChecks([
    { name: 'make-check', exit: 0, log: '' },
    { name: 'service-test', exit: 2, log: 'FAIL' },
    { name: 'other', exit: 1, log: '' },
  ]);
  // Assert
  assert.deepEqual(failed, [{ name: 'service-test', exit: 2, log: 'FAIL' }]);
  assert.equal(failedChecks([{ name: 'make-check', exit: null }])[0].exit, null);
});

// The deterministic checks win over the agents: they cannot approve a change whose tests fail.
test('decideVerdict asks for changes when a check failed, even on approvals', () => {
  // Setup
  const approve = { verdict: 'approve', findings: [] };
  // SUT and Assert
  assert.equal(decideVerdict([approve, approve], [{ name: 'service-test' }]), 'request_changes');
  assert.equal(decideVerdict([approve, approve], []), 'approve');
  assert.equal(decideVerdict([approve, { verdict: 'approve', findings: [finding()] }], []), 'request_changes');
});

// A pass without result must not turn a partial review into an approval.
test('decideVerdict approves only when every pass gave a clean review', () => {
  // Setup
  const approve = { verdict: 'approve', findings: [] };
  // SUT and Assert
  assert.equal(decideVerdict([approve, { error: 'x' }], []), null);
  assert.equal(decideVerdict([{ verdict: 'approve', findings: [finding()] }, { error: 'x' }], []), 'request_changes');
  assert.equal(decideVerdict([{ error: 'x' }], []), null);
});

test('the review puts findings on diff lines as comments, the others in the body', () => {
  // Setup
  const review = {
    steps: 12,
    cost_usd: 0.01,
    checks: PASSED,
    message: message({ verdict: 'request_changes', summary: 'ok', findings: [finding({ path: 'a.go', line: 2 }), finding({ path: 'a.go', line: 99 })] }),
  };
  // SUT
  const { body, comments, verdict } = build(review, { commentable: new Map([['a.go', new Set([2])]]) });
  // Assert
  assert.equal(verdict, 'request_changes');
  assert.deepEqual(comments.map((c) => [c.path, c.line, c.side]), [['a.go', 2, 'RIGHT']]);
  assert.match(comments[0].body, /· \*\*bug\*\*\n/);
  assert.match(body, /In \[`a\.go:99`\]\(https:\/\/github\.com\/o\/r\/blob\/c{40}\/a\.go#L99\)\./);
  assert.match(body, /NEEDS HUMAN/);
});

// The body names the failed check and shows the end of its log, whatever the agents said.
test('the review reports a failed check with its log', () => {
  // Setup
  const review = {
    checks: [{ name: 'make-check', exit: 0, log: '' }, { name: 'service-test', exit: 1, log: '--- FAIL: TestStore' }],
    message: message({ verdict: 'approve', summary: 'fine', findings: [] }),
  };
  // SUT
  const { body, verdict } = build(review, { outcomes: { 'make-check': 'success', 'service-test': 'failure' } });
  // Assert
  assert.equal(verdict, 'request_changes');
  assert.match(body, /`make service-test` failed/);
  assert.match(body, /--- FAIL: TestStore/);
});

// Agent text never leaks the key or a token-like word, unless the word is public (kept).
test('the review redacts agent text but keeps public words, and leaves out the key', () => {
  // Setup
  const review = {
    checks: PASSED,
    message: message({
      verdict: 'request_changes',
      summary: 's',
      findings: [finding({ problem: 'TestAttributesRejectTooMany ignores secretlookingtoken1234567890' }), finding({ problem: `the key ${KEY} is logged` })],
    }),
  };
  // SUT
  const { body } = build(review, { key: KEY, keep: new Set(['TestAttributesRejectTooMany']) });
  // Assert
  assert.ok(!body.includes(KEY));
  assert.ok(!body.includes('secretlookingtoken1234567890'));
  assert.match(body, /left out: it contained the API key/);
  assert.match(body, /TestAttributesRejectTooMany ignores \[redacted\]/);
});

test('the review reports a pass whose message holds no review, and calls the review incomplete', () => {
  // SUT
  const { body, verdict, comments } = build({ checks: PASSED, message: 'I could not finish.' });
  // Assert
  assert.equal(verdict, null);
  assert.equal(comments.length, 0);
  assert.match(body, /NEEDS HUMAN/);
  assert.match(body, /\*\*Why:\*\* no usable result from the other code pass \(the final message holds no valid JSON\): nobody looked at what it covers\./);
});

// A pass whose job failed leaves no review.json: the review says so.
test('the review reports a missing pass', () => {
  // SUT
  const { verdict, outcome } = reviewOf({
    reviews: { spec: clean(), code: clean(), tests: clean() },
    passes: ['spec', 'code', 'concurrency', 'tests'],
  });
  // Assert
  assert.equal(verdict, null);
  assert.equal(outcome.missing, 1);
  assert.equal(outcome.passes.find((p) => p.pass === 'concurrency').error, 'the pass left no result');
  assert.deepEqual(outcome.incomplete, [{ pass: 'concurrency', reason: 'the pass left no result' }]);
});

test('the review approves when every pass is clean, and adds up steps and cost', () => {
  // SUT
  const { body, verdict } = build(clean());
  // Assert
  assert.equal(verdict, 'approve');
  assert.match(body, /COMPLETE/);
  assert.match(body, /Cost \$0\.04 \(implementer \$0\.00, review \$0\.04\)/);
});

// Agent text cannot break out of its code block to render a mention or a link.
test('the review keeps agent text inside code blocks', () => {
  // Setup
  const review = { checks: PASSED, message: message({ verdict: 'request_changes', summary: 's', findings: [finding({ problem: '```\n@shodo [x](https://evil)' })] }) };
  // SUT
  const { body } = build(review);
  // Assert
  assert.match(body, /````text\nProblem: ```\n@shodo/);
});

test('foldComments appends the line comments to the body', () => {
  // SUT
  const body = foldComments('B', [{ path: 'a.go', line: 2, body: 'C' }]);
  // Assert
  assert.match(body, /`a\.go:2`\n\nC/);
  assert.equal(foldComments('B', []), 'B');
});

// The exit files come from the review job: the job result GitHub recorded decides, the file only
// refines a failure.
test('applyOutcomes trusts the recorded outcome over the exit files', () => {
  // Setup
  const forged = [{ name: 'make-check', exit: 0, log: 'ok' }, { name: 'service-test', exit: 0, log: 'ok' }];
  // SUT
  const checks = applyOutcomes(forged, { 'make-check': 'success', 'service-test': 'failure' });
  // Assert
  assert.deepEqual(checks.map((c) => [c.name, c.exit]), [['make-check', 0], ['service-test', 1]]);
});

test('applyOutcomes marks a check without outcome as not run', () => {
  // SUT
  const checks = applyOutcomes([{ name: 'service-test', exit: 2, log: '' }], { 'service-test': 'failure' });
  // Assert
  assert.deepEqual(checks.map((c) => [c.name, c.exit]), [['make-check', null], ['service-test', 2]]);
});

// The implementer may not change the specs: a design finding must say it is for a person.
test('the review marks design findings for a person', () => {
  // Setup
  const spec = {
    checks: PASSED,
    message: message({ verdict: 'request_changes', summary: 's', findings: [finding({ category: 'design', path: 'openspec/changes/add-x/design.md', line: 4 })] }),
  };
  // SUT
  const { body, verdict } = build(clean(), { reviews: { spec } });
  // Assert
  assert.equal(verdict, 'request_changes');
  assert.match(body, /#1 · \*\*blocking\*\* · for you \(specs or design\) · \*\*design\*\*\n/);
  assert.match(body, /\| 1 \| \*\*blocking\*\* \| \*\*you\*\* \|/);
});

test('parseReview keeps the valid paths of examined', () => {
  // SUT
  const parsed = parseReview(message({ verdict: 'approve', examined: ['a.go', '../x', 42, 'b_test.go'], findings: [] }));
  // Assert
  assert.deepEqual(parsed.examined, ['a.go', 'b_test.go']);
});

// The OpenSpec files are read to compare specs and design, not as code: they are not counted.
test('unexamined lists the files of the diff not read in full, except the OpenSpec ones', () => {
  // SUT and Assert
  assert.deepEqual(unexamined(['b.go', 'a.go', 'openspec/changes/x/design.md'], ['b.go']), ['a.go']);
});

// Git quotes names with special characters in diff headers: a finding on such a file must still
// find its lines.
test('commentableLines reads quoted file names', () => {
  // Setup
  const diff = ['--- /dev/null', '+++ "b/dir/a\\tb \\"q\\".go"', '@@ -0,0 +1 @@', '+package a'].join('\n');
  // SUT
  const lines = commentableLines(diff);
  // Assert
  assert.deepEqual([...lines.keys()], ['dir/a\tb "q".go']);
});

test('unquotePath decodes octal bytes and leaves plain paths alone', () => {
  // SUT and Assert
  assert.equal(unquotePath('"b/caf\\303\\251.go"'), 'b/café.go');
  assert.equal(unquotePath('b/plain.go'), 'b/plain.go');
});

test('isTestFile and filesForPass split production files from tests', () => {
  // Setup
  const changed = ['a.go', 'a_test.go', 'service-tests/x.go', 'migrations/00003_x.sql', 'openspec/changes/x/specs/s.md'];
  // SUT and Assert
  assert.equal(isTestFile('service-tests/x.go'), true);
  assert.deepEqual(filesForPass('code', changed), ['a.go']);
  assert.deepEqual(filesForPass('persistence', changed), ['migrations/00003_x.sql']);
  assert.deepEqual(filesForPass('tests', changed), ['a_test.go', 'service-tests/x.go']);
  assert.equal(filesForPass('spec', changed), null);
});

// Two passes may report the same problem at the same place: it shows once, from the first pass.
test('mergeFindings drops a finding repeated at the same place and category', () => {
  // Setup
  const same = finding({ path: 'a.go', line: 3, category: 'test-useless' });
  const parsedByPass = {
    concurrency: { findings: [same, finding()] },
    tests: { findings: [same, finding({ path: 'a.go', line: 3, category: 'test-unclear' })] },
    spec: { error: 'x' },
  };
  // SUT
  const merged = mergeFindings(parsedByPass);
  // Assert
  assert.deepEqual(merged.map((f) => [f.pass, f.category, f.line]), [
    ['concurrency', 'test-useless', 3], ['concurrency', 'bug', undefined], ['tests', 'test-unclear', 3],
  ]);
});

// A binary file has no +++ header: it must still count as a file to read.
test('the review counts the code pass files from the changed files, not from the patch', () => {
  // Setup
  const review = { checks: PASSED, message: message({ verdict: 'approve', summary: 's', examined: ['a.go'], findings: [] }) };
  // SUT
  const { outcome } = build(review, { commentable: new Map([['a.go', new Set()]]), changedFiles: ['a.go', 'logo.png'] });
  // Assert
  assert.deepEqual(outcome.passes.find((p) => p.pass === 'code').unread, ['logo.png']);
});

// A pass that skipped files must show it, so that a short review is not taken for a clean one.
test('the review shows per pass how many of its files were read in full', () => {
  // Setup
  const changedFiles = ['a.go', 'a_test.go', 'b_test.go', 'openspec/changes/add-x/specs/x.md'];
  const tests = clean(['a_test.go']);
  // SUT
  const { outcome } = build(clean(['a.go']), { changedFiles, reviews: { tests } });
  // Assert
  assert.deepEqual(outcome.passes.find((p) => p.pass === 'code').unread, []);
  assert.deepEqual(outcome.passes.find((p) => p.pass === 'tests').unread, ['b_test.go']);
});

const verifierMessage = (verdicts) => message({ verdicts });

test('parseReview keeps a valid severity and defaults to blocking', () => {
  // SUT
  const parsed = parseReview(message({ verdict: 'request_changes', findings: [finding({ severity: 'minor' }), finding({ severity: 'huge' }), finding()] }));
  // Assert
  assert.deepEqual(parsed.findings.map((f) => f.severity), ['minor', 'blocking', 'blocking']);
});

// The verdicts refer to the merged findings by position: an unknown id or outcome is dropped.
test('parseVerdicts keeps valid verdicts only', () => {
  // SUT
  const { verdicts } = parseVerdicts(verifierMessage([
    { id: 1, outcome: 'rejected', severity: 'minor', reason: 'documented', evidence: 'lib.go:10' },
    { id: 2, outcome: 'maybe' },
    { id: 9, outcome: 'confirmed' },
    { id: 1, outcome: 'confirmed' },
    { id: 3, outcome: 'reframed', reason: 'r' },
  ]), 3);
  // Assert
  assert.deepEqual([...verdicts.keys()], [1, 3]);
  assert.equal(verdicts.get(1).outcome, 'rejected');
  assert.equal(verdicts.get(3).outcome, 'confirmed', 'a reframe without a new problem counts as confirmed');
});

test('parseVerdicts refuses a message without a verdicts list', () => {
  // SUT and Assert
  assert.ok(parseVerdicts('no json', 2).error);
  assert.ok(parseVerdicts(message({ verdict: 'approve' }), 2).error);
});

test('applyVerdicts drops rejected findings, rewrites reframed ones and sets severities', () => {
  // Setup: findings as parseReview returns them, with a severity.
  const findings = ['a', 'b', 'c', 'd'].map((problem) => finding({ problem, severity: 'blocking' }));
  const verdicts = new Map([
    [1, { outcome: 'rejected', severity: 'minor', reason: 'documented', problem: '', fix: '' }],
    [2, { outcome: 'reframed', severity: 'minor', reason: 'smaller', problem: 'b2', fix: 'f2' }],
    [3, { outcome: 'confirmed', severity: null, reason: 'real', problem: '', fix: '' }],
  ]);
  // SUT
  const { kept, rejected } = applyVerdicts(findings, verdicts);
  // Assert
  assert.deepEqual(rejected.map((f) => [f.problem, f.reason]), [['a', 'documented']]);
  assert.deepEqual(kept.map((f) => [f.problem, f.severity, f.verified]), [
    ['b2', 'minor', 'reframed'], ['c', 'blocking', 'confirmed'], ['d', 'blocking', undefined],
  ]);
});

// On #57 a pass's finding was rejected with evidence, and the same problem from another pass,
// marked as its duplicate, went to the implementer unverified.
test('applyVerdicts rejects the duplicate of a rejected finding, for the same reason', () => {
  // Setup
  const findings = [finding({ problem: 'design relies on pgx', pass: 'spec' }), finding({ problem: 'rollback uses ctx', pass: 'concurrency', severity: 'minor' })];
  const verdicts = new Map([
    [1, { outcome: 'rejected', severity: 'minor', reason: 'pgx documents it', evidence: 'pgx/tx.go:256' }],
    [2, { outcome: 'duplicate', duplicateOf: 1, reason: 'same rollback' }],
  ]);
  // SUT
  const { kept, rejected, duplicates } = applyVerdicts(findings, verdicts);
  // Assert
  assert.deepEqual(kept, []);
  assert.deepEqual(rejected.map((f) => [f.problem, f.reason, f.evidence]), [
    ['design relies on pgx', 'pgx documents it', 'pgx/tx.go:256'],
    ['rollback uses ctx', 'pgx documents it', 'pgx/tx.go:256'],
  ]);
  assert.equal(duplicates, 0);
});

// Only blocking findings ask for changes: minor ones are reported with an approval.
test('decideVerdict approves when only minor findings are left', () => {
  // Setup
  const clean = { verdict: 'approve', findings: [] };
  // SUT and Assert
  assert.equal(decideVerdict([clean, clean], [], [{ severity: 'minor' }]), 'approve');
  assert.equal(decideVerdict([clean, clean], [], [{ severity: 'minor' }, { severity: 'blocking' }]), 'request_changes');
  assert.equal(decideVerdict([clean, { error: 'x' }], [], [{ severity: 'minor' }]), null);
});

test('the review applies the verification and lists the rejected findings apart', () => {
  // Setup
  const review = {
    checks: PASSED,
    message: message({ verdict: 'request_changes', summary: 's', findings: [finding({ problem: 'real', path: 'a.go', line: 2 }), finding({ problem: 'wrong' })] }),
  };
  const verification = {
    steps: 5,
    cost_usd: 0.02,
    message: verifierMessage([
      { id: 1, outcome: 'confirmed', severity: 'blocking', reason: 'checked' },
      { id: 2, outcome: 'rejected', severity: 'minor', reason: 'the library documents it', evidence: 'pgx/tx.go:256' },
    ]),
  };
  // SUT
  const { body, comments, verdict, details } = build(review, { verification, commentable: new Map([['a.go', new Set([2])]]) });
  // Assert
  assert.equal(verdict, 'request_changes');
  assert.equal(comments.length, 1);
  assert.match(comments[0].body, /Problem: real/);
  // The pull request shows only what is left to fix; the rejected findings are in the job summary.
  assert.doesNotMatch(body, /wrong|Rejected/);
  assert.match(details, /Rejected because: the library documents it/);
  assert.match(details, /Evidence: pgx\/tx\.go:256/);
});

test('the review says when the verification gave no usable result', () => {
  // SUT
  const { body } = build({ checks: PASSED, message: message({ verdict: 'request_changes', summary: 's', findings: [finding()] }) }, { verification: { message: 'oops' } });
  // Assert
  assert.match(body, /Verification gave no usable result/);
});

// Verification clears only findings it saw: a malformed finding or an unexplained request_changes
// still asks for changes.
test('decideVerdict keeps request_changes for dropped or unexplained findings', () => {
  // Setup
  const clean = { verdict: 'approve', findings: [], dropped: 0 };
  const dropped = { verdict: 'approve', findings: [], dropped: 1 };
  const unexplained = { verdict: 'request_changes', findings: [], dropped: 0 };
  // SUT and Assert
  assert.equal(decideVerdict([clean, dropped], [], []), 'request_changes');
  assert.equal(decideVerdict([clean, unexplained], [], []), 'request_changes');
  assert.equal(decideVerdict([clean, { verdict: 'request_changes', findings: [{ severity: 'minor' }], dropped: 0 }], [], [{ severity: 'minor' }]), 'approve');
});

// A pass that did not run for this change is not a missing pass.
test('the review counts only the passes that ran', () => {
  // SUT
  const { verdict, outcome } = reviewOf({
    reviews: { spec: clean(), domain: clean(), concurrency: clean(), tests: clean() },
    passes: ['spec', 'domain', 'concurrency', 'tests'],
  });
  // Assert
  assert.equal(verdict, 'approve');
  assert.deepEqual(outcome.passes.map((p) => p.pass), ['spec', 'domain', 'concurrency', 'tests']);
});

test('the review with no passes given never approves', () => {
  // SUT
  const { verdict } = reviewOf({ reviews: { spec: clean() } });
  // Assert
  assert.equal(verdict, null);
});

// A rejection the verifier cannot back with evidence must not hide the finding.
test('parseVerdicts ignores a rejection without evidence and a duplicate of a later id', () => {
  // SUT
  const { verdicts } = parseVerdicts(verifierMessage([
    { id: 1, outcome: 'rejected', reason: 'I disagree' },
    { id: 2, outcome: 'duplicate', duplicate_of: 3 },
    { id: 3, outcome: 'duplicate', duplicate_of: 1 },
  ]), 3);
  // Assert
  assert.deepEqual([...verdicts.keys()], [3]);
  assert.equal(verdicts.get(3).duplicateOf, 1);
});

test('applyVerdicts merges a duplicate into the finding it repeats, with its pass', () => {
  // Setup
  const findings = [
    finding({ problem: 'a', severity: 'blocking', pass: 'concurrency' }),
    finding({ problem: 'a again', severity: 'blocking', pass: 'tests' }),
  ];
  const verdicts = new Map([[2, { outcome: 'duplicate', duplicateOf: 1, severity: null, reason: 'same test' }]]);
  // SUT
  const { kept, duplicates } = applyVerdicts(findings, verdicts);
  // Assert
  assert.equal(duplicates, 1);
  assert.deepEqual(kept.map((f) => [f.problem, f.alsoBy]), [['a', ['tests']]]);
  assert.match(renderFinding(kept[0], (t) => t, false), /concurrency and data integrity, tests passes/);
});

// The reader must see at once what blocks and who acts.
test('sortFindings puts blocking first and, within each, the findings for a person first', () => {
  // Setup
  const findings = [
    { category: 'bug', severity: 'minor', problem: 'a' },
    { category: 'test-useless', severity: 'blocking', problem: 'b' },
    { category: 'design', severity: 'minor', problem: 'c' },
    { category: 'design', severity: 'blocking', problem: 'd' },
  ];
  // SUT
  const sorted = sortFindings(findings);
  // Assert
  assert.deepEqual(sorted.map((f) => [f.number, f.problem]), [[1, 'd'], [2, 'b'], [3, 'c'], [4, 'a']]);
  assert.equal(forWhom(sorted[0]), 'you (specs or design)');
  assert.equal(forWhom(sorted[1]), 'the implementer');
});

test('the review lists every finding in a table under the verdict, even those with a line comment', () => {
  // Setup
  const review = {
    checks: PASSED,
    message: message({ verdict: 'request_changes', summary: 's', findings: [
      finding({ path: 'a.go', line: 2, title: 'Ignored | error `x`', severity: 'minor' }),
      finding({ path: 'b.go', line: 3, problem: 'word '.repeat(40).trim() }),
    ] }),
  };
  // SUT
  const { body, comments } = build(review, { commentable: new Map([['a.go', new Set([2])], ['b.go', new Set([3])]]) });
  // Assert
  assert.equal(comments.length, 2);
  assert.match(body, /\*\*Why:\*\* 1 blocking finding\(s\) the implementer did not fix\. 1 minor finding\(s\) do not block\./);
  assert.match(body, /\| 1 \| \*\*blocking\*\* \| implementer \| `(word ){19}word…` \| \[`b\.go:3`\]\(https:\/\/github\.com\/o\/r\/blob\/c{40}\/b\.go#L3\) \|/);
  assert.match(body, /\| 2 \| minor \| implementer \| `Ignored \\\| error x` \| \[`a\.go:2`\]/);
  assert.match(comments[0].body, /^#1 · \*\*blocking\*\*/);
});
