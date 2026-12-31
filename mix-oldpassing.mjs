// Runs the code an earlier app has for a conversation, its numbers and notifications over what today's riftd wrote.
import { execSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { isDeepStrictEqual } from 'node:util';
import { createRequire } from 'node:module';
const [src, out, version] = process.argv.slice(2);
const load = (name) => {
  execSync(`npx --yes esbuild@0.25.0 ${src}/${version}/shared/${name}.ts --bundle --format=cjs --platform=node --outfile=${out}/${version}-${name}.cjs`, { stdio: 'inherit' });
  return createRequire(import.meta.url)(`${out}/${version}-${name}.cjs`);
};
let bad = 0;
const want = (ok, what) => { console.log(ok ? 'ok  ' : 'FAIL', version, what); if (!ok) bad = 1; };
const { events, task } = JSON.parse(readFileSync(`${out}/${version}-passing.json`, 'utf8'));
const plain = events.map(({ word, ...e }) => e);
const state = load('state'), notify = load('notify');
want(events.some((e) => e.word === 'progress'), 'there is a turn that asks nothing');
want(isDeepStrictEqual(state.conversation(events), state.conversation(plain)), 'it shows all of it as ever');
const said = state.conversation(events).filter((b) => b.kind === 'say').map((b) => b.text).join('\n');
want(events.filter((e) => e.type === 'assistant_text').every((e) => said.includes(e.text)), 'nothing said is missing');
const ctx = { enabled: true, muted: new Set(), viewing: null, focused: false };
const note = notify.noteFor('running', { ...task, device: '', key: task.id }, ctx);
want(note === null, 'it does not notify of what asks nothing');
process.exit(bad);
