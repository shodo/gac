// Writes the long words of the checkout's tracked files, one per line (lib/public-tokens.mjs).
//
// Usage: node write-public-tokens.mjs <file>, from the root of the checkout.
// Runs in the review job of factory-review.yml before any code of the branch runs, so that the
// list reflects the branch as pushed.

import { writeFileSync } from 'node:fs';
import { publicTokens } from './lib/public-tokens.mjs';

const [file] = process.argv.slice(2);
const tokens = publicTokens();
writeFileSync(file, `${[...tokens].join('\n')}\n`);
console.log(`${tokens.size} public words`);
