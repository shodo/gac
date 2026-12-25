// The implementer's run as the later jobs see it: its report (from summarize-agent-run.mjs) and
// the tasks it left open.
//
// The report comes from the implement job, which ran agent code: it is untrusted data. Its text is
// already redacted there; whoever shows it redacts it again and keeps it inside a code block.

import { readFileSync, existsSync } from 'node:fs';
import { cut } from './text.mjs';

const MAX_REPORT_LINES = 60;
const MAX_REPORT_CHARS = 6000;

// The status the implementer declared in its final message: the last STATUS line wins.
export function parseStatus(report) {
  const matches = [...report.matchAll(/^STATUS: (DONE|BLOCKED)\b/gm)];
  return matches.length > 0 ? matches[matches.length - 1][1] : null;
}

// Unticked task lines, as the workflow counts them.
export function countOpenTasks(tasksMarkdown) {
  return (tasksMarkdown.match(/^\s*- \[ \]/gm) ?? []).length;
}

// The stats come from the implement job, which ran agent code: unreadable stats count as an agent
// that made no step.
export function parseStats(text) {
  try {
    const stats = JSON.parse(text);
    return stats !== null && typeof stats === 'object' && !Array.isArray(stats) ? stats : {};
  } catch {
    return {};
  }
}

// The implementer's report in <dir> (stats.json, final-report.txt): { status, steps, cost, report },
// or null when there is none (the implement job failed before the agent ran). The report is cut to
// its last lines, so a runaway message cannot flood the pull request.
export function readAgentReport(dir) {
  const statsFile = `${dir}/stats.json`;
  if (!dir || !existsSync(statsFile)) return null;
  const stats = parseStats(readFileSync(statsFile, 'utf8'));
  const reportFile = `${dir}/final-report.txt`;
  const report = existsSync(reportFile) ? readFileSync(reportFile, 'utf8') : '';
  return {
    status: parseStatus(report),
    steps: Number.isInteger(stats.steps) && stats.steps >= 0 ? stats.steps : 0,
    cost: typeof stats.cost_usd === 'number' && Number.isFinite(stats.cost_usd) ? stats.cost_usd : 0,
    report: cut(report, MAX_REPORT_LINES, MAX_REPORT_CHARS),
  };
}
