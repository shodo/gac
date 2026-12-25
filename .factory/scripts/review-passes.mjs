// Chooses the passes of a review, for factory-round.yml.
//
// Usage: gh api --paginate repos/<repo>/pulls/<n>/files -q '.[].filename' | node review-passes.mjs
//        node review-passes.mjs --after <state.json>
//
// The first form, for round 1, reads one path a line on stdin: the passes for the files the pull
// request changes. The paths are data from the API, only matched against fixed patterns.
// The second, for a later round, reads the state of the round before (checked against its SHA-256
// by the workflow): the passes it chose for this round, its `nextPasses` (conclude-round.mjs).
// Either way writes passes=<JSON list> to GITHUB_OUTPUT (and stdout), the matrix of the review job:
// only known pass names, and never an empty list.

import { readFileSync, appendFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { logError } from './lib/log.mjs';
import { decidePasses, knownPasses } from './lib/review-passes.mjs';

// The passes a later round runs, from the state of the round before; the fixes pass when the state
// names none it knows.
export function passesAfter(state) {
  const passes = knownPasses(state?.nextPasses);
  return passes.length > 0 ? passes : ['fixes'];
}

function main() {
  const args = process.argv.slice(2);
  let passes;
  if (args[0] === '--after') {
    if (!args[1]) {
      logError('usage: review-passes.mjs --after <state.json>');
      process.exit(2);
    }
    passes = passesAfter(JSON.parse(readFileSync(args[1], 'utf8')));
  } else {
    passes = decidePasses(readFileSync(0, 'utf8').split('\n').filter((line) => line !== ''));
  }
  const list = JSON.stringify(passes);
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `passes=${list}\n`);
  console.log(`passes=${list}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
