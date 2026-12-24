// A long text pasted into a message is kept apart from what was typed: the message carries it whole, after the typed
// words, between tags that tell the Agent and the screens where it starts and ends. internal/protocol/pasted.go reads
// the same form.

const LONG_LINES = 20;
const LONG_CHARS = 1500;
// riftd takes requests of at most 1 MiB; the rest of the request needs a little of it.
const MOST_BYTES = (1 << 20) - 4096;

export type Message = { text: string; pastes: string[] };

const lineCount = (text: string) => text.trimEnd().split('\n').length;

export const isLongPaste = (text: string) =>
  text.length > LONG_CHARS || lineCount(text) > LONG_LINES;

// joinMessage is what is sent. A pasted text that holds the closing tag itself gets a tag of another name.
export function joinMessage({ text, pastes }: Message): string {
  return [
    text.trim(),
    ...pastes.map((p) => {
      let tag = 'pasted_text';
      for (let n = 2; p.includes(`</${tag}>`); n++) tag = `pasted_text_${n}`;
      return `<${tag}>\n${p}\n</${tag}>`;
    }),
  ]
    .filter(Boolean)
    .join('\n\n');
}

const open = /<(pasted_text(?:_\d+)?)>\n/y;

// blocksFrom reads the pasted texts from at to the very end of msg, or null when anything else is there.
function blocksFrom(msg: string, at: number): string[] | null {
  const out: string[] = [];
  for (;;) {
    open.lastIndex = at;
    const m = open.exec(msg);
    if (!m) return null;
    const close = `\n</${m[1]}>`;
    // From the line break of the opening tag, so that an empty text is found too.
    const end = msg.indexOf(close, open.lastIndex - 1);
    if (end < 0) return null;
    out.push(msg.slice(open.lastIndex, Math.max(open.lastIndex, end)));
    at = end + close.length;
    if (at === msg.length) return out;
    if (!msg.startsWith('\n\n', at)) return null;
    at += 2;
  }
}

export function splitMessage(msg: string): Message {
  if (!/<\/pasted_text(_\d+)?>$/.test(msg)) return { text: msg, pastes: [] };
  const first = msg.startsWith('<pasted_text') ? blocksFrom(msg, 0) : null;
  if (first) return { text: '', pastes: first };
  for (
    let i = msg.indexOf('\n\n<pasted_text');
    i >= 0;
    i = msg.indexOf('\n\n<pasted_text', i + 1)
  ) {
    const pastes = blocksFrom(msg, i + 2);
    if (pastes) return { text: msg.slice(0, i), pastes };
  }
  return { text: msg, pastes: [] };
}

// plainMessage is a message as somebody would copy it, without the tags.
export function plainMessage(msg: string): string {
  const { text, pastes } = splitMessage(msg);
  return [text, ...pastes].filter(Boolean).join('\n\n');
}

export const PASTED = '复制的文本';

export function pasteSize(paste: string): string {
  const n = lineCount(paste);
  return n > 1 ? `${n} 行` : `${[...paste].length} 字`;
}

// messageLine is a message on one line, for lists.
export function messageLine(msg: string): string {
  const { text, pastes } = splitMessage(msg);
  return [text, ...pastes.map((p) => `[${PASTED}，${pasteSize(p)}]`)]
    .filter(Boolean)
    .join(' ');
}

// takePaste finds a long text that came in at once between two states of an input, for inputs that do not tell of
// pasting; text is what the input keeps.
export function takePaste(
  before: string,
  after: string,
): { text: string; paste: string } | null {
  if (!isLongPaste(after)) return null;
  const most = Math.min(before.length, after.length);
  let head = 0;
  while (head < most && before[head] === after[head]) head++;
  let tail = 0;
  while (
    tail < most - head &&
    before[before.length - 1 - tail] === after[after.length - 1 - tail]
  )
    tail++;
  const paste = after.slice(head, after.length - tail);
  if (!isLongPaste(paste)) return null;
  return {
    text: after.slice(0, head) + after.slice(after.length - tail),
    paste,
  };
}

// messageProblem says why a message cannot be sent as it is.
export function messageProblem(msg: string): string | null {
  // A character takes three bytes at most, or six when it has to be escaped.
  if (msg.length * 6 <= MOST_BYTES) return null;
  return new TextEncoder().encode(JSON.stringify(msg)).length > MOST_BYTES
    ? '文字太长，一条消息最多约 1 MB。把长的部分存成文件，再作为附件发送'
    : null;
}
