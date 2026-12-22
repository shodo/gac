// Loads OpenCode's model catalog and checks that the chosen model is in it.
//
// Usage: MODEL=<provider/model> OPENCODE_API_KEY=<key> node load-model-catalog.mjs
//
// opencode run does not fetch the paid models on its own: without this it fails with "Model
// unavailable". `opencode models`, with the key, fetches the account's models and caches them for
// the agent. It must run before the agent's permissions are installed: with them in place it
// lists only the free models (run 50774531281), apparently because their "*" deny rule applies
// to it too.
//
// No agent has run yet, but OpenCode's output could carry error details, so what is printed is
// redacted, cut, and passed through logSafe. Both streams are read: the list may come on either.

import { spawnSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';
import { logError, logSafe } from './lib/log.mjs';
import { redact } from './lib/text.mjs';

const MAX_LINE_CHARS = 200;
const ANSI = /\x1b\[[0-9;]*m/g;

// The output's lines, without colour codes and surrounding spaces.
export function catalogLines(output) {
  return output.split(/\r?\n/).map((line) => line.replace(ANSI, '').trim()).filter((line) => line !== '');
}

// A line made safe to print: redacted, cut, on one line.
export function printable(line) {
  return logSafe(redact(line)).slice(0, MAX_LINE_CHARS);
}

// Lines that mention the model's name without its provider: when the exact match fails, they
// show why (a different provider, hidden characters, ...). Quoted, with every character outside
// printable ASCII written as \u{...}, so that hidden ones show.
export function nearMatches(lines, model) {
  const name = model.includes('/') ? model.slice(model.indexOf('/') + 1) : model;
  const visible = (line) => line.replace(/[^\x20-\x7e]/gu, (c) => `\\u{${c.codePointAt(0).toString(16)}}`);
  return lines.filter((line) => line.includes(name)).map((line) => `"${visible(printable(line))}"`);
}

function main() {
  const model = process.env.MODEL ?? '';
  // No shell; the key reaches opencode through the environment, as for the agent.
  const run = spawnSync('opencode', ['models'], { encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 });
  if (run.error) throw run.error;
  const lines = catalogLines(`${run.stdout ?? ''}\n${run.stderr ?? ''}`);

  console.log('::group::models available to this account (redacted)');
  for (const line of lines) console.log(printable(line));
  console.log('::endgroup::');

  if (lines.includes(model)) {
    console.log(`model ${logSafe(model)} is available`);
    return;
  }
  logError(`model ${model} is not available to this account`);
  const near = nearMatches(lines, model);
  console.log(`lines mentioning it, redacted, with hidden characters shown:\n${near.length > 0 ? near.join('\n') : '(none)'}`);
  process.exit(1);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  try {
    main();
  } catch (err) {
    logError(`loading the model catalog failed: ${redact(err.message)}`);
    process.exit(1);
  }
}
