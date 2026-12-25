// Tests for collect-review.mjs and lib/public-tokens.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { tail, checkResult, reviewFile, answerCheck } from './collect-review.mjs';
import { publicTokens } from './lib/public-tokens.mjs';
import { newRepo } from './testing/repo.mjs';

const KEY = 'zen-key-0123456789abcdefghijklmnop';

function tempDir(t) {
  const dir = mkdtempSync(join(tmpdir(), 'collect-review-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return dir;
}

test('tail keeps the last lines and characters of a log', () => {
  // SUT and Assert
  assert.equal(tail('a\nb\nc', 2, 100), 'b\nc');
  assert.equal(tail('abcdef', 10, 3), 'def');
});

test('checkResult reads the exit code and the log, and marks a check that did not run', (t) => {
  // Setup
  const dir = tempDir(t);
  writeFileSync(join(dir, 'service-test.exit'), '2\n');
  writeFileSync(join(dir, 'service-test.log'), '--- FAIL: TestStore\n');
  // SUT
  const ran = checkResult(dir, 'service-test');
  const missing = checkResult(dir, 'make-check');
  // Assert
  assert.deepEqual(ran, { name: 'service-test', exit: 2, log: '--- FAIL: TestStore\n' });
  assert.deepEqual(missing, { name: 'make-check', exit: null, log: '' });
});

// review.json is a public artifact: no key, no token-like word except the public ones.
test('reviewFile redacts the message and the logs, and leaves out a message with the key', () => {
  // Setup
  const summary = { steps: 3, costUsd: 0.01, lastText: 'TestAttributesRejectTooMany and secretlookingtoken1234567890' };
  const checks = [{ name: 'service-test', exit: 1, log: `env ${KEY}` }];
  // SUT
  const file = reviewFile({ summary, checks, key: KEY, keep: new Set(['TestAttributesRejectTooMany']) });
  const withKey = reviewFile({ summary: { ...summary, lastText: `here: ${KEY}` }, checks: [], key: KEY, keep: new Set() });
  // Assert
  assert.equal(file.message, 'TestAttributesRejectTooMany and [redacted]');
  assert.equal(file.checks[0].log, '[left out: it contained the API key]');
  assert.equal(withKey.message, '[left out: it contained the API key]');
});

// The long words of tracked files are public; those of untracked files are not.
test('publicTokens collects the long words of tracked files and paths only', (t) => {
  // Setup
  const repo = newRepo(t);
  repo.write({ 'internal/resource_repository_db_test.go': 'func TestAttributesRejectTooMany() {}\n' });
  repo.commit();
  repo.write({ 'untracked.txt': 'secretlookingtoken1234567890\n' });
  // SUT
  const tokens = publicTokens(repo.dir);
  // Assert
  assert.ok(tokens.has('TestAttributesRejectTooMany'));
  assert.ok(tokens.has('resource_repository_db_test'));
  assert.ok(!tokens.has('secretlookingtoken1234567890'));
});

// The answer is checked as the conclude job will read it; the session to continue is only an id of
// the expected form, so the workflow can ask the agent once to send its answer again.
test('answerCheck says whether the review can be read and which session to continue', () => {
  // Setup
  const valid = { message: '```json\n{"verdict":"approve","summary":"s","examined":[],"findings":[]}\n```' };
  const broken = { message: '```json\n{"verdict":"request_changes","findings":[{"problem":"p"\n"fix":"f"}]}\n```' };
  const events = [{ type: 'step_start', sessionID: 'ses_abc123' }, { type: 'text', sessionID: 'ses_abc123' }];
  // SUT
  const ok = answerCheck(valid, events);
  const bad = answerCheck(broken, events);
  const forged = answerCheck(broken, [{ type: 'text', sessionID: 'ses_x; rm -rf /' }]);
  // Assert
  assert.deepEqual(ok, { readable: true, error: '', session: 'ses_abc123' });
  assert.deepEqual(bad, { readable: false, error: 'the final message holds no valid JSON', session: 'ses_abc123' });
  assert.equal(forged.session, '');
});
