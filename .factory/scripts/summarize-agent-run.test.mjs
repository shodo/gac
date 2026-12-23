// Tests for summarize-agent-run.mjs and lib/text.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseEvents, summarize, safeText, renderSummary, reportFiles, summarizeTimes, unionLength, renderTimes } from './summarize-agent-run.mjs';
import { containsKey, wrap } from './lib/text.mjs';

const KEY = 'sk-zen-0123456789abcdefghijKLMN';

// OpenCode's events, in the shape opencode run --format json writes them.
const step = (input, output, cost) => ({ type: 'step_finish', part: { tokens: { input, output, reasoning: 1, cache: { read: 10 } }, cost } });
const tool = (name) => ({ type: 'tool_use', part: { tool: name } });
const text = (t) => ({ type: 'text', part: { text: t } });
const error = (type, status, message) => ({ type: 'error', error: { type, status, data: { message } } });
const jsonl = (...events) => events.map((e) => JSON.stringify(e)).join('\n');

test('parseEvents skips blank and half-written lines', () => {
  // Setup: a run cut short leaves its last line unfinished.
  const input = `${jsonl(tool('bash'), text('hi'))}\n\nnot json\n{"type":"te`;
  // SUT
  const events = parseEvents(input);
  // Assert
  assert.deepEqual(events.map((e) => e.type), ['tool_use', 'text']);
});

test('summarize counts steps, tools, tokens and cost', () => {
  // Setup
  const events = [tool('bash'), tool('edit'), tool('bash'), step(100, 20, 0.01), step(50, 5, 0.002)];
  // SUT
  const s = summarize(events);
  // Assert
  assert.equal(s.steps, 2);
  assert.deepEqual(s.tools, [['bash', 2], ['edit', 1]]);
  assert.deepEqual(s.tokens, { input: 150, cacheRead: 20, output: 27 });
  assert.ok(Math.abs(s.costUsd - 0.012) < 1e-12);
});

test('summarize treats missing or non-numeric fields as zero', () => {
  // Setup: fields the agent's run could leave out or garble.
  const events = [{ type: 'step_finish' }, { type: 'step_finish', part: { cost: 'free', tokens: { input: null } } }];
  // SUT
  const s = summarize(events);
  // Assert
  assert.equal(s.steps, 2);
  assert.deepEqual(s.tokens, { input: 0, cacheRead: 0, output: 0 });
  assert.equal(s.costUsd, 0);
});

test('summarize keeps all the text for the summary and the last message for the report', () => {
  // SUT
  const s = summarize([text('working'), tool('bash'), text('STATUS: DONE\nall committed')]);
  // Assert
  assert.equal(s.allText, 'working\nSTATUS: DONE\nall committed');
  assert.equal(s.lastText, 'STATUS: DONE\nall committed');
});

test('containsKey finds the key raw, base64-encoded or split by punctuation', () => {
  // Setup
  const split = KEY.match(/.{1,4}/g).join(' - ');
  // SUT + Assert
  assert.equal(containsKey(`key: ${KEY}`, KEY), true);
  assert.equal(containsKey(Buffer.from(KEY).toString('base64'), KEY), true);
  assert.equal(containsKey(split, KEY), true);
  assert.equal(containsKey('nothing secret here', KEY), false);
  assert.equal(containsKey(`key: ${KEY}`, ''), false);
});

test('safeText leaves out text with the key and redacts long tokens in the rest', () => {
  // Why: redaction alone misses a key split by spaces, so such text is dropped entirely.
  // SUT + Assert
  assert.equal(safeText(KEY.split('').join(' '), KEY), '[report left out: it contained the API key]');
  assert.equal(safeText('id 0123456789abcdefghijklmn ok', KEY), 'id [redacted] ok');
});

test('the report files hold the last message and the stats, never the key', () => {
  // Setup
  const s = summarize([text(`STATUS: BLOCKED\nused ${KEY}`), step(1, 1, 0.5)]);
  // SUT
  const files = reportFiles({ summary: s, key: KEY });
  // Assert
  assert.equal(files['final-report.txt'], '[report left out: it contained the API key]');
  assert.deepEqual(JSON.parse(files['stats.json']), { steps: 1, cost_usd: 0.5 });
});

test('the summary puts the agent text in a fence it cannot close', () => {
  // Setup: text that tries to end the code block and add markdown of its own.
  const s = summarize([text('```\n# fake heading\n@someone ::error::x'), step(1, 1, 0)]);
  // SUT
  const md = renderSummary({ change: 'add-x', model: 'opencode/m', summary: s, key: KEY });
  // Assert
  assert.ok(md.includes('````text\n```\n# fake heading\n@someone ::error::x\n````'));
});

test('error messages are shown only when the agent never made a step', () => {
  // Why: once the agent runs, provider errors can quote its text.
  // Setup
  const failedEarly = summarize([error('APIError', 401, 'invalid key')]);
  const failedLater = summarize([step(1, 1, 0), error('APIError', 500, 'quoting the agent')]);
  // SUT
  const early = renderSummary({ change: 'add-x', model: 'm', summary: failedEarly, key: KEY });
  const later = renderSummary({ change: 'add-x', model: 'm', summary: failedLater, key: KEY });
  // Assert
  assert.ok(early.includes('APIError (status 401)\ninvalid key'));
  assert.ok(later.includes('APIError (status 500)'));
  assert.ok(!later.includes('quoting the agent'));
});

