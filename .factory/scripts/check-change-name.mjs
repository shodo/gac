// Validates the workflow's `change` input and gives the branch it names.
//
// Usage: CHANGE=<name> node check-change-name.mjs
//
// Runs in the setup job of factory-implement.yml, before any other job: they all use the branch
// it outputs (branch=change/<name>), and the change name in paths, so none of them starts with
// an invalid name. The name is a workflow input: printed only through logSafe.

import { appendFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { logError } from './lib/log.mjs';
import { CHANGE_NAME } from './lib/rules.mjs';

// The branch of a valid change name, or null.
export function branchFor(change) {
  return typeof change === 'string' && CHANGE_NAME.test(change) ? `change/${change}` : null;
}

function main() {
  const change = process.env.CHANGE ?? '';
  const branch = branchFor(change);
  if (branch === null) {
    logError(`invalid change name "${change}": use lowercase letters, digits and single hyphens`);
    process.exit(1);
  }
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `branch=${branch}\n`);
  console.log(`change ${change}, branch ${branch}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
