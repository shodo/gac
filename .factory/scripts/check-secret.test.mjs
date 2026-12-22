// Tests for check-secret.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { containsSecret } from './check-secret.mjs';
import { newRepo } from './testing/repo.mjs';

const SECRET = 'sk-test-0123456789abcdefghijklmnop';

// Whether check-secret finds SECRET after `work` adds a commit to a repository without it.
function foundAfter(t, work) {
  // Setup
  const repo = newRepo(t);
  repo.write({ 'a.go': 'package a\n' });
  const base = repo.commit('base');
  const message = work(repo) ?? 'agent';
  const head = repo.commit(message);
  // SUT
  return containsSecret({ secret: SECRET, base, head, cwd: repo.dir });
}

test('commits without the key pass', (t) => {
  const found = foundAfter(t, (repo) => { repo.write({ 'b.go': 'package a\n' }); });
  // Assert
  assert.equal(found, false);
});

test('the key in a text file is found', (t) => {
  const found = foundAfter(t, (repo) => { repo.write({ 'config.go': `package a\n\nconst k = "${SECRET}"\n` }); });
  // Assert
  assert.equal(found, true);
});

test('the key in a binary file is found', (t) => {
  // Why: a diff would show only "Binary files differ"; the check reads raw objects.
  const found = foundAfter(t, (repo) => {
    repo.write({ 'blob.bin': Buffer.concat([Buffer.from([0, 255, 0]), Buffer.from(SECRET), Buffer.from([0])]) });
  });
  // Assert
  assert.equal(found, true);
});

test('the key base64-encoded is found', (t) => {
  const found = foundAfter(t, (repo) => { repo.write({ 'data.txt': Buffer.from(SECRET).toString('base64') }); });
  // Assert
  assert.equal(found, true);
});

test('the key in a commit message is found', (t) => {
  const found = foundAfter(t, () => `feat: add things ${SECRET}`);
  // Assert
  assert.equal(found, true);
});

test('the key only in a commit before base is not this run’s leak', (t) => {
  // Setup: the key was already on the branch before the agent ran (a separate, human problem).
  const repo = newRepo(t);
  repo.write({ 'old.txt': SECRET });
  const base = repo.commit('old');
  repo.write({ 'b.go': 'package a\n' });
  const head = repo.commit('agent');
  // SUT
  const found = containsSecret({ secret: SECRET, base, head, cwd: repo.dir });
  // Assert
  assert.equal(found, false);
});

test('no new commits pass', (t) => {
  // Setup
  const repo = newRepo(t);
  repo.write({ 'a.go': 'package a\n' });
  const base = repo.commit('base');
  // SUT
  const found = containsSecret({ secret: SECRET, base, head: base, cwd: repo.dir });
  // Assert
  assert.equal(found, false);
});

test('an unknown commit throws, so the check fails closed', (t) => {
  // Setup
  const repo = newRepo(t);
  const base = repo.commit('base');
  // SUT + Assert
  assert.throws(() => containsSecret({ secret: SECRET, base, head: 'f'.repeat(40), cwd: repo.dir }));
});
