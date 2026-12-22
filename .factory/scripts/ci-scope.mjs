// Decides which CI jobs run, for the scope job of CI.yml.
//
// Usage: EVENT=<github.event_name> HEAD_REF=<branch> node ci-scope.mjs <changed-files>
//   run from the root of the checkout; <changed-files> lists the files the pull request changes
//   against its base, one per line (empty on push).
//
// Writes check, service-test, factory-scripts and change-archived (true/false) to $GITHUB_OUTPUT.
// The rule (decideScope) is the one described in CI.yml's header. Every job of CI.yml skips only
// when its output is exactly "false": if this script fails, the outputs are empty and every job
// runs. Whether a change is archived is decided by checkArchived, the same function the
// change-archived job runs, so the two can never disagree.
// HEAD_REF comes from whoever opens the pull request: it is only compared and passed to
// checkArchived, which validates it before using it in a path, and never printed.

import { appendFileSync, existsSync, readdirSync, readFileSync, statSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { checkArchived } from './check-change-archived.mjs';

const CHANGE_BRANCH_PREFIX = 'change/';
const SCRIPTS_DIR = '.factory/scripts/';

// Which jobs run. `archived` is checkArchived's verdict for a change branch (ignored otherwise);
// `changedFiles` lists the files the pull request changes.
export function decideScope({ event, headRef, archived, changedFiles }) {
  if (event !== 'pull_request') {
    // Push to main: every check, on what was just merged. change-archived is for pull requests.
    return { check: true, serviceTest: true, factoryScripts: true, changeArchived: false };
  }
  const touchesScripts = changedFiles.some((path) => path.startsWith(SCRIPTS_DIR));
  if (typeof headRef === 'string' && headRef.startsWith(CHANGE_BRANCH_PREFIX)) {
    // A change: the checks that count run only once it is archived; before that the agents run
    // them in their loop, and change-archived, red, blocks the merge.
    return {
      check: archived,
      serviceTest: archived,
      factoryScripts: archived && touchesScripts,
      changeArchived: true,
    };
  }
  // Any other pull request: lint and unit tests on every push, the factory scripts' tests when
  // they change, the service tests never (they run locally before the pull request, and on main
  // after the merge).
  return { check: true, serviceTest: false, factoryScripts: touchesScripts, changeArchived: false };
}

function main() {
  const listFile = process.argv[2];
  const changedFiles = listFile && existsSync(listFile)
    ? readFileSync(listFile, 'utf8').split('\n').filter((line) => line !== '')
    : [];
  const archive = 'openspec/changes/archive';
  const archivedDirs = existsSync(archive)
    ? readdirSync(archive, { withFileTypes: true }).filter((e) => e.isDirectory()).map((e) => e.name)
    : [];
  const isDir = (path) => statSync(path, { throwIfNoEntry: false })?.isDirectory() ?? false;
  const archived = checkArchived({ headRef: process.env.HEAD_REF, isDir, archived: archivedDirs }).ok;
  const scope = decideScope({ event: process.env.EVENT, headRef: process.env.HEAD_REF, archived, changedFiles });
  const lines = [
    `check=${scope.check}`,
    `service-test=${scope.serviceTest}`,
    `factory-scripts=${scope.factoryScripts}`,
    `change-archived=${scope.changeArchived}`,
  ];
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `${lines.join('\n')}\n`);
  console.log(lines.join(', '));
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