test('the change name is not redacted, even when it is 20 characters or longer', () => {
  // Why: run 51075081822 reported its branch as change/[redacted] (add-resource-read-api).
  // Setup
  const change = 'add-resource-read-api';
  const s = summarize([text(`STATUS: DONE\nCommitted on change/${change}, token 0123456789abcdefghijklmn`)]);
  // SUT
  const files = reportFiles({ summary: s, key: KEY, change });
  // Assert
  assert.equal(files['final-report.txt'], `STATUS: DONE\nCommitted on change/${change}, token [redacted]`);
});

test('a kept change name does not let the key through', () => {
  // Setup
  const s = summarize([text(`change add-resource-read-api ${KEY}`)]);
  // SUT
  const files = reportFiles({ summary: s, key: KEY, change: 'add-resource-read-api' });
  // Assert
  assert.equal(files['final-report.txt'], '[report left out: it contained the API key]');
});

// A tool call that ran from `start` to `end` (milliseconds), as opencode run --format json writes it.
const timedTool = (name, start, end, command) => ({
  type: 'tool_use',
  timestamp: end,
  part: { tool: name, state: { status: 'completed', input: command ? { command } : {}, time: { start, end } } },
});
const at = (type, timestamp) => ({ type, timestamp, part: {} });

test('summarizeTimes splits the run between the model and the tools', () => {
  // Setup: a 100 s run with 30 s of tools.
  const events = [
    at('step_start', 1_000),
    timedTool('read', 5_000, 10_000),
    timedTool('bash', 20_000, 45_000, 'make check'),
    at('step_finish', 101_000),
  ];
  // SUT
  const times = summarizeTimes(events);
  // Assert
  assert.equal(times.totalMs, 100_000);
  assert.equal(times.toolsMs, 30_000);
  assert.equal(times.modelMs, 70_000);
});

test('summarizeTimes counts tools that overlap only once', () => {
  // Why: tools can run side by side; summing them would make tools longer than the run.
  // Setup: two calls of 10 s that overlap by 5 s.
  const events = [timedTool('read', 0 + 1, 10_001), timedTool('grep', 5_001, 15_001)];
  // SUT
  const times = summarizeTimes(events);
  // Assert
  assert.equal(times.toolsMs, 15_000);
  assert.equal(unionLength([{ start: 0, end: 10 }, { start: 5, end: 15 }, { start: 20, end: 25 }]), 20);
});

test('summarizeTimes groups bash commands by their first two words, slowest first', () => {
  // Setup: three verifications and one git call.
  const events = [
    timedTool('bash', 1_000, 61_000, 'make check'),
    timedTool('bash', 70_000, 100_000, 'make  check'),
    timedTool('bash', 110_000, 120_000, 'make service-test'),
    timedTool('bash', 130_000, 131_000, 'git commit -m "feat: x"'),
  ];
  // SUT
  const times = summarizeTimes(events);
  // Assert
  assert.deepEqual(times.byCommand, [
    { name: 'make check', calls: 2, ms: 90_000 },
    { name: 'make service-test', calls: 1, ms: 10_000 },
    { name: 'git commit', calls: 1, ms: 1_000 },
  ]);
  assert.deepEqual(times.byTool, [{ name: 'bash', calls: 4, ms: 101_000 }]);
});

test('summarizeTimes leaves out tool calls without times', () => {
  // Setup: a call with no state.time, and one whose end comes before its start.
  const events = [tool('read'), timedTool('edit', 5_000, 1_000)];
  // SUT
  const times = summarizeTimes(events);
  // Assert
  assert.equal(times.toolsMs, 0);
  assert.deepEqual(times.byTool, []);
});

test('the time section redacts long tokens in command words', () => {
  // Setup: a command whose first words carry a long token.
  const times = summarizeTimes([timedTool('bash', 1_000, 2_000, 'echo 0123456789abcdefghijklmn')]);
  // SUT
  const out = renderTimes(times, KEY);
  // Assert
  assert.ok(out.includes('echo [redacted]'));
  assert.ok(!out.includes('0123456789abcdefghijklmn'));
});

// A finding's prose sits in a code block, which GitHub does not wrap.
test('wrap breaks long lines at spaces and indents under a label', () => {
  // Setup
  const line = `Problem: ${'word '.repeat(30).trim()}`;
  // SUT
  const wrapped = wrap(line, 40);
  // Assert
  const lines = wrapped.split('\n');
  assert.ok(lines.every((l) => l.length <= 40), wrapped);
  assert.ok(lines.slice(1).every((l) => l.startsWith('         word')), wrapped);
  assert.equal(wrapped.replace(/\s+/g, ' '), line);
});

test('wrap leaves short lines and over-long words alone', () => {
  // SUT and Assert
  assert.equal(wrap('short\nlines', 40), 'short\nlines');
  assert.equal(wrap('x'.repeat(60), 40), 'x'.repeat(60));
});
