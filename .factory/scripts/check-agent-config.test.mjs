// Tests for check-agent-config.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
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
