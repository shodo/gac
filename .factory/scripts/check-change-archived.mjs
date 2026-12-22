// Fails a pull request from change/<name> whose OpenSpec change is not archived yet.
//
// Runs in CI (job change-archived) on the pull request's merge commit. A change is merged only
// after `openspec archive <name>`, which moves openspec/changes/<name>/ to
// openspec/changes/archive/<YYYY-MM-DD>-<name>/ and folds its delta specs into openspec/specs/.
// Without this check the archive is easy to forget, and main keeps a change that looks open.
//
// The check is red for the whole life of the pull request, until the change is archived: that is
// the point, since it only blocks the merge. Pull requests from other branches pass.
//
// Usage: HEAD_REF=<branch> node .factory/scripts/check-change-archived.mjs
// The branch name comes from whoever opens the pull request: it is checked before it is used in
// a path. The pure function is exported for check-change-archived.test.mjs (node --test).

import { existsSync, readdirSync, statSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

const CHANGES = 'openspec/changes';
const ARCHIVE = `${CHANGES}/archive`;
const CHANGE_BRANCH = /^change\/(.+)$/;
// Same rule as the factory's change names: lowercase letters, digits and single hyphens.
const CHANGE_NAME = /^[a-z0-9]+(-[a-z0-9]+)*$/;
// openspec archive names the directory <date>-<name>.
const ARCHIVED_PREFIX = /^\d{4}-\d{2}-\d{2}-/;

// The verdict for a pull request from headRef. `isDir(path)` tells whether a directory exists;
// `archived` lists the directory names in openspec/changes/archive/.
export function checkArchived({ headRef, isDir, archived }) {
  const branch = CHANGE_BRANCH.exec(headRef ?? '');
  if (!branch) {
    return { ok: true, message: `not a change/<name> branch: nothing to check` };
  }
  const name = branch[1];
  if (!CHANGE_NAME.test(name)) {
    return { ok: false, message: `invalid change name in branch ${headRef}: use lowercase letters, digits and hyphens` };
  }
  if (isDir(`${CHANGES}/${name}`)) {
    return {
      ok: false,
      message: `the change ${name} is not archived: run \`openspec archive ${name}\` on this branch, then commit and push`,
    };
  }
  const found = archived.some((dir) => ARCHIVED_PREFIX.test(dir) && dir.replace(ARCHIVED_PREFIX, '') === name);
  if (!found) {
    return {
      ok: false,
      message: `no change named ${name}: neither ${CHANGES}/${name}/ nor an archived ${ARCHIVE}/<date>-${name}/ exists`,
    };
  }
  return { ok: true, message: `the change ${name} is archived` };
}

function main() {
  const archived = existsSync(ARCHIVE)
    ? readdirSync(ARCHIVE, { withFileTypes: true }).filter((e) => e.isDirectory()).map((e) => e.name)
    : [];
  const isDir = (path) => statSync(path, { throwIfNoEntry: false })?.isDirectory() ?? false;
  const verdict = checkArchived({ headRef: process.env.HEAD_REF, isDir, archived });
  if (verdict.ok) {
    console.log(`ok: ${verdict.message}`);
    return;
  }
  // The message holds only a validated change name, never raw branch text, except in the
  // invalid-name case, where it is cut and stripped of workflow command markers.
  console.log(`::error::${verdict.message.replace(/[\r\n]+/g, ' ').replaceAll('::', ': :').slice(0, 300)}`);
  process.exit(1);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
