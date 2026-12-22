// Tests for report-outcome.mjs. Run with: node --test .factory/scripts/

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  redact, cut, fence, parseStats, logSafe, parseStatus, countOpenTasks, failedStep, decideOutcome, renderComment, labelsFor,
} from './report-outcome.mjs';

const base = {
  implementResult: 'success', pushResult: 'success', failed: null,
  agentSteps: 12, status: 'DONE', openTasks: 0, branch: 'change/x',
};

test('redact hides runs of 20 or more token characters and keeps shorter ones', () => {
  assert.equal(redact('key sk-abcdefghijklmnopqrstuvwxyz end'), 'key [redacted] end');
  assert.equal(redact('short_token_19chars'), 'short_token_19chars');
});

test('cut keeps the last lines and marks the cut', () => {
  assert.equal(cut('a\nb\nc', 2, 100), '[... cut ...]\nb\nc');
  assert.equal(cut('a\nb', 2, 100), 'a\nb');
});

test('cut keeps the last characters and marks the cut', () => {
  assert.equal(cut('abcdef', 10, 3), '[... cut ...]\ndef');
});

test('fence uses three backticks for plain text', () => {
  assert.equal(fence('hello'), '```text\nhello\n```');
});

test('fence is longer than any backtick run, so the text cannot close it', () => {
  const block = fence('before\n````\n@someone [link](http://x)');
  assert.ok(block.startsWith('`````text\n'));
  assert.ok(block.endsWith('\n`````'));
});

test('parseStatus takes the last STATUS line', () => {
  assert.equal(parseStatus('STATUS: DONE\n...\nSTATUS: BLOCKED\nwhy'), 'BLOCKED');
  assert.equal(parseStatus('no status here'), null);
  assert.equal(parseStatus('text STATUS: DONE inline'), null);
});

test('countOpenTasks counts unticked task lines only', () => {
  assert.equal(countOpenTasks('- [ ] 1.1\n- [x] 1.2\n  - [ ] 2.1\ntext - [ ] not a task'), 2);
});

test('failedStep names the first failed step of the implement job', () => {
  const jobs = [
    { name: 'push', steps: [{ name: 'Push', conclusion: 'failure' }] },
    { name: 'implement', steps: [{ name: 'a', conclusion: 'success' }, { name: 'make check', conclusion: 'failure' }] },
  ];
  assert.equal(failedStep(jobs), 'make check');
  const timedOut = [{ name: 'implement', steps: [{ name: 'Run the implementer', conclusion: 'failure' }, { name: 'make check', conclusion: 'failure' }] }];
  assert.equal(failedStep(timedOut), 'make check');
  assert.equal(failedStep([]), null);
});

test('outcome DONE when every task is ticked and the agent says DONE', () => {
  assert.equal(decideOutcome(base).label, 'DONE');
});

test('outcome BLOCKED when the agent says so, even with open tasks', () => {
  const o = decideOutcome({ ...base, status: 'BLOCKED', openTasks: 5 });
  assert.equal(o.label, 'BLOCKED');
  assert.match(o.text, /change\/x/);
});

test('outcome INCOMPLETE with open tasks and no BLOCKED', () => {
  const o = decideOutcome({ ...base, status: 'DONE', openTasks: 3 });
  assert.equal(o.label, 'INCOMPLETE');
  assert.match(o.text, /^3 open tasks/);
});

test('outcome UNCLEAR when every task is ticked without STATUS: DONE', () => {
  assert.equal(decideOutcome({ ...base, status: null }).label, 'UNCLEAR');
});

test('outcome FAILED when the job failed before the agent ran', () => {
  const o = decideOutcome({ ...base, implementResult: 'failure', agentSteps: null, failed: 'Load the model catalog' });
  assert.equal(o.label, 'FAILED');
  assert.match(o.text, /Load the model catalog/);
});

test('outcome FAILED when the agent made no model step', () => {
  assert.equal(decideOutcome({ ...base, agentSteps: 0 }).label, 'FAILED');
});

test('outcome CHECKS FAILED names the failed check, and wins over BLOCKED', () => {
  const o = decideOutcome({ ...base, implementResult: 'failure', failed: 'make check', status: 'BLOCKED' });
  assert.equal(o.label, 'CHECKS FAILED');
  assert.match(o.text, /make check/);
});

test('outcome PUSH FAILED when the push job failed', () => {
  assert.equal(decideOutcome({ ...base, pushResult: 'failure' }).label, 'PUSH FAILED');
});

