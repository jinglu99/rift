// A long text pasted into a message is kept apart from what was typed: the message carries it whole, after the typed
// words, between tags that tell the Agent and the screens where it starts and ends. internal/protocol/pasted.go reads
// the same form.

import { inSentence } from './projectref';
import { quoteBlock, readQuote, type Quote } from './quote';

const LONG_LINES = 5;
const LONG_CHARS = 1500;
// riftd takes requests of at most 1 MiB; the rest of the request needs a little of it.
const MOST_BYTES = (1 << 20) - 4096;

// quotes are what it quotes, when it does; they come before the pasted texts, which older versions look for at the end.
export type Message = { text: string; pastes: string[]; quotes?: Quote[] };

const lineCount = (text: string) => text.trimEnd().split('\n').length;

export const isLongPaste = (text: string) =>
  text.length > LONG_CHARS || lineCount(text) > LONG_LINES;

const tag = /<(?=(?:quoted_message|pasted_text)(?:_\d+)?[ >])/g;

// joinMessage is what is sent. What was typed never passes for a quote or a pasted text: only Rift says which task or
// whose words one holds (decision 0263). A project goes along only while the sentence names it.
export function joinMessage(message: Message): string {
  const typed = message.text.trim();
  const m = {
    ...message,
    ...(message.quotes ? { quotes: inSentence(message.quotes, typed) } : {}),
  };
  const msg = joined({ ...m, text: typed });
  if (typed.search(tag) < 0) return msg;
  const got = splitMessage(msg);
  return got.text === typed &&
    got.pastes.length === m.pastes.length &&
    (got.quotes?.length ?? 0) === (m.quotes?.length ?? 0)
    ? msg
    : joined({ ...m, text: typed.replace(tag, '＜') });
}

// A pasted text that holds the closing tag itself gets a tag of another name.
function joined({ text, pastes, quotes = [] }: Message): string {
  return [
    text,
    ...quotes.map(quoteBlock),
    ...pastes.map((p) => {
      let tag = 'pasted_text';
      for (let n = 2; p.includes(`</${tag}>`); n++) tag = `pasted_text_${n}`;
      return `<${tag}>\n${p}\n</${tag}>`;
    }),
  ]
    .filter(Boolean)
    .join('\n\n');
}

const open =
  /<(pasted_text(?:_\d+)?|quoted_message(?:_\d+)?)((?: [a-z]+="[^"\n]*")*)>\n/y;

type Blocks = { pastes: string[]; quotes: Quote[] };

// blocksFrom reads the blocks from at to the very end of msg, or null when anything else is there.
function blocksFrom(msg: string, at: number): Blocks | null {
  const out: Blocks = { pastes: [], quotes: [] };
  for (;;) {
    open.lastIndex = at;
    const m = open.exec(msg);
    const pasted = m?.[1].startsWith('pasted');
    if (!m || (pasted && m[2])) return null;
    const close = `\n</${m[1]}>`;
    // From the line break of the opening tag, so that an empty text is found too.
    const end = msg.indexOf(close, open.lastIndex - 1);
    if (end < 0) return null;
    const body = msg.slice(open.lastIndex, Math.max(open.lastIndex, end));
    if (pasted) out.pastes.push(body);
    else out.quotes.push(readQuote(m[2], body));
    at = end + close.length;
    if (at === msg.length) return out;
    if (!msg.startsWith('\n\n', at)) return null;
    at += 2;
  }
}

const said = (text: string, { pastes, quotes }: Blocks): Message => ({
  text,
  pastes,
  ...(quotes.length ? { quotes } : {}),
});

export function splitMessage(msg: string): Message {
  if (!/<\/(pasted_text|quoted_message)(_\d+)?>$/.test(msg))
    return { text: msg, pastes: [] };
  const first = msg.startsWith('<') ? blocksFrom(msg, 0) : null;
  if (first) return said('', first);
  for (let i = msg.indexOf('\n\n<'); i >= 0; i = msg.indexOf('\n\n<', i + 1)) {
    const blocks = blocksFrom(msg, i + 2);
    if (blocks) return said(msg.slice(0, i), blocks);
  }
  return { text: msg, pastes: [] };
}

// plainMessage is a message as somebody would copy it: what they wrote, without the tags and what they quoted.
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
  const { text, pastes, quotes = [] } = splitMessage(msg);
  // The sentence names the projects itself.
  const n = quotes.filter((q) => q.kind !== 'project').length;
  return [
    text,
    ...(n ? [`[引用 ${n} 条]`] : []),
    ...pastes.map((p) => `[${PASTED}，${pasteSize(p)}]`),
  ]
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
