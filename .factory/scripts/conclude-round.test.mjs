// Tests for conclude-round.mjs and lib/implementer.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { decideNext, ifLast, nextPasses, carriedFindings, fixBase, concludeRound, fixInput } from './conclude-round.mjs';
import { parseStatus, countOpenTasks, readAgentReport } from './lib/implementer.mjs';

const C1 = '1'.repeat(40);
const C2 = '2'.repeat(40);
const DONE = { status: 'DONE', steps: 10, cost: 0.05, report: 'STATUS: DONE' };
const bug = (extra = {}) => ({ category: 'bug', severity: 'blocking', title: 't', requirement: '', problem: 'p', fix: 'f', pass: 'code', ...extra });
const design = (extra = {}) => bug({ category: 'design', pass: 'spec', ...extra });
const minor = (extra = {}) => bug({ severity: 'minor', ...extra });
// A review outcome as concludeReview returns it.
const outcome = (findings = [], extra = {}) => ({
  verdict: findings.some((f) => f.severity !== 'minor') ? 'request_changes' : 'approve',
  checks: [], findings, rejected: [], duplicates: 0, failed: [], unexplained: 0, missing: 0, incomplete: [],
  passes: [{ pass: 'code', steps: 3, cost: 0.1, findings: findings.length, error: null, summary: 's', unread: [] }],
  verification: { steps: 2, cost: 0.05, error: null },
  ...extra,
});
// A pass without a usable result, as concludeReview lists it.
const NO_JSON = { pass: 'concurrency', reason: 'the final message holds no valid JSON' };
const next = (extra) => decideNext({ implement: true, review: true, implementer: DONE, openTasks: 0, outcome: outcome(), findings: [], ...extra });

// The loop goes on while the implementer has something to fix, minor findings included, and stops
// for a person.
test('decideNext asks for another round for any work the implementer can do', () => {
  // SUT and Assert
  assert.equal(next({}), 'complete');
  assert.equal(next({ findings: [minor()] }), 'implement');
  assert.equal(next({ findings: [design({ severity: 'minor' })] }), 'complete');
  assert.equal(next({ findings: [bug()] }), 'implement');
  assert.equal(next({ findings: [design()] }), 'needs-human');
  assert.equal(next({ findings: [design(), bug()] }), 'implement');
  assert.equal(next({ outcome: outcome([], { failed: [{ name: 'service-test' }] }) }), 'implement');
  assert.equal(next({ openTasks: 2 }), 'implement');
});

// What a pass without a usable result was there to look at has not been looked at: it runs again in
// the next round when the implementer has work; otherwise a person looks, and the run is never
// complete.
test('decideNext runs again a pass that gave no usable result only in a round with work for the implementer', () => {
  // Setup
  const unreadable = { pass: 'tests', reason: '1 of its findings could not be read' };
  // SUT and Assert
  assert.equal(next({ findings: [bug()], outcome: outcome([bug()], { missing: 1, incomplete: [NO_JSON] }) }), 'implement');
  assert.equal(next({ outcome: outcome([], { verdict: null, missing: 1, incomplete: [NO_JSON] }), openTasks: 1 }), 'implement');
  assert.equal(next({ outcome: outcome([], { missing: 1, incomplete: [NO_JSON] }) }), 'needs-human');
  assert.equal(next({ outcome: outcome([], { verdict: null, missing: 1, incomplete: [NO_JSON] }) }), 'needs-human');
  assert.equal(next({ outcome: outcome([], { unexplained: 1, verdict: 'request_changes', incomplete: [unreadable] }) }), 'needs-human');
  assert.equal(next({ findings: [design()], outcome: outcome([design()], { missing: 1, incomplete: [NO_JSON] }) }), 'needs-human');
  // A blocked implementer still stops the run.
  assert.equal(next({ implementer: { ...DONE, status: 'BLOCKED' }, outcome: outcome([], { missing: 1, incomplete: [NO_JSON] }) }), 'needs-human');
});

test('nextPasses runs the fixes pass and the passes to run again, only when a round follows', () => {
  // SUT and Assert
  assert.deepEqual(nextPasses('implement', []), ['fixes']);
  assert.deepEqual(nextPasses('implement', [NO_JSON]), ['concurrency', 'fixes']);
  assert.deepEqual(nextPasses('implement', [{ pass: 'nope', reason: 'x' }]), ['fixes']);
  assert.deepEqual(nextPasses('needs-human', [NO_JSON]), []);
  assert.deepEqual(nextPasses('complete', []), []);
});

