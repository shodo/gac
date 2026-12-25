// Tests for prepare-verification.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { readPassReviews, numberedFindings } from './prepare-verification.mjs';

const message = (review) => `\`\`\`json\n${JSON.stringify(review)}\n\`\`\``;
const finding = (problem, extra = {}) => ({ category: 'bug', problem, ...extra });

// The verdicts point at findings by number: the numbering must be the conclude job's merge order.
test('numberedFindings numbers the merged findings in pass order, duplicates dropped', () => {
  // Setup
  const reviews = {
    tests: { message: message({ verdict: 'request_changes', findings: [finding('t', { category: 'test-useless', path: 'a_test.go', line: 3 })] }) },
    code: { message: message({ verdict: 'request_changes', findings: [finding('c')] }) },
    concurrency: { message: message({ verdict: 'request_changes', findings: [finding('dup', { category: 'test-useless', path: 'a_test.go', line: 3 })] }) },
  };
  // SUT
  const numbered = numberedFindings(reviews, ['code', 'concurrency', 'tests']);
  // Assert
  assert.deepEqual(numbered.map((f) => [f.id, f.pass, f.problem]), [[1, 'code', 'c'], [2, 'concurrency', 'dup']]);
});

test('readPassReviews reads each pass directory and skips unreadable files', (t) => {
  // Setup
  const dir = mkdtempSync(join(tmpdir(), 'prepare-verification-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  mkdirSync(join(dir, 'reviewer-report-code'));
  writeFileSync(join(dir, 'reviewer-report-code', 'review.json'), '{"message":"m"}');
  mkdirSync(join(dir, 'reviewer-report-tests'));
  writeFileSync(join(dir, 'reviewer-report-tests', 'review.json'), 'not json');
  // SUT
  const reviews = readPassReviews(dir, ['code', 'tests']);
  // Assert
  assert.deepEqual(Object.keys(reviews), ['code']);
});

// download-artifact extracts a lone artifact matched by a pattern without its directory: the
// fixes pass of a later round, alone, lands there.
test('readPassReviews finds the review of a lone pass extracted without its directory', (t) => {
  // Setup
  const dir = mkdtempSync(join(tmpdir(), 'prepare-verification-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  writeFileSync(join(dir, 'review.json'), '{"message":"lone"}');
  // SUT
  const lone = readPassReviews(dir, ['fixes'], 'reviewer-r2-');
  const several = readPassReviews(dir, ['concurrency', 'fixes'], 'reviewer-r2-');
  // Assert
  assert.deepEqual(lone, { fixes: { message: 'lone' } });
  // With several passes each artifact has its directory: a file outside them belongs to none.
  assert.deepEqual(several, {});
});
