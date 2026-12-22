// Tests for summarize-agent-run.mjs and lib/text.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseEvents, summarize, safeText, renderSummary, reportFiles } from './summarize-agent-run.mjs';
import { containsKey } from './lib/text.mjs';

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
