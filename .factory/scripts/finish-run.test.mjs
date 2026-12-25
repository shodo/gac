// Tests for finish-run.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  decideOutcome, finalReason, costLine, renderFinal, followLine, renderRunDetails, commentLinks, firstFailure, renderFailure, factoryThreads, factoryPosts,
} from './finish-run.mjs';
import { safeText } from './lib/review.mjs';

const C1 = 'a'.repeat(40);
const C2 = 'b'.repeat(40);
const bug = (extra = {}) => ({ category: 'bug', severity: 'blocking', title: 't', requirement: '', problem: 'p', fix: 'f', pass: 'code', round: 2, ...extra });
const design = (extra = {}) => bug({ category: 'design', pass: 'spec', ...extra });
// The state of a run's last round, as conclude-round.mjs writes it.
const state = (extra = {}) => ({
  round: 2, commit: C2, base: 'base', next: 'needs-human', implement: true, review: true,
  implementer: { status: 'DONE', steps: 5, cost: 0.02, report: 'STATUS: DONE\nfixed 1 and 2' },
  openTasks: 0, verdict: 'request_changes', findings: [], rejected: [], duplicates: 0,
  checks: [{ name: 'make-check', exit: 0, log: '' }, { name: 'service-test', exit: 0, log: '' }],
  failed: [], unexplained: 0, missing: 0, verificationError: null,
  history: [
    { round: 1, commit: C1, implementer: { status: 'DONE', cost: 0.05 }, review: { cost: 0.27, forImplementer: 3, forYou: 1, minor: 0, failed: [] } },
    { round: 2, commit: C2, implementer: { status: 'DONE', cost: 0.02 }, review: { cost: 0.03, forImplementer: 0, forYou: 1, minor: 0, failed: [] } },
  ],
  ...extra,
});
const render = (s, extra = {}) => renderFinal({
  state: s, outcome: decideOutcome({ state: s }), safe: safeText('', new Set()), commentable: new Map(),
  lineNow: () => null, change: 'add-x', model: 'm', runUrl: 'https://github.com/o/r/actions/runs/9',
  blobUrl: `https://github.com/o/r/blob/${C2}`, ...extra,
});
// The rounds are the agents' business: nothing a person reads names them.
const noRounds = (text) => assert.doesNotMatch(text, /round/i);

test('decideOutcome labels the pull request after the last round', () => {
  // SUT and Assert
  assert.deepEqual(decideOutcome({ state: state({ next: 'complete' }) }), { title: 'COMPLETE', label: 'factory:complete' });
  assert.deepEqual(decideOutcome({ state: state() }), { title: 'NEEDS HUMAN', label: 'factory:needs-human' });
  assert.deepEqual(decideOutcome({ state: state({ next: 'implement' }) }), { title: 'NEEDS HUMAN', label: 'factory:needs-human' });
  assert.deepEqual(decideOutcome({ state: state({ next: 'complete' }), failedRound: 2 }), { title: 'FAILED', label: 'factory:needs-human' });
  assert.deepEqual(decideOutcome({ state: null }), { title: 'FAILED', label: 'factory:needs-human' });
});

test('finalReason says what is left for whom, without rounds', () => {
  // SUT and Assert
  assert.equal(finalReason(state({ next: 'complete', findings: [bug({ severity: 'minor' })] })), '**Why:** no blocking findings. 1 minor finding(s) do not block.');
  assert.equal(finalReason(state({ findings: [design()] })), '**Why:** 1 blocking finding(s) for you.');
  assert.equal(
    finalReason(state({ next: 'implement', findings: [bug()], failed: [{ name: 'make-check' }] })),
    '**Why:** `make check` failed; 1 blocking finding(s) the implementer did not fix.',
  );
  assert.match(finalReason(state({ implementer: { status: 'BLOCKED' } })), /the implementer is blocked and asks a question/);
  assert.match(finalReason(state({ review: false, verdict: null })), /the run did not review the work/);
  assert.match(finalReason(state({ verdict: null, missing: 2 })), /2 review pass\(es\) left no usable result/);
});