test('outcome CANCELLED when a job was cancelled', () => {
  assert.equal(decideOutcome({ ...base, implementResult: 'cancelled' }).label, 'CANCELLED');
  assert.equal(decideOutcome({ ...base, pushResult: 'cancelled' }).label, 'CANCELLED');
});

const comment = (over = {}) => renderComment({
  outcome: { label: 'BLOCKED', text: 'needs an answer' },
  change: 'x', model: 'opencode/m', runUrl: 'https://github.com/o/r/actions/runs/1', runId: '1',
  pushResult: 'success', openTasks: 4, agentSteps: 11, costUsd: 0.00768538, report: 'STATUS: BLOCKED\nquestion?',
  ...over,
});

test('comment shows outcome, run link, push, open tasks, steps and cost', () => {
  const body = comment();
  assert.match(body, /^### Factory implement `x`: BLOCKED/);
  assert.match(body, /\| Run \| \[1\]\(https:\/\/github\.com\/o\/r\/actions\/runs\/1\) \|/);
  assert.match(body, /\| Commits pushed \| yes \|/);
  assert.match(body, /\| Open tasks \| 4 \|/);
  assert.match(body, /\| Cost \| \$0\.0077 \|/);
});

test('comment puts the agent report in a code block, redacted', () => {
  const body = comment({ report: 'STATUS: BLOCKED\n@owner see [x](http://evil) key abcdefghijklmnopqrstuvwxyz' });
  const block = body.slice(body.indexOf('```text'));
  assert.match(block, /@owner see \[x\]\(http:\/\/evil\) key \[redacted\]/);
  assert.ok(!body.includes('abcdefghijklmnopqrstuvwxyz'));
  // Before the code block, nothing from the report.
  assert.ok(!body.slice(0, body.indexOf('```text')).includes('@owner'));
});

test('comment strips backticks from the model id', () => {
  assert.match(comment({ model: 'a`b' }), /\| Model \| `ab` \|/);
});

test('comment without a report has no report section, and unknown values show as such', () => {
  const body = comment({ report: '', agentSteps: null, costUsd: null, openTasks: null, pushResult: 'skipped' });
  assert.ok(!body.includes('<details'));
  assert.match(body, /\| Commits pushed \| no \|/);
  assert.match(body, /\| Open tasks \| unknown \|/);
  assert.match(body, /\| Agent steps \| - \|/);
});

test('parseStats reads valid stats and turns anything else into empty stats', () => {
  assert.deepEqual(parseStats('{"steps": 3, "cost_usd": 0.1}'), { steps: 3, cost_usd: 0.1 });
  assert.deepEqual(parseStats('::error::not json'), {});
  assert.deepEqual(parseStats('null'), {});
});

test('logSafe keeps an error message on one line without workflow command markers', () => {
  assert.equal(logSafe('a\n::add-mask::x\r\nb'), 'a : :add-mask: :x b');
});

test('the comment keeps the change name and redacts other long tokens', () => {
  // Why: run 51075081822 showed its branch as change/[redacted].
  // Setup
  const report = 'STATUS: DONE\nbranch change/add-resource-read-api, id 0123456789abcdefghijklmn';
  // SUT
  const out = redact(report, ['add-resource-read-api']);
  // Assert
  assert.equal(out, 'STATUS: DONE\nbranch change/add-resource-read-api, id [redacted]');
});

// After DONE the reviewer acts next (Fase 4: the reviewer workflow starts on factory:review).
test('labelsFor hands a DONE run over to review', () => {
  // SUT
  const labels = labelsFor('DONE');
  // Assert
  assert.deepEqual(labels, { remove: ['factory:ready'], add: ['factory:review'] });
});

// Every other outcome needs a person: a question to answer, a failed check, open tasks.
test('labelsFor asks a person to look at every outcome but DONE and CANCELLED', () => {
  // Setup: every label decideOutcome gives but DONE and CANCELLED.
  const outcomes = ['FAILED', 'CHECKS FAILED', 'PUSH FAILED', 'BLOCKED', 'INCOMPLETE', 'UNCLEAR'];
  for (const outcome of outcomes) {
    // SUT
    const labels = labelsFor(outcome);
    // Assert
    assert.deepEqual(labels, { remove: ['factory:ready'], add: ['factory:needs-human'] }, outcome);
  }
});

// A person cancelled the run and decides what comes next; factory:ready still goes, so that
// adding it again starts a new run.
test('labelsFor only removes factory:ready after a cancelled run', () => {
  // SUT
  const labels = labelsFor('CANCELLED');
  // Assert
  assert.deepEqual(labels, { remove: ['factory:ready'], add: [] });
});
