// Fails when the commits from <base> to <head> contain the model API key, raw or base64-encoded.
//
// Usage: SECRET=<key> node check-secret.mjs <base> <head>
//
// It reads every object the commits add (files, binary ones too, trees, and commit messages)
// through `git cat-file --batch`, not a diff, which skips binary files. It fails closed: if the
// objects cannot be listed or read, the check fails. The key is never printed.
//
// This catches an accidental leak, not a determined agent, which could encode the key any way it
// likes or send it over the network while its tests run: the real protections are the spend cap
// and rotating the key. The implement and push jobs of factory-round.yml run it; the push job's run, on the
// exact commits it pushes, is the one that counts.

import { pathToFileURL } from 'node:url';
import { git, gitRaw } from './lib/git.mjs';
import { logError } from './lib/log.mjs';

// Whether the secret appears in the objects that <base>..<head> adds.
export function containsSecret({ secret, base, head, cwd }) {
  const ids = git(['rev-list', '--objects', `${base}..${head}`], { cwd })
    .split('\n')
    .map((line) => line.split(' ')[0])
    .filter((id) => id !== '');
  if (ids.length === 0) return false;
  const contents = gitRaw(['cat-file', '--batch'], { cwd, input: `${ids.join('\n')}\n` });
  const needles = [secret, Buffer.from(secret, 'utf8').toString('base64')];
  return needles.some((needle) => contents.includes(Buffer.from(needle, 'utf8')));
}

function main() {
  const [base, head] = process.argv.slice(2);
  if (!base || !head) {
    logError('usage: SECRET=<key> check-secret.mjs <base> <head>');
    process.exit(2);
  }
  const secret = process.env.SECRET ?? '';
  if (secret === '') {
    console.log('no secret given: nothing to look for');
    return;
  }
  if (containsSecret({ secret, base, head, cwd: process.cwd() })) {
    logError('the API key appears in the commits: nothing is pushed; rotate the key');
    process.exit(1);
  }
  console.log('API key not found in the commits');
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  try {
    main();
  } catch (err) {
    // Fail closed. The message is git's, which never contains the key (it is not an argument).
    logError(`check-secret failed: ${err.message}`);
    process.exit(1);
  }
}
