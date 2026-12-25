// Stops a factory run when the checkout holds agent configuration (lib/rules.mjs, AGENT_CONFIG).
//
// Usage: node check-agent-config.mjs, from the root of the checkout, before the agent starts.
//
// OpenCode reads opencode.json(c) and .opencode/ (agents, commands, plugins) from the project it
// runs in, on top of the global config the workflow installs from main: a branch holding them
// could widen the agent's permissions or run a plugin. The push checks keep the implementer from
// adding them (PROTECTED); this check covers a branch that holds them anyway, from a person's
// commit or from before the rule. The paths come from the branch: printed only through logError.

import { pathToFileURL } from 'node:url';
import { git, nulList } from './lib/git.mjs';
import { logError } from './lib/log.mjs';
import { AGENT_CONFIG } from './lib/rules.mjs';

// The tracked files of the checkout that are agent configuration.
export function agentConfigFiles(cwd = process.cwd()) {
  return nulList(git(['ls-files', '-z'], { cwd })).filter((path) => AGENT_CONFIG.test(path));
}

function main() {
  const found = agentConfigFiles();
  if (found.length > 0) {
    for (const path of found.slice(0, 20)) logError(`agent configuration in the branch: ${path}`);
    logError('the branch holds agent configuration, which would change what the agent may do: remove it in a separate pull request');
    process.exit(1);
  }
  console.log('no agent configuration in the branch');
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
