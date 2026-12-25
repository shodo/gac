This round is not a review of the whole change: the change was reviewed in an earlier round, and
the implementer was then asked to fix the findings of that review that are its to fix, blocking
and minor. Ignore the description of the passes above: in this round you are the only reviewer.

Your question: did the implementer fix what it was asked to fix, without breaking anything?
Categories: all of them except **design**.

The findings it was asked to fix, and the checks that had failed, are in `${PREVIOUS}`, a JSON file
with `findings` (each with an `id`, `category`, `severity`, `title`, `path`, `line`,
`requirement`, `problem`, `fix`) and `failed_checks`. Its fixes are the commits from `${FIX_BASE}` to `HEAD`: see them with
`git log ${FIX_BASE}..HEAD` and `git diff ${FIX_BASE} HEAD`.

1. For each finding of `${PREVIOUS}`, read the code and tests it points at, as they are in `HEAD`,
   and decide whether the problem is gone. A problem is gone only when you can point at the change
   that removes it, and the reason the finding gave no longer holds: for a **test-useless**
   finding, the change to the code it named would now make the test fail. If the problem is still
   there, report it again as a finding, with the same category and severity, the `path` and `line`
   where it is in `HEAD`, and in `problem` what is still wrong in `HEAD`. Do not report a problem that is gone.
2. For each check of `failed_checks`, look at the logs in `${CHECKS}/`: a check that still fails is
   a **check** finding, with its cause.
3. Review the diff from `${FIX_BASE}` to `HEAD` as you would review any change: a fix that breaks a
   spec scenario, introduces a bug, weakens or removes a test, or changes something no finding
   asked for is a finding. Read the files the diff touches in full, and list them in `examined`.
4. Do not look for new problems in code the fixes did not touch: that code was reviewed in the
   earlier round. A finding outside the diff is allowed only for a finding of `${PREVIOUS}` that is
   still there, or a check that fails.