test('decideNext stops for a person when the implementer did not finish or nothing was reviewed', () => {
  // SUT and Assert
  assert.equal(next({ implementer: { ...DONE, status: 'BLOCKED' }, findings: [bug()] }), 'needs-human');
  assert.equal(next({ implementer: null }), 'needs-human');
  assert.equal(next({ review: false, outcome: null }), 'needs-human');
  assert.equal(next({ outcome: outcome([], { verdict: null }) }), 'needs-human');
  // A review-only round does not look at the implementer.
  assert.equal(next({ implement: false, implementer: null }), 'complete');
});

// The fixes pass sees only the findings the implementer was asked to fix: the others must not get
// lost between rounds.
test('carriedFindings keeps the findings the implementer was not asked to fix', () => {
  // Setup
  const previous = { findings: [bug({ problem: 'a' }), design({ problem: 'b' }), minor({ problem: 'c' })] };
  // SUT
  const carried = carriedFindings(previous);
  // Assert
  assert.deepEqual(carried.map((f) => f.problem), ['b']);
  assert.deepEqual(carriedFindings(null), []);
});

// A pass that runs again reports its own findings anew; the findings the fixes pass had to check
// stay open when it gave no usable result.
test('carriedFindings drops the findings of a pass that ran again and keeps those the fixes pass did not check', () => {
  // Setup
  const previous = {
    findings: [
      bug({ problem: 'a' }),
      design({ problem: 'b' }),
      minor({ problem: 'c', pass: 'concurrency' }),
      bug({ problem: 'd', pass: 'concurrency', category: 'test-useless' }),
    ],
  };
  // SUT
  const rerun = carriedFindings(previous, ['concurrency', 'fixes'], []);
  const fixesUnusable = carriedFindings(previous, ['fixes'], [{ pass: 'fixes', reason: 'the pass left no result' }]);
  const reviewOnly = carriedFindings(previous, ['concurrency'], []);
  const rerunUnusable = carriedFindings(previous, ['concurrency', 'fixes'], [NO_JSON]);
  // Assert
  assert.deepEqual(rerun.map((f) => f.problem), ['b']);
  assert.deepEqual(fixesUnusable.map((f) => f.problem), ['a', 'b', 'c', 'd']);
  assert.deepEqual(reviewOnly.map((f) => f.problem), ['a', 'b']);
  // A pass that ran again without a usable result reported nothing anew, but the usable fixes pass
  // checked the findings of the implementer: only the one for a person stays.
  assert.deepEqual(rerunUnusable.map((f) => f.problem), ['b']);
});

// The next fixes pass must see in its diff every change of the implementer that no usable pass
// has looked at.
test('fixBase moves to the round\'s commit only after a usable review of the work', () => {
  // Setup
  const C3 = '3'.repeat(40);
  const previous = { commit: C2, fixBase: C1 };
  const unusable = [{ pass: 'fixes', reason: 'the final message holds no valid JSON' }];
  // SUT and Assert
  assert.equal(fixBase({ round: 1, commit: C1, previous: null, ran: ['spec'], incomplete: [] }), C1);
  assert.equal(fixBase({ round: 3, commit: C3, previous, ran: ['fixes'], incomplete: [] }), C3);
  assert.equal(fixBase({ round: 3, commit: C3, previous, ran: ['fixes'], incomplete: unusable }), C1);
  assert.equal(fixBase({ round: 3, commit: C3, previous: { commit: C2 }, ran: ['fixes'], incomplete: unusable }), C2);
  assert.equal(fixBase({ round: 3, commit: C2, previous, ran: ['concurrency'], incomplete: [] }), C1);
});

test('concludeRound records the passes to run again in the next round', () => {
  // Setup
  const found = outcome([bug()], { missing: 1, incomplete: [NO_JSON] });
  // SUT
  const state = concludeRound({ round: 1, implement: true, review: true, commit: C1, base: C2, implementer: DONE, openTasks: 0, outcome: found, previous: null, ran: ['code', 'concurrency'] });
  // Assert
  assert.equal(state.next, 'implement');
  assert.deepEqual(state.incomplete, [NO_JSON]);
  assert.deepEqual(state.nextPasses, ['concurrency', 'fixes']);
  assert.deepEqual(state.history[0].review.incomplete, ['concurrency']);
});

