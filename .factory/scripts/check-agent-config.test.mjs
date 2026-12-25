// Tests for check-agent-config.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import { symlinkSync } from 'node:fs';
import { join } from 'node:path';
import assert from 'node:assert/strict';
import { agentConfigFiles } from './check-agent-config.mjs';
import { newRepo } from './testing/repo.mjs';

// OpenCode loads its project config at any level of the checkout: every copy must be found.
test('agentConfigFiles finds OpenCode and Claude configuration at any level', (t) => {
  // Setup
  const repo = newRepo(t);
  repo.write({
    'opencode.jsonc': '{}',
    'internal/.opencode/plugin/x.ts': 'x',
    '.claude/settings.json': '{}',
    'internal/opencode.go': 'package internal\n',
    'README.md': 'opencode.json\n',
  });
  repo.commit();
  // SUT
  const found = agentConfigFiles(repo.dir);
  // Assert
  assert.deepEqual(found.sort(), ['.claude/settings.json', 'internal/.opencode/plugin/x.ts', 'opencode.jsonc']);
});

test('agentConfigFiles finds nothing in a checkout without agent configuration', (t) => {
  // Setup
  const repo = newRepo(t);
  repo.write({ 'internal/a.go': 'package a\n' });
  repo.commit();
  // SUT and Assert
  assert.deepEqual(agentConfigFiles(repo.dir), []);
});

// A symlink is one tracked entry, with no path below it: it must be found by its own name.
test('agentConfigFiles finds a symlink named .opencode', (t) => {
  // Setup
  const repo = newRepo(t);
  repo.write({ 'elsewhere/plugin/x.ts': 'x' });
  symlinkSync('elsewhere', join(repo.dir, '.opencode'));
  repo.commit();
  // SUT and Assert
  assert.deepEqual(agentConfigFiles(repo.dir), ['.opencode']);
});
