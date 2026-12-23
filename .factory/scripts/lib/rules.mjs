// The factory's rules about what the implementer may change: one place for both jobs of
// factory-implement.yml and for their tests.

// A change name: lowercase letters and digits, single hyphens between them. It names the branch
// (change/<name>) and the directory openspec/changes/<name>/, so it is checked before it is used
// in a path or a ref.
export const CHANGE_NAME = /^[a-z0-9]+(-[a-z0-9]+)*$/;

// Paths the implementer must not change (the change's tasks.md is the one exception, see below).
//   openspec/              the design: proposal, specs, tasks, config
//   AGENTS.md, CLAUDE.md   the rules the agents follow
//   GNUmakefile, makefile  take precedence over Makefile: they could make the checks run anything
//   go.work(.sum)          changes what is built
//   .gitattributes         can change how files are checked out and diffed
//   .golangci.*, .golangci/ the linter configuration and gac's own lint rules
//   scripts/, .github/, .factory/, .agents/  the checks, the workflows, the factory, the skills
//   opencode.json(c), .opencode/, .claude/     agent configuration (AGENT_CONFIG, below)
export const PROTECTED = new RegExp(
  [
    '^openspec/',
    '^AGENTS\\.md$',
    '^CLAUDE\\.md$',
    '^(GNUmakefile|makefile|Makefile)$',
    '^go\\.work(\\.sum)?$',
    '(^|/)\\.gitattributes$',
    '(^|/)\\.golangci\\.(ya?ml|toml|json)$',
    '^\\.golangci/',
    '^scripts/',
    '^\\.github/',
    '^\\.factory/',
    '^\\.agents/',
    '(^|/)opencode\\.jsonc?$',
    '(^|/)\\.opencode(/|$)',
    '(^|/)\\.claude(/|$)',
  ].join('|'),
);

// Files an agent loads from the project it runs in, at any level: OpenCode's project config
// (permissions, agents, commands, plugins, which run code) and Claude's. Their permissions come
// only from .factory/opencode/, so a checkout holding any of these stops the run before the
// agent starts (check-agent-config.mjs), and the implementer may never add one (PROTECTED).
// The entry itself counts, not only its contents: a symlink named .opencode is a single tracked
// entry that OpenCode would follow.
export const AGENT_CONFIG = /(^|\/)(opencode\.jsonc?|\.opencode|\.claude)(\/|$)/;

// Merged SQL migrations are never edited or deleted; new ones may be added. The Go files in
// migrations/ (the embed and its test) are ordinary code. A git pathspec, for `git diff`.
export const MIGRATIONS_PATHSPEC = ':(glob)migrations/**/*.sql';

export function tasksPath(change) {
  return `openspec/changes/${change}/tasks.md`;
}

// Whether the implementer of `change` may not change `path`.
export function isProtected(path, change) {
  return PROTECTED.test(path) && path !== tasksPath(change);
}

// tasks.md with every checkbox unticked: the agent may tick and untick boxes, nothing else, so
// the file must read the same before and after once both are unticked.
export function untick(markdown) {
  return markdown.replace(/^(\s*- )\[[ xX]\]/gm, '$1[ ]');
}
