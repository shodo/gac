// The focused passes of a review, each run by its own agent with its own part of the prompt
// (.factory/prompts/reviewer-passes/<pass>.md). In the first round of a run, some always run and a
// layer pass runs only when the change touches a production file of its layer (decidePasses). In
// the later rounds only the fixes pass runs: it checks the findings the implementer was asked to
// fix and the diff of its fixes (FIX_PASSES). In this order in the review, and the first pass keeps
// a finding that two passes report.

export const PASSES = ['spec', 'domain', 'app', 'persistence', 'api', 'code', 'concurrency', 'tests', 'fixes'];
export const FIX_PASSES = ['fixes'];

export const PASS_TITLES = {
  spec: 'specs and design',
  domain: 'domain',
  app: 'use cases',
  persistence: 'persistence',
  api: 'HTTP API',
  code: 'other code',
  concurrency: 'concurrency and data integrity',
  tests: 'tests',
  fixes: 'fixes',
};

const ALWAYS = new Set(['spec', 'concurrency', 'tests']);

// Each layer and the paths of its production files; `code` takes the production files of no layer.
const LAYERS = [
  ['domain', [/^internal\/[^/]+\/domain\//]],
  ['app', [/^internal\/[^/]+\/app\//]],
  ['persistence', [/^internal\/[^/]+\/infra\//, /^internal\/platform\/postgres\//, /^migrations\//]],
  ['api', [/^internal\/[^/]+\/http\//, /^cmd\//]],
];

export function isTestFile(path) {
  return path.endsWith('_test.go') || path.startsWith('service-tests/');
}

// The layer pass of a changed file, or null for a file no layer pass reads: the change's own
// documents, Markdown, and the tests (the tests pass reads those).
export function layerOf(path) {
  if (path.startsWith('openspec/') || path.endsWith('.md') || isTestFile(path)) return null;
  for (const [layer, patterns] of LAYERS) {
    if (patterns.some((re) => re.test(path))) return layer;
  }
  return 'code';
}

// The passes to run for these changed files, in PASSES order.
export function decidePasses(changedFiles) {
  const layers = new Set(changedFiles.map(layerOf).filter(Boolean));
  return PASSES.filter((pass) => ALWAYS.has(pass) || layers.has(pass));
}

// The known passes of a list, in PASSES order, each once; anything else is dropped.
export function knownPasses(list) {
  const given = new Set(Array.isArray(list) ? list : []);
  return PASSES.filter((pass) => given.has(pass));
}
