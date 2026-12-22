// Temporary git repositories for the tests of the git-based checks.
//
// Each repository is isolated from the user's and the system's git configuration (no signing, no
// hooks, no aliases), so the tests behave the same on a laptop and in CI.

import { execFileSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, writeFileSync, rmSync, renameSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';

const ISOLATED_ENV = {
  ...process.env,
  GIT_CONFIG_GLOBAL: '/dev/null',
  GIT_CONFIG_NOSYSTEM: '1',
  GIT_AUTHOR_NAME: 'test',
  GIT_AUTHOR_EMAIL: 'test@example.com',
  GIT_COMMITTER_NAME: 'test',
  GIT_COMMITTER_EMAIL: 'test@example.com',
};

// A new repository in a temporary directory, removed by `t.after`.
export function newRepo(t) {
  const dir = mkdtempSync(join(tmpdir(), 'factory-test-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const run = (args) => execFileSync('git', args, { cwd: dir, env: ISOLATED_ENV }).toString('utf8').trim();
  run(['init', '-q', '-b', 'main']);

  return {
    dir,
    // Writes files ({ path: content }, content a string or a Buffer), creating directories.
    write(files) {
      for (const [path, content] of Object.entries(files)) {
        mkdirSync(dirname(join(dir, path)), { recursive: true });
        writeFileSync(join(dir, path), content);
      }
    },
    remove(path) {
      rmSync(join(dir, path));
    },
    move(from, to) {
      mkdirSync(dirname(join(dir, to)), { recursive: true });
      renameSync(join(dir, from), join(dir, to));
    },
    // Commits everything and returns the commit id.
    commit(message = 'commit') {
      run(['add', '-A']);
      run(['commit', '-q', '--allow-empty', '-m', message]);
      return run(['rev-parse', 'HEAD']);
    },
  };
}
