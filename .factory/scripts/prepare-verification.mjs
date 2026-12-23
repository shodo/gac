// Writes the merged findings of the review passes for the verification agent of factory-review.yml.
//
// Usage: node prepare-verification.mjs <review-dir> <findings.json>
//   <review-dir>    reviewer-report-<pass>/review.json for each pass
//   <findings.json> gets the findings, numbered from 1 in the order publish-review.mjs merges them,
//                   which is how the verdicts refer to them
// Writes count=<n> to GITHUB_OUTPUT: with no finding, the workflow runs no agent.
//
// Runs in the verify job, which runs no code of the branch. The passes' messages are parsed and
// validated exactly as publish-review.mjs does (same functions), so the numbering matches. The
// file stays on the runner: the agent reads it, it is never uploaded or printed.

import { readFileSync, writeFileSync, appendFileSync, existsSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { logError } from './lib/log.mjs';
import { parsePasses, mergeFindings } from './publish-review.mjs';
import { knownPasses } from './lib/review-passes.mjs';

export function readPassReviews(dir, passes) {
  const reviews = {};
  for (const pass of knownPasses(passes)) {
    const file = `${dir}/reviewer-report-${pass}/review.json`;
    try {
      const review = existsSync(file) ? JSON.parse(readFileSync(file, 'utf8')) : null;
      if (review !== null && typeof review === 'object' && !Array.isArray(review)) reviews[pass] = review;
    } catch {
      // unreadable: a pass without result
    }
  }
  return reviews;
}

// The findings as the verification agent sees them, numbered.
export function numberedFindings(reviews, passes) {
  return mergeFindings(parsePasses(reviews, passes)).map((finding, index) => ({ id: index + 1, ...finding }));
}

function main() {
  const [dir, out] = process.argv.slice(2);
  if (!dir || !out) {
    logError('usage: prepare-verification.mjs <review-dir> <findings.json>');
    process.exit(2);
  }
  // The passes the setup job chose (REVIEW_PASSES, a JSON list), as publish-review.mjs reads them.
  let passes = [];
  try {
    passes = knownPasses(JSON.parse(process.env.REVIEW_PASSES ?? '[]'));
  } catch {
    passes = [];
  }
  const findings = numberedFindings(readPassReviews(dir, passes), passes);
  writeFileSync(out, `${JSON.stringify(findings, null, 2)}\n`);
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `count=${findings.length}\n`);
  console.log(`${findings.length} findings to verify`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
