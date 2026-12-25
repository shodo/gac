// Tests for finish-run.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { decideOutcome, finalReason, roundsLine, renderFinal, firstFailure, renderFailure, factoryThreads, factoryPosts } from './finish-run.mjs';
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
  state: s, rounds: 2, outcome: decideOutcome({ state: s }), safe: safeText('', new Set()), commentable: new Map(),
  unchangedSince: () => false, change: 'add-x', model: 'm', runUrl: 'https://github.com/o/r/actions/runs/9', ...extra,
});

test('decideOutcome labels the pull request after the last round', () => {
  // SUT and Assert
  assert.deepEqual(decideOutcome({ state: state({ next: 'complete' }) }), { title: 'COMPLETE', label: 'factory:complete' });
  assert.deepEqual(decideOutcome({ state: state() }), { title: 'NEEDS HUMAN', label: 'factory:needs-human' });
  assert.deepEqual(decideOutcome({ state: state({ next: 'implement' }) }), { title: 'NEEDS HUMAN', label: 'factory:needs-human' });
  assert.deepEqual(decideOutcome({ state: state({ next: 'complete' }), failedRound: 2 }), { title: 'FAILED', label: 'factory:needs-human' });
  assert.deepEqual(decideOutcome({ state: null }), { title: 'FAILED', label: 'factory:needs-human' });
});

test('finalReason says what is left for whom, and when the rounds ran out', () => {
  // SUT and Assert
  assert.equal(finalReason(state({ next: 'complete', findings: [bug({ severity: 'minor' })] }), 2), '**Why:** no blocking findings. 1 minor finding(s) do not block.');
  assert.equal(finalReason(state({ findings: [design()] }), 2), '**Why:** 1 blocking finding(s) for you.');
  assert.equal(
    finalReason(state({ next: 'implement', findings: [bug()], failed: [{ name: 'make-check' }] }), 2),
    '**Why:** `make check` failed; 1 blocking finding(s) for the implementer after the last round (2 of 2).',
  );
  assert.match(finalReason(state({ implementer: { status: 'BLOCKED' } }), 2), /the implementer is blocked and asks a question/);
  assert.match(finalReason(state({ review: false, verdict: null }), 1), /the run did not review the work/);
  assert.match(finalReason(state({ verdict: null, missing: 2 }), 2), /2 review pass\(es\) left no usable result/);
});

test('roundsLine sums up every round and the cost', () => {
  // SUT
  const line = roundsLine(state(), 2);
  // Assert
  assert.equal(line, 'Rounds: 2 of 2 (round 1: implementer `DONE`, 3 blocking for the implementer, 1 for you; round 2: implementer `DONE`, 0 blocking for the implementer, 1 for you). Cost $0.37 (implementer $0.07, review $0.30).');
});

// Only what is still open is posted: the comments of a finding found in an earlier round go on its
// line only if its file has not changed since, otherwise in the body with the round's commit.
test('renderFinal comments on lines that still hold the finding, the rest in the body', () => {
  // Setup
  const s = state({ findings: [design({ path: 'design.md', line: 4, round: 1 }), bug({ path: 'a.go', line: 2, round: 2, problem: 'new' })] });
  const commentable = new Map([['design.md', new Set([4])], ['a.go', new Set([2])]]);
  // SUT
  const { body, comments } = render(s, { commentable });
  // Assert
  assert.deepEqual(comments.map((c) => c.path), ['a.go']);
  assert.match(body, /Where: design\.md:4/);
  assert.match(body, /Line \(as of round 1, `aaaaaaa`\)\./);
  assert.match(body, /### Factory `add-x`: NEEDS HUMAN/);
  assert.match(body, /<details><summary>Implementer's report, round 2<\/summary>/);
});

test('renderFinal puts an unchanged file\'s earlier finding on its line', () => {
  // Setup
  const s = state({ findings: [design({ path: 'design.md', line: 4, round: 1 })] });
  // SUT
  const { comments } = render(s, { commentable: new Map([['design.md', new Set([4])]]), unchangedSince: () => true });
  // Assert
  assert.equal(comments.length, 1);
});

test('renderFinal shows the question of a blocked implementer in a code block', () => {
  // Setup
  const s = state({ implementer: { status: 'BLOCKED', report: 'STATUS: BLOCKED\n@shodo which limit?' } });
  // SUT
  const { body } = render(s);
  // Assert
  assert.match(body, /\*\*Implementer, round 2\*\*: `BLOCKED`\n\n```text\nSTATUS: BLOCKED\n@shodo which limit\?\n```/);
});

test('renderFinal of a complete run says to archive', () => {
  // SUT
  const { body } = render(state({ next: 'complete', verdict: 'approve' }));
  // Assert
  assert.match(body, /COMPLETE/);
  assert.match(body, /add `factory:archive`/);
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

test('renderFailure names the round, job and step', () => {
  // SUT
  const body = renderFailure({ change: 'add-x', failedRound: 2, failure: { job: 'round-2 / implement', step: 'make `check`' }, runUrl: 'https://x/runs/1' });
  // Assert
  assert.match(body, /FAILED/);
  assert.match(body, /Round 2 failed at `round-2 \/ implement`, step `make check`\./);
});

test('factoryThreads picks the open threads the workflow bot started', () => {
  // Setup
  const thread = (id, isResolved, login) => ({ id, isResolved, comments: { nodes: [{ author: { login } }] } });
  const threads = [thread('a', false, 'github-actions'), thread('b', true, 'github-actions'), thread('c', false, 'shodo'), { id: 'd', isResolved: false, comments: { nodes: [] } }];
  // SUT and Assert
  assert.deepEqual(factoryThreads(threads, 'github-actions'), ['a']);
});

// The implementer had no round left: minor findings alone do not need a person.
test('a last round that leaves only minor findings ends the run complete', () => {
  // Setup
  const minorLeft = { category: 'test-useless', severity: 'minor', title: 't', requirement: '', problem: 'p', fix: 'f', pass: 'tests', round: 2 };
  const s = state({ round: 2, next: 'implement', ifLast: 'complete', findings: [minorLeft] });
  // SUT
  const outcome = decideOutcome({ state: s });
  const why = finalReason(s, 2);
  // Assert
  assert.equal(outcome.title, 'COMPLETE');
  assert.match(why, /no blocking findings\. 1 minor finding\(s\) do not block\. The implementer had no round left for them \(2 of 2\)\./);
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
