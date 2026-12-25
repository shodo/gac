// Fails when the commits from <base> to <head> change what the implementer must not change:
//   - a protected path (lib/rules.mjs), except the change's own tasks.md;
//   - an existing SQL migration (edited or deleted; adding one is allowed);
//   - tasks.md beyond ticking or unticking checkboxes, or tasks.md removed.
//
// Usage: node check-protected.mjs <change> <base> <head>
//
// The implement and push jobs of factory-round.yml run it. In the implement job it only fails early: that job
// has run agent code, which could have tampered with anything on disk. The push job, which runs
// no agent code, runs it again on the exact commits it pushes, and that run is the one that counts.
//
// Renames are listed as a deletion plus an addition (--no-renames), so a protected file cannot be
// hidden by moving it. File names come from the agent: they are printed only through logSafe.

import { pathToFileURL } from 'node:url';
import { git, nulList, existsAt } from './lib/git.mjs';
import { logError } from './lib/log.mjs';
import { CHANGE_NAME, MIGRATIONS_PATHSPEC, isProtected, tasksPath, untick } from './lib/rules.mjs';

// The problems found, as messages; empty when the commits are acceptable.
export function checkProtected({ change, base, head, cwd }) {
  if (!CHANGE_NAME.test(change)) {
    return [`invalid change name: ${change}`];
  }
  const problems = [];

  const changed = nulList(git(['diff', '--no-renames', '--name-only', '-z', base, head], { cwd }));
  for (const path of changed.filter((p) => isProtected(p, change))) {
    problems.push(`protected file changed: ${path}`);
  }

  const migrations = nulList(git(
    ['diff', '--no-renames', '--name-only', '-z', '--diff-filter=MD', base, head, '--', MIGRATIONS_PATHSPEC],
    { cwd },
  ));
  for (const path of migrations) {
    problems.push(`existing migration edited or deleted: ${path}`);
  }

  // openspec validate does not notice a tasks.md emptied of tasks, which would make a run look DONE.
  const tasks = tasksPath(change);
  const before = existsAt(base, tasks, { cwd });
  const after = existsAt(head, tasks, { cwd });
  if (before && !after) {
    problems.push(`${tasks} was removed`);
  } else if (!before && after) {
    problems.push(`${tasks} was created: the change must exist before the implementer runs`);
  } else if (before && after) {
    const was = untick(git(['show', `${base}:${tasks}`], { cwd }));
    const is = untick(git(['show', `${head}:${tasks}`], { cwd }));
    if (was !== is) {
      problems.push(`${tasks} changed beyond ticking or unticking checkboxes`);
    }
  } else {
    problems.push(`${tasks} not found`);
  }
  return problems;
}

function main() {
  const [change, base, head] = process.argv.slice(2);
  if (!change || !base || !head) {
    logError('usage: check-protected.mjs <change> <base> <head>');
    process.exit(2);
  }
  const problems = checkProtected({ change, base, head, cwd: process.cwd() });
  if (problems.length === 0) {
    console.log('no protected file changed; tasks.md: only checkboxes changed');
    return;
  }
  for (const problem of problems) logError(problem);
  process.exit(1);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  try {
    main();
  } catch (err) {
    // Fail closed: a git error (unknown commit, unreadable object) fails the check.
    logError(`check-protected failed: ${err.message}`);
    process.exit(1);
  }
}
