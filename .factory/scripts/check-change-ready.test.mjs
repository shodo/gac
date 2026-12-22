// Tests for check-change-ready.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { isArchived, openTasks, openTasksProblem, titleFor } from './check-change-ready.mjs';

// Only unticked boxes count, nested or not; their continuation lines are not tasks.
test('openTasks lists the first line of every unticked task', () => {
  // Setup: ticked, unticked and nested tasks, with continuation lines and prose.
  const tasks = [
    '# Tasks',
    '- [x] 1.1 Done',
    '- [ ] 1.2 Open, on',
    '  two lines',
    '- [X] 1.3 Done, capital X',
    '  - [ ] 1.3.1 Open, nested',
    'Text with - [ ] inside is not a task',
  ].join('\n');
  // SUT
  const open = openTasks(tasks);
  // Assert
  assert.deepEqual(open, ['- [ ] 1.2 Open, on', '- [ ] 1.3.1 Open, nested']);
});

// A change with every task ticked is ready.
test('openTasks finds nothing when every task is ticked', () => {
  // SUT
  const open = openTasks('- [x] 1.1 a\n- [x] 1.2 b\n');
  // Assert
  assert.deepEqual(open, []);
});

// The title becomes the squash commit on main: a conventional feat with the name in words.
test('titleFor makes a feat title from the change name', () => {
  // SUT
  const title = titleFor('add-resource-write-api');
  // Assert
  assert.equal(title, 'feat: add resource write api');
});

// The comment shows the open tasks in a code block, and lists at most 20 of them.
test('openTasksProblem lists at most 20 open tasks in a code block', () => {
  // Setup: 25 open tasks.
  const tasks = Array.from({ length: 25 }, (_, i) => `- [ ] 1.${i + 1} task`);
  // SUT
  const text = openTasksProblem(tasks);
  // Assert
  assert.ok(text.startsWith('25 open tasks in `tasks.md`'));
  assert.ok(text.includes('```text\n- [ ] 1.1 task'));
  assert.ok(text.includes('- [ ] 1.20 task\n... and 5 more'));
  assert.ok(!text.includes('1.21 task'));
});

// A second factory:archive must recognise the archive the first one made, by its dated name.
test('isArchived finds the dated archive of the change', () => {
  // Setup: the archive directory after two changes, one with a name that contains the other.
  const entries = ['2026-12-20-add-service-skeleton', '2026-12-22-add-resource-write-api-v2', '2026-12-22-add-resource-write-api'];
  // SUT + Assert
  assert.equal(isArchived('add-resource-write-api', entries), true);
  assert.equal(isArchived('add-resource-read-api', entries), false);
});

// Only the exact name after the date counts: a longer name, or a name without a date, is another
// change.
test('isArchived ignores other changes and undated entries', () => {
  // SUT + Assert
  assert.equal(isArchived('add-resource', ['2026-12-22-add-resource-write-api']), false);
  assert.equal(isArchived('add-x', ['add-x', 'x-add-x']), false);
});
