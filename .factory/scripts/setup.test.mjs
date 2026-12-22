// Tests for check-change-name.mjs and load-model-catalog.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { branchFor, resolveChange } from './check-change-name.mjs';
import { catalogLines, printable, nearMatches } from './load-model-catalog.mjs';

test('branchFor accepts kebab-case names and gives their branch', () => {
  // SUT + Assert
  assert.equal(branchFor('add-resource-persistence'), 'change/add-resource-persistence');
  assert.equal(branchFor('v2'), 'change/v2');
});

test('branchFor rejects names that could escape a path or a ref', () => {
  // Setup: names that are not plain kebab-case.
  const invalid = ['', '../x', 'a/b', 'Add-x', 'a--b', '-a', 'a-', 'a b', 'a\nb', 'a::b', undefined];
  // SUT + Assert
  for (const name of invalid) assert.equal(branchFor(name), null, JSON.stringify(name));
});

// A manual run names the change in its input.
test('resolveChange takes a manual run\'s change from its input', () => {
  // SUT
  const result = resolveChange({ event: 'workflow_dispatch', change: 'add-x', repo: 'o/gac' });
  // Assert
  assert.deepEqual(result, { change: 'add-x', branch: 'change/add-x' });
});

// A label run takes the change from the pull request's branch.
test('resolveChange takes a label run\'s change from the change/<name> branch', () => {
  // SUT
  const result = resolveChange({ event: 'pull_request_target', headRef: 'change/add-x', headRepo: 'o/gac', repo: 'o/gac' });
  // Assert
  assert.deepEqual(result, { change: 'add-x', branch: 'change/add-x' });
});

// The run has the factory's secrets: a branch from a fork must never get them, even if named
// change/<name>.
test('resolveChange refuses a pull request from a fork', () => {
  // SUT
  const result = resolveChange({ event: 'pull_request_target', headRef: 'change/add-x', headRepo: 'fork/gac', repo: 'o/gac' });
  // Assert
  assert.match(result.error, /another repository/);
});

// Only change/<name> branches hold a change; a valid name after another prefix is not one.
test('resolveChange refuses a label run on a branch that is not change/<name>', () => {
  // Setup: branches outside change/, or with an invalid name after it.
  const refs = ['chore/add-x', 'add-x', 'change/', 'change/Add-X', 'change/a/b', 'change/../x', undefined];
  for (const headRef of refs) {
    // SUT
    const result = resolveChange({ event: 'pull_request_target', headRef, headRepo: 'o/gac', repo: 'o/gac' });
    // Assert
    assert.ok(result.error, JSON.stringify(headRef));
  }
});

// Any other trigger means the workflow's `on:` changed without this script.
test('resolveChange refuses an unexpected event', () => {
  // SUT
  const result = resolveChange({ event: 'pull_request', headRef: 'change/add-x', headRepo: 'o/gac', repo: 'o/gac' });
  // Assert
  assert.match(result.error, /unexpected event/);
});

test('catalogLines removes colour codes, spaces and blank lines', () => {
  // Setup: opencode models output as a terminal would show it.
  const output = '\x1b[32m  opencode/deepseek-v4.1-flash \x1b[0m\r\n\n  opencode/free-model\n';
  // SUT
  const lines = catalogLines(output);
  // Assert
  assert.deepEqual(lines, ['opencode/deepseek-v4.1-flash', 'opencode/free-model']);
});

test('printable redacts long tokens, cuts and disarms workflow commands', () => {
  // Setup: an error line that quotes a token and starts like a workflow command.
  const line = `::add-mask::auth failed for sk-0123456789abcdefghijklmn ${'x '.repeat(150)}`;
  // SUT
  const out = printable(line);
  // Assert
  assert.ok(out.startsWith(': :add-mask: :auth failed for [redacted]'));
  assert.equal(out.length, 200);
});

test('nearMatches finds the model under another provider and shows hidden characters', () => {
  // Setup: the model listed with a different provider, and with a trailing zero-width space.
  const lines = ['zen/deepseek-v4.1-flash', 'opencode/deepseek-v4.1-flash\u200b', 'opencode/other'];
  // SUT
  const near = nearMatches(lines, 'opencode/deepseek-v4.1-flash');
  // Assert
  assert.deepEqual(near, ['"zen/deepseek-v4.1-flash"', '"opencode/deepseek-v4.1-flash\\u{200b}"']);
});
