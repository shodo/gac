// The long words of a checkout that are already public: what redact() may leave in a review.
//
// The reviewer names files, functions and tests, and many of them are long enough to look like a
// key (resource_repository_db_test, TestAttributesRejectTooMany). redact() would hide them all.
// The tracked files of a pushed branch are public, and the push checks keep the key out of them
// (check-secret.mjs), so their long words can be kept. The key itself is still checked on its own
// (containsKey), whatever this set holds.

import { readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { git, nulList } from './git.mjs';
import { longTokens } from './text.mjs';

// Larger files are skipped: generated or vendored data, not code a review talks about.
const MAX_FILE_BYTES = 1024 * 1024;

export function publicTokens(cwd = process.cwd()) {
  const tokens = new Set();
  const files = nulList(git(['ls-files', '-z'], { cwd }));
  for (const path of files) {
    for (const token of longTokens(path)) tokens.add(token);
    const full = join(cwd, path);
    const stat = statSync(full, { throwIfNoEntry: false });
    if (!stat?.isFile() || stat.size > MAX_FILE_BYTES) continue;
    const content = readFileSync(full);
    if (content.includes(0)) continue; // binary
    for (const token of longTokens(content.toString('utf8'))) tokens.add(token);
  }
  return tokens;
}
