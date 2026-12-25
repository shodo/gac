// Concludes one round of a factory run (factory-round.yml): what the implementer did, what the
// review found, and what comes next.
//
// Usage: node conclude-round.mjs, from the root of a fresh checkout of the round's commit, with:
//   ROUND           the round, from 1
//   IMPLEMENT, REVIEW  'true' when the round ran the implementer, the review
//   CHANGE          the change (validated by the setup job)
//   COMMIT          the commit the round reviewed: the branch's head after the implementer's push
//   BASE            where the branch left main (git merge-base), for the changed files
//   REVIEW_PASSES   the passes that ran, a JSON list
//   REVIEW_DIR      the review artifacts: <REVIEW_PREFIX><pass>/review.json for each pass
//   REVIEW_PREFIX   the start of the passes' artifact names (reviewer-r<round>-)
//   VERIFY_FILE     the verifier's review.json
//   MAKE_CHECK_OUTCOME, SERVICE_TEST_OUTCOME  the results GitHub recorded for the check jobs
//   IMPLEMENTER_DIR the implementer's report (stats.json, final-report.txt)
//   PREVIOUS_DIR    the previous round's state (state.json), in rounds after the first
//   OUT_DIR         where to write state.json and fix.json
//   SECRET          the model API key, only to check that no text shown contains it
//
// Writes:
//   - OUT_DIR/state.json: the round's state (concludeRound), which the next round and the finish
//     job read;
//   - OUT_DIR/fix.json: what the implementer must fix in the next round (fixInput), which the
//     fixes pass of the next review checks;
//   - OUT_DIR/next: implement, review, complete or needs-human (decideNext). The workflow hands it over
//     as the round's output only after uploading the state, so that a round whose upload failed
//     has no output;
//   - the round's summary to the job summary. Nothing is posted on the pull request: the finish
//     job posts one review, at the end of the run.
//
// Runs in the conclude job, which runs no code of the branch. The reviews and the implementer's
// report come from jobs where agents ran: they are untrusted data, parsed and validated here.
// Nothing an agent wrote is printed to the log.

