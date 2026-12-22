// Checks that an OpenSpec change is complete before factory-archive.yml archives it, and gives
// the title its pull request takes.
//
// Usage: CHANGE=<name> node check-change-ready.mjs <problem-file>
//   run from the root of the change branch's checkout. The change name has been validated by
//   check-change-name.mjs.
//
// Complete means every task in openspec/changes/<name>/tasks.md is ticked; the workflow also runs
// `openspec validate --strict` itself. When tasks are open, the script writes them to
// <problem-file> as markdown for the pull request comment (in a code block: tasks.md is text from
// the branch) and exits 1. When the change is ready it writes `title=<title>` and
// `archived=false` to $GITHUB_OUTPUT.
//
// Already archived (openspec/changes/archive/<date>-<name>/ and no openspec/changes/<name>/: a
// previous run, or a person, archived it) is not an error: the label can be added again, for
// example to fix the title. It writes `archived=true`, and the workflow skips the archive.

import { appendFileSync, existsSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { logError } from './lib/log.mjs';
import { tasksPath } from './lib/rules.mjs';
import { cut, fence } from './lib/text.mjs';

// At most this many open tasks are listed in the comment, each cut to one line.
const MAX_LISTED = 20;
const MAX_TASK_CHARS = 200;

// The first line of every unticked task (`- [ ] 2.3 ...`), as written.
export function openTasks(tasksMarkdown) {
  return tasksMarkdown
    .split('\n')
    .filter((line) => /^\s*- \[ \]/.test(line))
    .map((line) => line.trim());
}

// Whether `entries`, the names in openspec/changes/archive/, hold the archive of `change`:
// `openspec archive` names it <YYYY-MM-DD>-<name>.
export function isArchived(change, entries) {
  return entries.some((entry) => /^\d{4}-\d{2}-\d{2}-/.test(entry) && entry.slice(11) === change);
}

// The squash commit title of a change's pull request: `feat: ` and the change name in words.
// A change is a change to the specs (AGENTS.md), so it is a feature for the changelog.
export function titleFor(change) {
  return `feat: ${change.replaceAll('-', ' ')}`;
}

// The comment text for open tasks.
export function openTasksProblem(tasks) {
  const listed = tasks.slice(0, MAX_LISTED).map((t) => cut(t, 1, MAX_TASK_CHARS));
  const more = tasks.length > MAX_LISTED ? `\n... and ${tasks.length - MAX_LISTED} more` : '';
  return `${tasks.length} open tasks in \`tasks.md\`: the change is not complete.\n\n${fence(listed.join('\n') + more)}\n`;
}

function output(values) {
  const lines = Object.entries(values).map(([k, v]) => `${k}=${v}\n`).join('');
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, lines);
}

function main() {
  const change = process.env.CHANGE ?? '';
  const problemFile = process.argv[2];
  const path = tasksPath(change);
  const archiveDir = 'openspec/changes/archive';
  const archived = existsSync(archiveDir) && isArchived(change, readdirSync(archiveDir));
  if (!existsSync(`openspec/changes/${change}`) && archived) {
    output({ title: titleFor(change), archived: 'true' });
    console.log(`${change} is already archived`);
    return;
  }
  if (!existsSync(path)) {
    writeFileSync(problemFile, `\`${path}\` not found on the branch.\n`);
    logError(`${path} not found`);
    process.exit(1);
  }
  const tasks = openTasks(readFileSync(path, 'utf8'));
  if (tasks.length > 0) {
    writeFileSync(problemFile, openTasksProblem(tasks));
    logError(`${tasks.length} open tasks in ${path}`);
    process.exit(1);
  }
  const title = titleFor(change);
  output({ title, archived: 'false' });
  console.log(`every task is ticked; pull request title: ${title}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  main();
}
