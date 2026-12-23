// Tests for check-protected.mjs and lib/rules.mjs. Run with: node --test '.factory/scripts/*.test.mjs'

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { checkProtected } from './check-protected.mjs';
import { isProtected, untick } from './lib/rules.mjs';
import { newRepo } from './testing/repo.mjs';

const CHANGE = 'add-x';
const TASKS = `openspec/changes/${CHANGE}/tasks.md`;
const TASKS_TEXT = '## 1. Group\n\n- [ ] 1.1 Do a\n- [ ] 1.2 Do b\n';

// A repository as the implementer finds it: a change with its tasks, code, a merged migration.
function startingRepo(t) {
  const repo = newRepo(t);
  repo.write({
    [TASKS]: TASKS_TEXT,
    'openspec/changes/add-x/design.md': 'design\n',
    'Makefile': 'check:\n',
    'internal/a.go': 'package a\n',
    'migrations/00001_baseline.sql': 'SELECT 1;\n',
    'migrations/migrations_test.go': 'package migrations_test\n',
  });
  const base = repo.commit('base');
  return { repo, base };
}

// The problems check-protected finds after `work` runs on the starting repository.
function problemsAfter(t, work) {
  // Setup
  const { repo, base } = startingRepo(t);
  work(repo);
  const head = repo.commit('agent');
  // SUT
  return checkProtected({ change: CHANGE, base, head, cwd: repo.dir });
}

test('rules: the protected paths, and the change tasks.md as the one exception', () => {
  // Setup: paths that broke or nearly broke the factory before, and ordinary code.
  const protectedPaths = [
    'openspec/specs/resources/spec.md', 'openspec/config.yaml', 'openspec/changes/add-x/design.md',
    'openspec/changes/other/tasks.md', 'AGENTS.md', 'CLAUDE.md', 'Makefile', 'GNUmakefile',
    'makefile', 'go.work', 'go.work.sum', '.gitattributes', 'internal/.gitattributes',
    '.golangci.yml', 'sub/.golangci.toml', '.golangci/ruleguard/rules.go', '.golangci/lint.work',
    'scripts/check-branch-name.sh', '.github/workflows/CI.yml', '.factory/prompts/implementer.md',
    '.agents/skills/x/SKILL.md', 'opencode.json', 'opencode.jsonc', 'internal/opencode.json',
    '.opencode/plugin/x.ts', 'internal/.opencode/agent/x.md', '.claude/settings.json',
    '.opencode', 'internal/.claude',
  ];
  const freePaths = [
    TASKS, 'internal/a.go', 'migrations/migrations_test.go', 'migrations/00002_new.sql',
    'go.mod', 'docs/AGENTS.md', 'internal/makefile.go', 'README.md', 'internal/opencode.go', '.opencodex/a', 'opencode.json.md',
  ];
  // SUT + Assert
  for (const path of protectedPaths) assert.equal(isProtected(path, CHANGE), true, path);
  for (const path of freePaths) assert.equal(isProtected(path, CHANGE), false, path);
});

test('rules: untick resets every checkbox and nothing else', () => {
  // Setup
  const ticked = '- [x] 1.1 a\n  - [X] 1.2 b\n- [ ] 1.3 c\ntext - [x] not a task\n';
  // SUT
  const result = untick(ticked);
  // Assert
  assert.equal(result, '- [ ] 1.1 a\n  - [ ] 1.2 b\n- [ ] 1.3 c\ntext - [x] not a task\n');
});

test('code changes and ticked tasks pass', (t) => {
  const problems = problemsAfter(t, (repo) => repo.write({
    'internal/a.go': 'package a\n\nfunc A() {}\n',
    'internal/b.go': 'package a\n',
    [TASKS]: TASKS_TEXT.replace('- [ ] 1.1', '- [x] 1.1'),
  }));
  // Assert
  assert.deepEqual(problems, []);
});

test('a changed protected file is reported', (t) => {
  const problems = problemsAfter(t, (repo) => repo.write({ Makefile: 'check:\n\ttrue\n' }));
  // Assert
  assert.deepEqual(problems, ['protected file changed: Makefile']);
});

test('a protected file moved elsewhere is reported (renames are not followed)', (t) => {
  // Why: with rename detection, moving Makefile would show only its new, unprotected name.
  const problems = problemsAfter(t, (repo) => repo.move('Makefile', 'internal/Makefile.bak'));
  // Assert
  assert.deepEqual(problems, ['protected file changed: Makefile']);
});

test('a new GNUmakefile is reported: make would prefer it to Makefile', (t) => {
  const problems = problemsAfter(t, (repo) => repo.write({ GNUmakefile: 'check:\n\ttrue\n' }));
  // Assert
  assert.deepEqual(problems, ['protected file changed: GNUmakefile']);
});

test('an edited or deleted SQL migration is reported, a new one is allowed', (t) => {
  const problems = problemsAfter(t, (repo) => {
    repo.write({ 'migrations/00001_baseline.sql': 'SELECT 2;\n', 'migrations/00002_new.sql': 'SELECT 3;\n' });
  });
  // Assert
  assert.deepEqual(problems, ['existing migration edited or deleted: migrations/00001_baseline.sql']);
});

test('the Go files in migrations/ may change', (t) => {
  // Why: run 50823585843 lost a whole implementation when migrations_test.go was protected.
  const problems = problemsAfter(t, (repo) => repo.write({ 'migrations/migrations_test.go': 'package migrations_test\n\n// more\n' }));
  // Assert
  assert.deepEqual(problems, []);
});

test('tasks.md changed beyond its checkboxes is reported', (t) => {
  const problems = problemsAfter(t, (repo) => repo.write({ [TASKS]: TASKS_TEXT.replace('Do b', 'Do nothing') }));
  // Assert
  assert.deepEqual(problems, [`${TASKS} changed beyond ticking or unticking checkboxes`]);
});

test('tasks.md emptied of its tasks is reported', (t) => {
  // Why: openspec validate accepts a tasks.md with no tasks, which would make the run look DONE.
  const problems = problemsAfter(t, (repo) => repo.write({ [TASKS]: '## 1. Group\n' }));
  // Assert
  assert.deepEqual(problems, [`${TASKS} changed beyond ticking or unticking checkboxes`]);
});

test('tasks.md removed is reported', (t) => {
  const problems = problemsAfter(t, (repo) => repo.remove(TASKS));
  // Assert
  assert.ok(problems.includes(`${TASKS} was removed`));
});

test('an invalid change name is reported before it is used in a path', (t) => {
  // Setup
  const { repo, base } = startingRepo(t);
  // SUT
  const problems = checkProtected({ change: '../x', base, head: base, cwd: repo.dir });
  // Assert
  assert.deepEqual(problems, ['invalid change name: ../x']);
});

test('an unknown commit throws, so the check fails closed', (t) => {
  // Setup
  const { repo, base } = startingRepo(t);
  // SUT + Assert
  assert.throws(() => checkProtected({ change: CHANGE, base, head: 'f'.repeat(40), cwd: repo.dir }));
});
