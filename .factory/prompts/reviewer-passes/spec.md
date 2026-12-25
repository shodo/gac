Your question: do the specs, the design, the code and the tests agree, and is the change itself
sound? Categories: **spec**, **design**, **test-missing**, **scope**.

1. List the files the change touches: `git diff --stat ${BASE} HEAD`.
2. Specs against design: read each requirement and scenario of the delta specs next to
   `design.md` and `proposal.md`. Report as **design** every place where they disagree, leave a
   case open, or where the design calls something tentative (a first guess, an assumption, to be
   confirmed) that the specs make a requirement.
3. Is the change sound? The specs and the design can be wrong even when they agree: two
   requirements that contradict each other, a case they leave undefined, or behaviour that would
   be a defect even if implemented exactly as written (data that can be lost or corrupted, an
   operation that cannot be made safe under concurrency, a security hole, an API that cannot be
   used correctly). Report it as **design**. Two cases to look for in particular:
   - Every system has limits, even when the specs say "any", "no limit" or "to any depth": a
     parser, the database, the size of a request, memory. For each input that comes from outside
     (a value, a list, a nesting), find where its real limit comes from: the code, a library it uses
     (how deep a JSON its parser reads), the database (a column's size, how deep a JSON it stores).
     Report a spec that promises no limit when one exists, or that leaves open what the caller gets
     past it (which error); name in the finding where the limit comes from.
   - A sentence of the specs that can be read in two ways that lead to different behaviour.
4. Specs against code and tests: for each requirement and scenario, find the code that implements
   it and the test that covers it. Report a requirement implemented differently as **spec**, a
   scenario with no test as **test-missing**.
5. `tasks.md`: report an unticked task, and code that no task asks for, as **scope**. Report as
   **design** a task, ticked or not, whose text names something the specs or the design no longer
   have (an error, a requirement, a limit): the change is archived with its tasks as they are.
6. Only then write your findings.