test('costLine adds up the cost of the whole run', () => {
  // SUT and Assert
  assert.equal(costLine(state()), 'Cost $0.37 (implementer $0.07, review $0.30).');
});

// Every finding that can go on a line is a comment on the code; the summary table links to it.
test('renderFinal comments on the code and sums up the findings in a table with links', () => {
  // Setup
  const s = state({ findings: [design({ path: 'openspec/design.md', line: 4, round: 1 }), bug({ path: 'internal/a.go', line: 2, title: 'a test passes without the check' })] });
  const commentable = new Map([['openspec/design.md', new Set([4])], ['internal/a.go', new Set([2])]]);
  const links = new Map([[1, 'https://github.com/o/r/pull/1#discussion_r1'], [2, 'https://github.com/o/r/pull/1#discussion_r2']]);
  // SUT
  const before = render(s, { commentable, lineNow: (c, p, line) => line });
  const after = render(s, { commentable, lineNow: (c, p, line) => line, links });
  // Assert
  assert.deepEqual(before.comments.map((c) => [c.path, c.line]), [['openspec/design.md', 4], ['internal/a.go', 2]]);
  assert.match(before.comments[1].body, /^#2 · \*\*blocking\*\* · for the implementer · \*\*bug\*\*\n\n```text\nProblem: p/);
  assert.match(before.body, /\| 2 \| \*\*blocking\*\* \| implementer \| `a test passes without the check` \| \[`a\.go:2`\]\(https:\/\/github\.com\/o\/r\/blob\/b{40}\/internal\/a\.go#L2\) \|/);
  assert.match(after.body, /\[`a\.go:2`\]\(https:\/\/github\.com\/o\/r\/pull\/1#discussion_r2\)/);
  assert.match(after.body, /\[`design\.md:4`\]\(https:\/\/github\.com\/o\/r\/pull\/1#discussion_r1\)/);
  assert.doesNotMatch(after.body, /Findings without a comment/);
  noRounds(after.body);
  for (const c of after.comments) noRounds(c.body);
});

// A finding whose line is not in the diff, or whose file changed after it was found, cannot be put
// on its line: it goes in the body, still in the table.
test('renderFinal puts in the body the findings it cannot put on their line', () => {
  // Setup
  const s = state({ findings: [bug({ path: 'internal/a.go', line: 9, round: 1 }), bug({ path: 'internal/b.go', line: 3, problem: 'not in diff' })] });
  // SUT
  const { body, comments } = render(s, { commentable: new Map([['internal/a.go', new Set([9])]]) });
  // Assert
  assert.equal(comments.length, 0);
  assert.match(body, /\*\*Findings without a comment on the code\*\*/);
  assert.match(body, /Near line 9: the line changed after this was found\./);
  assert.match(body, /Problem: not in diff/);
  noRounds(body);
});

test('renderFinal shows the question of a blocked implementer in a code block', () => {
  // Setup
  const s = state({ implementer: { status: 'BLOCKED', report: 'STATUS: BLOCKED\n@shodo which limit?' } });
  // SUT
  const { body } = render(s);
  // Assert
  assert.match(body, /\*\*Implementer\*\*: `BLOCKED`\n\n```text\nSTATUS: BLOCKED\n@shodo which limit\?\n```/);
});

// Only what is left to fix: the report of an implementer that finished, the rejected findings and
// what each round did go to the job summary.
test('renderFinal leaves out the finished report and the rejected findings, which go to the job summary', () => {
  // Setup
  const rejected = [{ category: 'bug', pass: 'code', problem: 'wrong', reason: 'not so', evidence: 'docs' }];
  const s = state({ next: 'complete', verdict: 'approve', rejected });
  // SUT
  const { body } = render(s);
  const details = renderRunDetails(s, safeText('', new Set()));
  // Assert
  assert.match(body, /COMPLETE/);
  assert.match(body, /add `factory:archive`/);
  assert.doesNotMatch(body, /fixed 1 and 2|rejected|not so/);
  noRounds(body);
  assert.match(details, /round 1 \(`aaaaaaa`\): implementer `DONE`, 3 blocking for the implementer, 1 for you, 0 minor/);
  assert.match(details, /fixed 1 and 2/);
  assert.match(details, /Rejected because: not so/);
});

test('commentLinks maps each comment to its finding number', () => {
  // SUT
  const links = commentLinks([
    { body: '#2 · minor · for the implementer', html_url: 'https://github.com/o/r/pull/1#discussion_r2' },
    { body: 'someone else', html_url: 'https://github.com/o/r/pull/1#discussion_r3' },
    { body: '#4 · minor', html_url: 'javascript:alert(1)' },
  ]);
  // Assert
  assert.deepEqual([...links], [[2, 'https://github.com/o/r/pull/1#discussion_r2']]);
});

test('firstFailure names the first failed job and its failed step, not a step allowed to fail', () => {
  // Setup
  const jobs = [
    { name: 'setup', conclusion: 'success', steps: [] },
    { name: 'round-2 / implement', conclusion: 'failure', steps: [{ name: 'Run the implementer', conclusion: 'failure' }, { name: 'make check', conclusion: 'failure' }] },
    { name: 'finish', conclusion: 'failure', steps: [] },
  ];
  // SUT and Assert
  assert.deepEqual(firstFailure(jobs), { job: 'round-2 / implement', step: 'make check' });
  assert.equal(firstFailure([{ name: 'x', conclusion: 'success' }]), null);
});

test('renderFailure names the job and step, without the round', () => {
  // SUT
  const body = renderFailure({ change: 'add-x', failure: { job: 'round 2 / implement', step: 'make `check`' }, runUrl: 'https://x/runs/1' });
  // Assert
  assert.match(body, /FAILED/);
  assert.match(body, /The run failed at `implement`, step `make check`\./);
  noRounds(body);
});

test('factoryThreads picks the open threads the workflow bot started', () => {
  // Setup
  const thread = (id, isResolved, login) => ({ id, isResolved, comments: { nodes: [{ author: { login } }] } });
  const threads = [thread('a', false, 'github-actions'), thread('b', true, 'github-actions'), thread('c', false, 'shodo'), { id: 'd', isResolved: false, comments: { nodes: [] } }];
  // SUT and Assert
  assert.deepEqual(factoryThreads(threads, 'github-actions'), ['a']);
});

// Minor findings left after the last round do not need a person.
test('a last round that leaves only minor findings ends the run complete', () => {
  // Setup
  const minorLeft = { category: 'test-useless', severity: 'minor', title: 't', requirement: '', problem: 'p', fix: 'f', pass: 'tests', round: 2 };
  const s = state({ round: 2, next: 'implement', ifLast: 'complete', findings: [minorLeft] });
  // SUT
  const outcome = decideOutcome({ state: s });
  const why = finalReason(s);
  // Assert
  assert.equal(outcome.title, 'COMPLETE');
  assert.equal(why, '**Why:** no blocking findings. 1 minor finding(s) do not block.');
  assert.equal(decideOutcome({ state: { ...s, ifLast: 'needs-human' } }).title, 'NEEDS HUMAN');
});

// Only the latest review stays in view: the factory's earlier reviews, their line comments and its
// failure comments are hidden, and nobody else's.
test('factoryPosts picks what the factory posted earlier and is not hidden yet', () => {
  // Setup
  const bot = 'github-actions';
  const reviews = [
    { id: 'R1', isMinimized: false, author: { login: bot }, body: '### Factory `add-x`: NEEDS HUMAN', comments: { nodes: [{ id: 'C1', isMinimized: false }, { id: 'C2', isMinimized: true }] } },
    { id: 'R2', isMinimized: true, author: { login: bot }, body: '### Factory `add-x`: COMPLETE', comments: { nodes: [{ id: 'C3', isMinimized: false }] } },
    { id: 'R3', isMinimized: false, author: { login: 'shodo' }, body: '### Factory `add-x`: mine', comments: { nodes: [{ id: 'C4', isMinimized: false }] } },
    { id: 'R4', isMinimized: false, author: { login: bot }, body: 'another workflow', comments: { nodes: [] } },
  ];
  const comments = [
    { id: 'I1', isMinimized: false, author: { login: bot }, body: '### Factory `add-x`: FAILED' },
    { id: 'I2', isMinimized: false, author: { login: 'shodo' }, body: 'looks good' },
  ];
  // SUT
  const ids = factoryPosts({ reviews, comments }, bot);
  // Assert
  assert.deepEqual(ids, ['R1', 'C1', 'C3', 'I1']);
});

// The path is the agent's text: a link only for a file of the diff, never with the key in it, and
// never one a parenthesis could end.
test('renderFinal links only files of the diff, redacted text stays unlinked', () => {
  // Setup
  const key = 'zen-key-0123456789abcdefghijklmnop';
  const s = state({ findings: [
    bug({ path: 'internal/a(b).go', line: 2 }),
    bug({ path: 'internal/not-in-diff.go', line: 3 }),
    bug({ path: `internal/${key}.go`, line: 4 }),
  ] });
  const commentable = new Map([['internal/a(b).go', new Set([9])], [`internal/${key}.go`, new Set([9])]]);
  // SUT
  const { body } = render(s, { commentable, safe: safeText(key, new Set()) });
  // Assert
  assert.match(body, /\[`a\(b\)\.go:2`\]\(https:\/\/github\.com\/o\/r\/blob\/b{40}\/internal\/a%28b%29\.go#L2\)/);
  assert.match(body, /\| `internal\/not-in-diff\.go:3` \|/);
  assert.ok(!body.includes(key));
});

// git diff -U0 of one file between the commit a finding was found on and the reviewed one.
test('followLine moves a line past the changes above it and drops a line that changed', () => {
  // Setup: lines 3-4 replaced by one line, 2 lines added after line 10, line 20 changed.
  const diff = [
    'diff --git a/tasks.md b/tasks.md', '--- a/tasks.md', '+++ b/tasks.md',
    '@@ -3,2 +3 @@', '-a', '-b', '+c',
    '@@ -10,0 +10,2 @@', '+d', '+e',
    '@@ -20 +21 @@', '-f', '+g',
  ].join('\n');
  // SUT and Assert
  assert.equal(followLine('', 7), 7);
  assert.equal(followLine(diff, 2), 2);
  assert.equal(followLine(diff, 3), null);
  assert.equal(followLine(diff, 4), null);
  assert.equal(followLine(diff, 5), 4);
  assert.equal(followLine(diff, 10), 9);
  assert.equal(followLine(diff, 11), 12);
  assert.equal(followLine(diff, 20), null);
  assert.equal(followLine(diff, 30), 31);
  assert.equal(followLine('--- a/x.go\n+++ /dev/null\n@@ -1,3 +0,0 @@', 2), null);
});

// On #57 the implementer ticked a task at the end of tasks.md, and three findings on lines above,
// which nobody had touched, lost their comments on the code.
test('renderFinal comments on the line a finding followed, and keeps in the body a line that changed', () => {
  // Setup: found on the first commit, reviewed on the second.
  const s = state({ findings: [
    design({ path: 'tasks.md', line: 15, round: 1, title: 'task 1.2 is stale' }),
    design({ path: 'tasks.md', line: 31, round: 1, title: 'task 2.1 is stale' }),
  ] });
  const commentable = new Map([['tasks.md', new Set([17, 31])]]);
  const lineNow = (commit, path, line) => (commit === C1 && path === 'tasks.md' ? { 15: 17, 31: null }[line] : undefined);
  // SUT
  const { body, comments } = render(s, { commentable, lineNow });
  // Assert
  assert.deepEqual(comments.map((c) => [c.path, c.line]), [['tasks.md', 17]]);
  assert.match(body, /Near line 31: the line changed after this was found\./);
  assert.match(body, /\[`tasks\.md:17`\]/);
});
