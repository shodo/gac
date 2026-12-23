// Chooses the passes of a review from the files the pull request changes, for factory-review.yml.
//
// Usage: gh api --paginate repos/<repo>/pulls/<n>/files -q '.[].filename' | node review-passes.mjs
//
// Reads one path a line on stdin and writes passes=<JSON list> to GITHUB_OUTPUT (and stdout): the
// matrix of the review job. The paths are data from the API, only matched against fixed patterns;
// the output holds only known pass names.

import { readFileSync, appendFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { decidePasses } from './lib/review-passes.mjs';

function main() {
  const files = readFileSync(0, 'utf8').split('\n').filter((line) => line !== '');
  const passes = JSON.stringify(decidePasses(files));
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `passes=${passes}\n`);
  console.log(`passes=${passes}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
