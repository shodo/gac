// Writing to a GitHub Actions log without letting text become a workflow command.
//
// The runner reads any stdout line that starts with `::` as a command (::error::, ::add-mask::,
// ::stop-commands::, ...). File names, error messages and agent text can come from the agent, so
// they pass through logSafe before they are printed.

// One line, with no `::` left to start a command.
export function logSafe(message) {
  return String(message).replace(/[\r\n]+/g, ' ').replaceAll('::', ': :');
}

// An error annotation for the run summary, with the message made safe.
export function logError(message) {
  console.log(`::error::${logSafe(message)}`);
}
