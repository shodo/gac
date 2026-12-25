// Tests for review-passes.mjs and lib/review-passes.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { layerOf, decidePasses, knownPasses } from './lib/review-passes.mjs';
import { passesAfter } from './review-passes.mjs';

test('layerOf puts each production file in its layer and leaves tests and documents out', () => {
  // Setup
  const cases = [
    ['internal/authz/domain/attribute_value.go', 'domain'],
    ['internal/authz/app/set_attributes.go', 'app'],
    ['internal/authz/infra/postgres/repo.go', 'persistence'],
    ['internal/platform/postgres/pool.go', 'persistence'],
    ['migrations/00003_create.sql', 'persistence'],
    ['internal/authz/http/handler.go', 'api'],
    ['cmd/gac/main.go', 'api'],
    ['internal/platform/config/config.go', 'code'],
    ['Dockerfile', 'code'],
    ['internal/authz/domain/attribute_value_test.go', null],
    ['service-tests/attributes_test.go', null],
    ['openspec/changes/x/design.md', null],
    ['README.md', null],
  ];
  for (const [path, layer] of cases) {
    // SUT and Assert
    assert.equal(layerOf(path), layer, path);
  }
});

// A layer pass costs an agent: it runs only when the change touches its layer.
test('decidePasses runs the layer passes of the touched layers and always spec, concurrency, tests', () => {
  // SUT
  const passes = decidePasses([
    'internal/authz/domain/a.go',
    'internal/authz/domain/a_test.go',
    'internal/authz/infra/postgres/r.go',
    'migrations/0001.sql',
    'openspec/changes/x/tasks.md',
  ]);
  // Assert
  assert.deepEqual(passes, ['spec', 'domain', 'persistence', 'concurrency', 'tests']);
});

test('decidePasses with only tests and documents runs the passes that always run', () => {
  // SUT and Assert
  assert.deepEqual(decidePasses(['internal/authz/domain/a_test.go', 'openspec/changes/x/specs/s.md']), ['spec', 'concurrency', 'tests']);
});

test('knownPasses keeps known names in order, once', () => {
  // SUT and Assert
  assert.deepEqual(knownPasses(['tests', 'evil', 'spec', 'tests']), ['spec', 'tests']);
  assert.deepEqual(knownPasses('spec'), []);
});

test('passesAfter takes the passes the round before chose, known ones only, the fixes pass at least', () => {
  // SUT and Assert
  assert.deepEqual(passesAfter({ nextPasses: ['fixes', 'concurrency'] }), ['concurrency', 'fixes']);
  assert.deepEqual(passesAfter({ nextPasses: ['concurrency'] }), ['concurrency']);
  assert.deepEqual(passesAfter({ nextPasses: ['$(evil)'] }), ['fixes']);
  assert.deepEqual(passesAfter({}), ['fixes']);
});