test('concludeRound carries the earlier findings for a person and records each round', () => {
  // Setup
  const first = concludeRound({
    round: 1, implement: true, review: true, commit: C1, base: 'b', implementer: DONE, openTasks: 0,
    outcome: outcome([bug({ problem: 'fixed later' }), design({ problem: 'decide' })]), previous: null,
  });
  // SUT
  const second = concludeRound({
    round: 2, implement: true, review: true, commit: C2, base: 'b', implementer: DONE, openTasks: 0,
    outcome: outcome([]), previous: first,
  });
  // Assert
  assert.equal(first.next, 'implement');
  assert.equal(second.next, 'needs-human');
  assert.deepEqual(second.findings.map((f) => [f.problem, f.round]), [['decide', 1]]);
  assert.deepEqual(second.history.map((h) => [h.round, h.commit, h.review.forImplementer, h.review.forYou]), [[1, C1, 1, 1], [2, C2, 0, 1]]);
  assert.ok(Math.abs(second.history[0].review.cost - 0.15) < 1e-9);
});

test('concludeRound without a review records no verdict and asks for a person', () => {
  // SUT
  const state = concludeRound({ round: 1, implement: true, review: false, commit: C1, base: 'b', implementer: DONE, openTasks: 0, outcome: null, previous: null });
  // Assert
  assert.equal(state.next, 'needs-human');
  assert.equal(state.verdict, null);
  assert.equal(state.history[0].review, null);
});

// The implementer gets only the blocking findings it can fix, and the failed checks.
test('fixInput gives the implementer its findings, blocking first, and the failed checks', () => {
  // Setup
  const state = {
    findings: [design(), minor({ problem: 'm' }), bug({ path: 'a.go', line: 3, problem: 'x' }), bug({ problem: 'y' })],
    failed: [{ name: 'service-test', exit: 1, log: '--- FAIL' }],
    openTasks: 1,
  };
  // SUT
  const input = fixInput(state);
  // Assert
  assert.deepEqual(input.findings.map((f) => [f.id, f.severity, f.problem, f.path ?? null, f.line ?? null]), [[1, 'blocking', 'x', 'a.go', 3], [2, 'blocking', 'y', null, null], [3, 'minor', 'm', null, null]]);
  assert.deepEqual(input.failed_checks, [{ name: 'service-test', log: '--- FAIL' }]);
  assert.equal(input.open_tasks, 1);
});

// When no round is left, minor findings do not keep the run from being complete.
test('ifLast ends complete when only minor findings are left for the implementer', () => {
  // Setup
  const base = { implement: true, review: true, implementer: DONE, openTasks: 0, outcome: outcome() };
  // SUT and Assert
  assert.equal(ifLast({ ...base, findings: [minor()] }), 'complete');
  assert.equal(ifLast({ ...base, findings: [minor(), bug()] }), 'needs-human');
  assert.equal(ifLast({ ...base, findings: [minor()], outcome: outcome([], { missing: 1, incomplete: [NO_JSON] }) }), 'needs-human');
  assert.equal(ifLast({ ...base, findings: [], openTasks: 1 }), 'needs-human');
});

test('parseStatus takes the last STATUS line', () => {
  // SUT and Assert
  assert.equal(parseStatus('STATUS: BLOCKED\n...\nSTATUS: DONE\n'), 'DONE');
  assert.equal(parseStatus('all good'), null);
  assert.equal(parseStatus('status: done'), null);
});

test('countOpenTasks counts unticked task lines only', () => {
  // SUT and Assert
  assert.equal(countOpenTasks('- [x] 1.1 a\n- [ ] 1.2 b\n  - [ ] 1.3 c\ntext - [ ] not a task'), 2);
});

// The report comes from a job that ran agent code: broken stats count as an agent with no step.
test('readAgentReport reads the status from the whole report and survives broken stats', (t) => {
  // Setup
  const dir = mkdtempSync(join(tmpdir(), 'report-'));
  writeFileSync(join(dir, 'stats.json'), 'not json');
  writeFileSync(join(dir, 'final-report.txt'), `STATUS: BLOCKED\n${'line\n'.repeat(100)}`);
  // SUT
  const report = readAgentReport(dir);
  // Assert
  assert.equal(report.status, 'BLOCKED');
  assert.equal(report.steps, 0);
  assert.match(report.report, /^\[\.\.\. cut \.\.\.\]/);
  assert.equal(readAgentReport(join(dir, 'missing')), null);
});
