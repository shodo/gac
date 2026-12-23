// Tests for ci-scope.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { decideScope } from './ci-scope.mjs';

const SCRIPT = ['.factory/scripts/report-outcome.mjs'];
const CODE = ['internal/authz/app/get_resource.go'];

// After a merge, main gets every check: it is where a broken main shows up.
test('decideScope runs every check on push to main, without change-archived', () => {
  // SUT
  const scope = decideScope({ event: 'push', headRef: '', archived: false, changedFiles: [] });
  // Assert
  assert.deepEqual(scope, { check: true, serviceTest: true, factoryScripts: true, changeArchived: false });
});

// Before the archive the agents are still looping: only change-archived runs, and it blocks.
test('decideScope skips the heavy checks on a change that is not archived', () => {
  // SUT
  const scope = decideScope({ event: 'pull_request', headRef: 'change/add-x', archived: false, changedFiles: CODE });
  // Assert
  assert.deepEqual(scope, { check: false, serviceTest: false, factoryScripts: false, changeArchived: true });
});

// The archive commit is the end: the checks that count run on it.
test('decideScope runs check and service-test on an archived change', () => {
  // SUT
  const scope = decideScope({ event: 'pull_request', headRef: 'change/add-x', archived: true, changedFiles: CODE });
  // Assert
  assert.deepEqual(scope, { check: true, serviceTest: true, factoryScripts: false, changeArchived: true });
});

// A change should never touch the scripts, but if it does, their tests run once it is archived.
test('decideScope runs factory-scripts on an archived change that touches the scripts', () => {
  // SUT
  const scope = decideScope({ event: 'pull_request', headRef: 'change/add-x', archived: true, changedFiles: SCRIPT });
  // Assert
  assert.equal(scope.factoryScripts, true);
});

// Other pull requests: lint and unit tests always, service tests never, script tests when the
// scripts change (a prompt or a workflow under .factory/ is not a script).
test('decideScope runs check but not service-test on another pull request', () => {
  // SUT
  const scope = decideScope({
    event: 'pull_request', headRef: 'docs/x', archived: true,
    changedFiles: ['.factory/prompts/implementer.md', 'AGENTS.md'],
  });
  // Assert
  assert.deepEqual(scope, { check: true, serviceTest: false, factoryScripts: false, changeArchived: false });
});

test('decideScope runs factory-scripts on another pull request that touches the scripts', () => {
  // SUT
  const scope = decideScope({ event: 'pull_request', headRef: 'chore/x', archived: true, changedFiles: SCRIPT });
  // Assert
  assert.equal(scope.factoryScripts, true);
});

// The prefix must be the whole first segment: changes/x or xchange/y are not change branches.
test('decideScope treats only change/<name> as a change branch', () => {
  for (const headRef of ['changes/add-x', 'xchange/add-x', 'chore/change/add-x']) {
    // SUT
    const scope = decideScope({ event: 'pull_request', headRef, archived: false, changedFiles: CODE });
    // Assert
    assert.equal(scope.changeArchived, false, headRef);
    assert.equal(scope.check, true, headRef);
  }
});
