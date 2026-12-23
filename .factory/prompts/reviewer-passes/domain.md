Your question: is the domain code correct on its own: can any input build a value that breaks the
rules, or be refused when it obeys them? Categories: **bug**, **design**.

1. List the files the change touches: `git diff --stat ${BASE} HEAD`. Your files are the domain's
   production files: `internal/<context>/domain/`, except the tests. Read each of them in full and
   list them in `examined`.
2. For each constructor, parser and method that builds or changes a value, try to break it with
   inputs no scenario names, and follow the code step by step: empty, missing, `null`, zero,
   negative, maximum and just-over-maximum values; Unicode, invalid encodings, escapes, case and
   whitespace; duplicates; nesting. Can an invalid value be built? Is a valid one refused?
3. Limits: is each limit of the specs checked, and checked as early as it can be? A limit checked
   only after the whole input is in memory (a list built in full, then counted) lets input far
   over the limit cost memory first: report it, with severity `minor` when something else bounds
   the input.
4. Immutability: can a caller change a value after it is built, through a slice or a map it passed
   in or got back? Getters must return copies.
5. Errors: the sentinel the specs and the callers expect, wrapped so that `errors.Is` matches; no
   error swallowed.
6. Libraries (`encoding/json`, `strconv`, `unicode/utf8`, ...): what does the code rely on them for?
   Is it what their documentation promises, or a behaviour that happens to hold today?
7. The interfaces (ports) the domain declares for other layers: can an adapter implement the
   guarantees of the specs behind them (for example a change applied all or nothing)? If not,
   report it as **design**.
8. Only then write your findings. Races and locks are the concurrency pass's, SQL is the
   persistence pass's: leave them to them.
