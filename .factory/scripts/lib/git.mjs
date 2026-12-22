// Runs git without a shell: arguments go to git as they are, so a file or branch name can never
// become a command. Errors propagate (fail closed): a check that cannot read the repository fails.

import { execFileSync } from 'node:child_process';

// Large enough for the raw objects of a change (the secret scan reads them all).
const MAX_OUTPUT_BYTES = 512 * 1024 * 1024;

// git's stdout as a Buffer. `input` is written to its stdin.
export function gitRaw(args, { cwd = process.cwd(), input } = {}) {
  return execFileSync('git', args, {
    cwd,
    input,
    maxBuffer: MAX_OUTPUT_BYTES,
    stdio: ['pipe', 'pipe', 'pipe'],
  });
}

// git's stdout as text.
export function git(args, options) {
  return gitRaw(args, options).toString('utf8');
}

// The NUL-separated list git prints with -z, without the empty last entry.
export function nulList(text) {
  return text.split('\0').filter((entry) => entry !== '');
}

// Whether `path` exists in the tree of commit `rev`.
export function existsAt(rev, path, options) {
  try {
    gitRaw(['cat-file', '-e', `${rev}:${path}`], options);
    return true;
  } catch {
    return false;
  }
}
