Your question: does each test prove what it claims, and can a reader tell what that is?
Categories: **test-useless**, **test-unclear**, **test-missing**, **check**.

1. List the files the change touches: `git diff --stat ${BASE} HEAD`. Your files are the tests:
   `*_test.go` and `service-tests/`. Read each of them in full and list them in `examined`; read
   the code each test calls where you need it to judge.
2. For each test, name the change to the code that would make it fail (see **test-useless**). If
   there is none, or if removing the mechanism the test claims to verify would leave it passing,
   report it, with the change that passes unnoticed and how to make the test catch it.
3. For each test, check the comments `// Setup`, `// SUT` and `// Assert` and the short comment
   saying what it checks and why (see **test-unclear**).
4. For each test of an error case, check that it asserts the error the code must return
   (`errors.Is` on the sentinel, the status code), not only that some error came back.
5. The checks in `${CHECKS}/`: for every failed check, find the cause in the code and report it as
   **check**, with the failing test or lint rule and what to change.
6. Only then write your findings. A scenario with no test at all is the specs pass's: report it
   only if you meet it here.
