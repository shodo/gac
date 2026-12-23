// Tests for publish-review.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  extractJson, validPath, parseReview, commentableLines, unquotePath, unexamined, failedChecks, applyOutcomes, decideVerdict, buildReview, foldComments,
} from './publish-review.mjs';

const KEY = 'zen-key-0123456789abcdefghijklmnop';
const PASSED = [{ name: 'make-check', exit: 0, log: '' }, { name: 'service-test', exit: 0, log: '' }];
const finding = (extra = {}) => ({ category: 'bug', problem: 'the error is ignored', fix: 'return it', ...extra });
const message = (review) => `Done.\n\n\`\`\`json\n${JSON.stringify(review)}\n\`\`\``;
const OK = { 'make-check': 'success', 'service-test': 'success' };
const build = (review, extra = {}) => buildReview({
  review, outcomes: OK, commentable: new Map(), change: 'add-x', model: 'opencode/m', runUrl: 'https://github.com/o/r/actions/runs/7', ...extra,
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

// The deterministic checks win over the agent: it cannot approve a change whose tests fail.
test('decideVerdict asks for changes when a check failed, even on an approval', () => {
  // Setup
  const approve = { verdict: 'approve', findings: [] };
  // SUT and Assert
  assert.equal(decideVerdict(approve, [{ name: 'service-test' }]), 'request_changes');
  assert.equal(decideVerdict(approve, []), 'approve');
  assert.equal(decideVerdict({ verdict: 'approve', findings: [finding()] }, []), 'request_changes');
  assert.equal(decideVerdict({ error: 'x' }, []), null);
});

test('buildReview puts findings on diff lines as comments, the others in the body', () => {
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
  assert.match(body, /Where: a\.go:99/);
  assert.match(body, /REQUEST CHANGES/);
});

// The body names the failed check and shows the end of its log, whatever the agent said.
test('buildReview reports a failed check with its log', () => {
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
test('buildReview redacts agent text but keeps public words, and leaves out the key', () => {
  // Setup
  const review = {
    checks: PASSED,
    message: message({
      verdict: 'request_changes',
      summary: `TestAttributesRejectTooMany fails; secretlookingtoken1234567890 and ${KEY}`,
      findings: [finding({ problem: 'TestAttributesRejectTooMany ignores secretlookingtoken1234567890' })],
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

test('buildReview reports a message that holds no review', () => {
  // SUT
  const { body, verdict, comments } = build({ checks: PASSED, message: 'I could not finish.' });
  // Assert
  assert.equal(verdict, null);
  assert.equal(comments.length, 0);
  assert.match(body, /NO REVIEW/);
  assert.match(body, /could not be used/);
});

// Agent text cannot break out of its code block to render a mention or a link.
test('buildReview keeps agent text inside code blocks', () => {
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

test('buildReview asks for changes when the recorded outcome failed, whatever the files say', () => {
  // Setup
  const review = { checks: PASSED, message: message({ verdict: 'approve', summary: 'fine', findings: [] }) };
  // SUT
  const { verdict, body } = build(review, { outcomes: { 'make-check': 'success', 'service-test': 'failure' } });
  // Assert
  assert.equal(verdict, 'request_changes');
  assert.match(body, /failed \(exit 1\)/);
});

// The implementer may not change the specs: a design finding must say it is for a person.
test('buildReview marks design findings for a person', () => {
  // Setup
  const review = {
    checks: PASSED,
    message: message({ verdict: 'request_changes', summary: 's', findings: [finding({ category: 'design', path: 'openspec/changes/add-x/design.md', line: 4 })] }),
  };
  // SUT
  const { body, verdict } = build(review);
  // Assert
  assert.equal(verdict, 'request_changes');
  assert.match(body, /\*\*design\*\* \(for a person: the specs or the design\)/);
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

// A binary file has no +++ header: it must still count as a file to read.
test('buildReview counts files to read from the changed files, not from the patch', () => {
  // Setup
  const review = { checks: PASSED, message: message({ verdict: 'approve', summary: 's', examined: ['a.go'], findings: [] }) };
  // SUT
  const { body } = build(review, { commentable: new Map([['a.go', new Set()]]), changedFiles: ['a.go', 'logo.png'] });
  // Assert
  assert.match(body, /\| Files read in full \| 1 of 2 \|/);
  assert.match(body, /logo\.png/);
});

// A review that skipped files must show it, so that a short review is not taken for a clean one.
test('buildReview shows how many files were read in full and which were not', () => {
  // Setup
  const commentable = new Map([['a.go', new Set()], ['a_test.go', new Set()], ['openspec/changes/add-x/specs/x.md', new Set()]]);
  const review = { checks: PASSED, message: message({ verdict: 'approve', summary: 's', examined: ['a.go'], findings: [] }) };
  // SUT
  const { body } = build(review, { commentable });
  // Assert
  assert.match(body, /\| Files read in full \| 1 of 2 \|/);
  assert.match(body, /did not read in full\*\*\n\n```text\na_test\.go\n```/);
});

test('buildReview shows no coverage line when the review is unusable', () => {
  // SUT
  const { body } = build({ checks: PASSED, message: 'no json' }, { commentable: new Map([['a.go', new Set()]]) });
  // Assert
  assert.doesNotMatch(body, /Files read in full/);
});
