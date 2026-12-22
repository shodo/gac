// Tests for check-change-archived.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { checkArchived } from './check-change-archived.mjs';

// A repository with the given directories under openspec/changes/ and openspec/changes/archive/.
const repo = ({ open = [], archived = [] }) => ({
  isDir: (path) => open.some((name) => path === `openspec/changes/${name}`),
  archived,
});

test('a branch that is not change/<name> passes', () => {
  // Setup
  const input = { headRef: 'chore/linter', ...repo({ open: ['x'] }) };
  // SUT
  const verdict = checkArchived(input);
  // Assert
  assert.equal(verdict.ok, true);
});

test('a change still in openspec/changes/ fails and says to run openspec archive', () => {
  // Setup
  const input = { headRef: 'change/add-x', ...repo({ open: ['add-x'] }) };
  // SUT
  const verdict = checkArchived(input);
  // Assert
  assert.equal(verdict.ok, false);
  assert.match(verdict.message, /openspec archive add-x/);
});

test('an archived change passes', () => {
  // Setup
  const input = { headRef: 'change/add-x', ...repo({ archived: ['2026-12-20-other', '2026-12-22-add-x'] }) };
  // SUT
  const verdict = checkArchived(input);
  // Assert
  assert.equal(verdict.ok, true);
});

test('an archived change with a longer name that ends the same does not count', () => {
  // Setup: "re-add-x" archived must not satisfy "add-x".
  const input = { headRef: 'change/add-x', ...repo({ archived: ['2026-12-22-re-add-x'] }) };
  // SUT
  const verdict = checkArchived(input);
  // Assert
  assert.equal(verdict.ok, false);
  assert.match(verdict.message, /no change named add-x/);
});

test('a change branch with no change at all fails', () => {
  // Setup
  const input = { headRef: 'change/missing', ...repo({}) };
  // SUT
  const verdict = checkArchived(input);
  // Assert
  assert.equal(verdict.ok, false);
  assert.match(verdict.message, /no change named missing/);
});

test('an invalid change name fails before it is used in a path', () => {
  // Setup: a path traversal attempt; isDir would throw if it were called.
  const input = { headRef: 'change/../../etc', isDir: () => { throw new Error('isDir called'); }, archived: [] };
  // SUT
  const verdict = checkArchived(input);
  // Assert
  assert.equal(verdict.ok, false);
  assert.match(verdict.message, /invalid change name/);
});

test('a missing head ref passes as a non-change branch', () => {
  // Setup: on push to main there is no pull request branch.
  const input = { headRef: undefined, ...repo({}) };
  // SUT
  const verdict = checkArchived(input);
  // Assert
  assert.equal(verdict.ok, true);
});