import { readFileSync, writeFileSync, appendFileSync, existsSync, mkdirSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { git, nulList, existsAt } from './lib/git.mjs';
import { logError } from './lib/log.mjs';
import { fence } from './lib/text.mjs';
import { readAgentReport, countOpenTasks } from './lib/implementer.mjs';
import { concludeReview, isForAPerson, sortFindings, findingsTable, safeText, CHECK_TITLES } from './lib/review.mjs';
import { PASS_TITLES, knownPasses } from './lib/review-passes.mjs';
import { publicTokens } from './lib/public-tokens.mjs';
import { tasksPath } from './lib/rules.mjs';
import { readPassReviews } from './prepare-verification.mjs';

export const NEXT = ['implement', 'review', 'complete', 'needs-human'];

const isBlocking = (finding) => finding.severity !== 'minor';

// What comes after the round:
//   needs-human  the implementer did not report DONE (blocked, or no clear status); the round ran
//                no review; or only findings for a person block;
//   implement    a check failed, a task is still open, or a blocking finding is for the implementer:
//                another round can fix it (the run decides whether one is left). That round also
//                runs again the passes this one could not rely on (`incomplete`);
//   review       nothing for the implementer, but a pass gave no usable result, or asked for changes
//                with findings that could not be read: another round runs that pass again, alone.
//                Until a pass gives a usable result the run is not complete: nobody looked at what
//                it was there to look at;
//   complete     nothing blocks, and every pass gave a usable result.
// Findings for a person do not stop the implementer: another round fixes what it can.
export function decideNext({ implement, review, implementer, openTasks, outcome, findings }) {
  if (implement && implementer?.status !== 'DONE') return 'needs-human';
  if (!review || !outcome) return 'needs-human';
  const incomplete = outcome.incomplete ?? [];
  if (outcome.verdict === null && incomplete.length === 0) return 'needs-human';
  const blocking = findings.filter(isBlocking);
  if (outcome.failed.length > 0 || (openTasks ?? 0) > 0 || blocking.some((f) => !isForAPerson(f))) return 'implement';
  if (incomplete.length > 0) return 'review';
  if (blocking.length > 0) return 'needs-human';
  return 'complete';
}

// The passes the next round runs: the fixes pass when the implementer has something to fix, and
// the passes this round could not rely on. None when no round follows.
export function nextPasses(next, incomplete) {
  if (next !== 'implement' && next !== 'review') return [];
  const again = (incomplete ?? []).map((p) => p.pass);
  return knownPasses(next === 'implement' ? ['fixes', ...again] : again);
}

// The findings of the previous round that stay open whatever this round's review says (`ran`: the
// passes this round ran; `incomplete`: those of them it could not rely on). The fixes pass looks
// again only at the blocking findings for the implementer, and a pass that runs again reports its
// own findings anew: every other finding is carried. When the fixes pass gave no usable result,
// the findings it had to check are carried too: nobody saw them fixed. None in the first round.
export function carriedFindings(previous, ran = ['fixes'], incomplete = []) {
  if (!previous || !Array.isArray(previous.findings)) return [];
  const usable = (pass) => ran.includes(pass) && !incomplete.some((p) => p.pass === pass);
  return previous.findings.filter((f) => {
    // Only a pass that ran again with a usable result has reported its findings anew.
    if (f.pass !== 'fixes' && usable(f.pass)) return false;
    if (isForAPerson(f) || !isBlocking(f)) return true;
    return !usable('fixes');
  });
}

// The commit up to which the implementer's work has been reviewed, where the next fixes pass starts
// its diff: the round's commit after round 1 (the whole change was reviewed) or after a usable fixes
// pass; otherwise the one of the round before, so that work no usable pass looked at is in the next
// diff.
export function fixBase({ round, commit, previous, ran, incomplete }) {
  if (round === 1) return commit;
  if (ran.includes('fixes') && !incomplete.some((p) => p.pass === 'fixes')) return commit;
  return previous?.fixBase ?? previous?.commit ?? commit;
}

// The round's state. `outcome` is concludeReview's result, or null when the round ran no review;
// `ran` the passes it ran.
export function concludeRound({ round, implement, review, commit, base, implementer, openTasks, outcome, previous, ran = ['fixes'] }) {
  const incomplete = outcome?.incomplete ?? [];
  const carried = round > 1 ? carriedFindings(previous, review ? ran : [], incomplete) : [];
  const found = (outcome?.findings ?? []).map((f) => ({ ...f, round }));
  const findings = [...carried, ...found];
  const next = decideNext({ implement, review, implementer, openTasks, outcome, findings });
  const blocking = findings.filter(isBlocking);
  const history = [
    ...(Array.isArray(previous?.history) ? previous.history : []),
    {
      round,
      commit,
      implementer: implement ? { status: implementer?.status ?? null, steps: implementer?.steps ?? 0, cost: implementer?.cost ?? 0 } : null,
      review: outcome
        ? {
          steps: outcome.passes.reduce((sum, p) => sum + p.steps, 0) + (outcome.verification?.steps ?? 0),
          cost: outcome.passes.reduce((sum, p) => sum + p.cost, 0) + (outcome.verification?.cost ?? 0),
          forImplementer: blocking.filter((f) => !isForAPerson(f)).length,
          forYou: blocking.filter(isForAPerson).length,
          minor: findings.length - blocking.length,
          failed: outcome.failed.map((c) => c.name),
          incomplete: incomplete.map((p) => p.pass),
        }
        : null,
    },
  ];
  return {
    round,
    commit,
    base,
    next,
    implement,
    review,
    implementer: implement ? implementer : null,
    openTasks,
    verdict: outcome ? outcome.verdict : null,
    findings,
    rejected: outcome?.rejected ?? [],
    duplicates: outcome?.duplicates ?? 0,
    checks: outcome?.checks ?? [],
    failed: outcome?.failed ?? [],
    unexplained: outcome?.unexplained ?? 0,
    missing: outcome?.missing ?? 0,
    incomplete,
    nextPasses: nextPasses(next, incomplete),
    fixBase: fixBase({ round, commit, previous, ran: review ? ran : [], incomplete }),
    verificationError: outcome?.verification?.error ?? null,
    history,
  };
}

// What the implementer must fix in the next round: the blocking findings for it, numbered, the
// checks that failed with the end of their log, and how many tasks are still open.
export function fixInput(state) {
  const findings = state.findings
    .filter((f) => isBlocking(f) && !isForAPerson(f))
    .map((f, index) => {
      const item = { id: index + 1, category: f.category, title: f.title, requirement: f.requirement, problem: f.problem, fix: f.fix };
      if (f.path) item.path = f.path;
      if (f.line) item.line = f.line;
      return item;
    });
  return {
    findings,
    failed_checks: state.failed.map((c) => ({ name: c.name, log: c.log })),
    open_tasks: state.openTasks ?? 0,
  };
}

const usd = (value) => `$${(value ?? 0).toFixed(4)}`;

// The round in the job summary, for whoever looks at the run: what each agent did and the findings
// left. Agent text through `safe`, inside code spans and blocks.
export function renderRoundSummary(state, outcome, safe) {
  const lines = [`### Round ${state.round}: ${state.next}`, ''];
  if (state.implementer) {
    lines.push(`Implementer: \`${state.implementer.status ?? 'no status'}\`, ${state.implementer.steps} steps, ${usd(state.implementer.cost)}.`, '');
  } else if (state.implement) {
    lines.push('Implementer: no report.', '');
  }
  if (state.openTasks) lines.push(`Open tasks: ${state.openTasks}.`, '');
  if (outcome) {
    lines.push(...state.checks.map((c) => `- \`${CHECK_TITLES[c.name]}\`: ${c.exit === 0 ? 'passed' : Number.isInteger(c.exit) ? `failed (exit ${c.exit})` : 'did not run'}`), '');
    lines.push('| Pass | Agent steps | Cost | Findings | Files not read in full |', '|---|---|---|---|---|');
    for (const p of outcome.passes) {
      lines.push(`| ${PASS_TITLES[p.pass]} | ${p.steps} | ${usd(p.cost)} | ${p.error ? 'no result' : p.findings} | ${p.unread.length} |`);
    }
    if (outcome.verification) {
      lines.push(`| verification | ${outcome.verification.steps} | ${usd(outcome.verification.cost)} | ${outcome.verification.error ? 'no result' : `${state.rejected.length} rejected, ${state.duplicates} duplicates`} | |`);
    }
    lines.push('');
    for (const p of outcome.passes) {
      if (p.error) lines.push(`**${PASS_TITLES[p.pass]}**: no usable result (${p.error}).`, '');
      else if (p.summary) lines.push(`**${PASS_TITLES[p.pass]}**`, '', fence(safe(p.summary)), '');
    }
  } else {
    lines.push('No review in this round.', '');
  }
  lines.push(...findingsTable(sortFindings(state.findings), safe));
  return `${lines.join('\n')}\n`;
}

// --- I/O ----------------------------------------------------------------------------------------

function readJson(file) {
  try {
    const value = existsSync(file) ? JSON.parse(readFileSync(file, 'utf8')) : null;
    return value !== null && typeof value === 'object' && !Array.isArray(value) ? value : null;
  } catch {
    return null;
  }
}

function main() {
  const env = process.env;
  const round = Number(env.ROUND);
  if (!Number.isInteger(round) || round < 1) {
    logError(`invalid ROUND: ${env.ROUND}`);
    process.exit(2);
  }
  const implement = env.IMPLEMENT === 'true';
  const review = env.REVIEW === 'true';

  const implementer = implement ? readAgentReport(env.IMPLEMENTER_DIR) : null;
  const tasks = tasksPath(env.CHANGE);
  const openTasks = existsAt(env.COMMIT, tasks) ? countOpenTasks(git(['show', `${env.COMMIT}:${tasks}`])) : null;
  const previous = round > 1 ? readJson(`${env.PREVIOUS_DIR}/state.json`) : null;
  if (round > 1 && previous === null) {
    logError(`the state of round ${round - 1} is missing`);
    process.exit(1);
  }

  let outcome = null;
  let passes = [];
  if (review) {
    try {
      passes = knownPasses(JSON.parse(env.REVIEW_PASSES ?? '[]'));
    } catch {
      passes = [];
    }
    const changedFiles = nulList(git(['diff', '--name-only', '--no-renames', '--diff-filter=d', '-z', env.BASE, env.COMMIT]));
    outcome = concludeReview({
      reviews: readPassReviews(env.REVIEW_DIR, passes, env.REVIEW_PREFIX),
      passes,
      verification: readJson(env.VERIFY_FILE) ?? { message: '' },
      outcomes: { 'make-check': env.MAKE_CHECK_OUTCOME, 'service-test': env.SERVICE_TEST_OUTCOME },
      changedFiles,
    });
  }

  const state = concludeRound({ round, implement, review, commit: env.COMMIT, base: env.BASE, implementer, openTasks, outcome, previous, ran: passes });
  mkdirSync(env.OUT_DIR, { recursive: true });
  writeFileSync(`${env.OUT_DIR}/state.json`, `${JSON.stringify(state, null, 2)}\n`);
  writeFileSync(`${env.OUT_DIR}/fix.json`, `${JSON.stringify(fixInput(state), null, 2)}\n`);

  const safe = safeText(env.SECRET ?? '', new Set([env.CHANGE, ...publicTokens()]));
  if (env.GITHUB_STEP_SUMMARY) appendFileSync(env.GITHUB_STEP_SUMMARY, renderRoundSummary(state, outcome, safe));
  writeFileSync(`${env.OUT_DIR}/next`, `${state.next}\n`);
  console.log(`round ${round}: ${state.findings.length} finding(s) open, next: ${state.next}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  try {
    main();
  } catch (err) {
    logError(`concluding the round failed: ${err.message}`);
    process.exit(1);
  }
}
