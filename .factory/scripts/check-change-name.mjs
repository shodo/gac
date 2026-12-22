// Finds the change a factory-implement run works on, validates its name and gives its branch.
//
// Usage: node check-change-name.mjs, with the trigger in the environment:
//   EVENT       github.event_name: workflow_dispatch or pull_request_target
//   CHANGE      workflow_dispatch: the `change` input
//   HEAD_REF    pull_request_target: the pull request's branch, change/<name>
//   HEAD_REPO   pull_request_target: the repository the branch lives in (owner/name)
//   REPO        this repository (owner/name)
//   NEEDS_MODEL 'true' for a workflow that runs a model (factory-implement.yml)
//   MODEL       the model id the run will use (input, or the FACTORY_IMPLEMENTER_MODEL variable)
//
// Runs in the setup job of factory-implement.yml and factory-archive.yml, before any other job:
// they all take the change and the branch from its outputs (change=<name>, branch=change/<name>),
// so none of them starts with an invalid name. Each workflow starts this job only for its own
// label; the branch and repository checks are repeated here so that they are tested.
// Names come from the trigger: printed only through logError, which disarms workflow commands.

import { appendFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { logError } from './lib/log.mjs';
import { CHANGE_NAME } from './lib/rules.mjs';

const BRANCH_PREFIX = 'change/';

// The branch of a valid change name, or null.
export function branchFor(change) {
  return typeof change === 'string' && CHANGE_NAME.test(change) ? `${BRANCH_PREFIX}${change}` : null;
}

// The change a run works on: { change, branch }, or { error } saying why there is none.
export function resolveChange({ event, change, headRef, headRepo, repo }) {
  let name;
  if (event === 'workflow_dispatch') {
    name = change;
  } else if (event === 'pull_request_target') {
    // A fork's branch never runs here: the run has the factory's secrets.
    if (!headRepo || headRepo !== repo) {
      return { error: 'the pull request comes from another repository: the factory runs only on its own branches' };
    }
    if (typeof headRef !== 'string' || !headRef.startsWith(BRANCH_PREFIX)) {
      return { error: `the pull request branch "${headRef}" is not change/<name>` };
    }
    name = headRef.slice(BRANCH_PREFIX.length);
  } else {
    return { error: `unexpected event "${event}"` };
  }
  const branch = branchFor(name);
  if (branch === null) {
    return { error: `invalid change name "${name}": use lowercase letters, digits and single hyphens` };
  }
  return { change: name, branch };
}

function main() {
  const env = process.env;
  const result = resolveChange({
    event: env.EVENT,
    change: env.CHANGE,
    headRef: env.HEAD_REF,
    headRepo: env.HEAD_REPO,
    repo: env.REPO,
  });
  if (result.error) {
    logError(result.error);
    process.exit(1);
  }
  if (env.NEEDS_MODEL === 'true' && !env.MODEL) {
    logError('no model: give the `model` input, or set the repository variable FACTORY_IMPLEMENTER_MODEL');
    process.exit(1);
  }
  if (env.GITHUB_OUTPUT) {
    appendFileSync(env.GITHUB_OUTPUT, `change=${result.change}\nbranch=${result.branch}\n`);
  }
  console.log(`change ${result.change}, branch ${result.branch}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
