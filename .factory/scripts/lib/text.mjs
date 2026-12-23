// Showing text the agent wrote without leaking the API key or breaking the page it lands on.
//
// The agent has the model API key, so anything it wrote may contain it: its text is redacted,
// checked against the key itself, cut, and shown only inside a code block.

// Any run of 20 or more token characters could be a key.
const LONG_TOKEN = /[A-Za-z0-9_-]{20,}/g;
const MIN_FENCE = 3;

// `keep` lists known, non-secret words that are long enough to look like a token, such as the
// change name (add-resource-read-api): a run equal to one of them is left as it is. The key
// itself is checked separately (containsKey), so keeping these words cannot let it through.
export function redact(text, keep = []) {
  const kept = keep instanceof Set ? keep : new Set(keep);
  return text.replace(LONG_TOKEN, (run) => (kept.has(run) ? run : '[redacted]'));
}

// The runs redact() would hide, found in text: for a `keep` set made of text that is already
// public, such as the files of a pushed branch, so that a review can name its identifiers.
export function longTokens(text) {
  return new Set(text.match(LONG_TOKEN) ?? []);
}

// Whether text contains the key raw, base64-encoded, or with everything but letters and digits
// removed: redact() only catches long runs of token characters, so a key split by spaces or
// punctuation would pass it.
export function containsKey(text, key) {
  if (!key) return false;
  const alnum = (s) => s.replace(/[^A-Za-z0-9]/g, '');
  const keyAlnum = alnum(key);
  return text.includes(key)
    || text.includes(Buffer.from(key, 'utf8').toString('base64'))
    || (keyAlnum !== '' && alnum(text).includes(keyAlnum));
}

// The last lines and characters of text, marked as cut when they are.
export function cut(text, maxLines, maxChars) {
  let lines = text.split('\n');
  let cutDone = false;
  if (lines.length > maxLines) {
    lines = lines.slice(-maxLines);
    cutDone = true;
  }
  let out = lines.join('\n');
  if (out.length > maxChars) {
    out = out.slice(-maxChars);
    cutDone = true;
  }
  return cutDone ? `[... cut ...]\n${out}` : out;
}

// A fenced code block that text cannot close: the fence is longer than any run of backticks in it.
// GitHub renders no @mention, link or HTML inside it.
export function fence(text) {
  const longest = Math.max(0, ...(text.match(/`+/g) ?? []).map((run) => run.length));
  const ticks = '`'.repeat(Math.max(MIN_FENCE, longest + 1));
  return `${ticks}text\n${text}\n${ticks}`;
}
