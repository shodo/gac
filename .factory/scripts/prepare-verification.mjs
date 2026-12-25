// Writes the merged findings of the review passes for the verification agent of factory-round.yml.
//
// Usage: node prepare-verification.mjs <review-dir> <findings.json>, with
//   REVIEW_PASSES   the passes that ran, a JSON list
//   REVIEW_PREFIX   the start of the artifact names of the passes' reviews, for example
//                   reviewer-r1- (default reviewer-report-)
//   <review-dir>    <prefix><pass>/review.json for each pass
//   <findings.json> gets the findings, numbered from 1 in the order conclude-round.mjs merges them,
//                   which is how the verdicts refer to them
// Writes count=<n> to GITHUB_OUTPUT: with no finding, the workflow runs no agent.
//
// Runs in the verify job, which runs no code of the branch. The passes' messages are parsed and
// validated exactly as conclude-round.mjs does (same functions), so the numbering matches. The
// file stays on the runner: the agent reads it, it is never uploaded or printed.

import { readFileSync, writeFileSync, appendFileSync, existsSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { logError } from './lib/log.mjs';
import { parsePasses, mergeFindings } from './lib/review.mjs';
import { knownPasses } from './lib/review-passes.mjs';

// Each pass's review.json, by pass name; a missing or unreadable file is a pass without result.
// The workflow downloads the passes' artifacts with a pattern: each into a directory named after
// it (<prefix><pass>/review.json), except when the pattern matches a single artifact, which
// download-artifact extracts straight into the path (review.json). So a review with one pass is
// looked for in both places. The second can only be that pass's: the readers run only after every
// pass uploaded its artifact under its own name, so a lone artifact is the pass's own, and with any
// other artifact next to it each one gets its directory.
export function readPassReviews(dir, passes, prefix = 'reviewer-report-') {
  const reviews = {};
  const known = knownPasses(passes);
  for (const pass of known) {
    const places = [`${dir}/${prefix}${pass}/review.json`, ...(known.length === 1 ? [`${dir}/review.json`] : [])];
    const file = places.find((place) => existsSync(place));
    try {
      const review = file ? JSON.parse(readFileSync(file, 'utf8')) : null;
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
  // The passes the round chose (REVIEW_PASSES, a JSON list), as conclude-round.mjs reads them.
  let passes = [];
  try {
    passes = knownPasses(JSON.parse(process.env.REVIEW_PASSES ?? '[]'));
  } catch {
    passes = [];
  }
  const findings = numberedFindings(readPassReviews(dir, passes, process.env.REVIEW_PREFIX || undefined), passes);
  writeFileSync(out, `${JSON.stringify(findings, null, 2)}\n`);
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `count=${findings.length}\n`);
  console.log(`${findings.length} findings to verify`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
