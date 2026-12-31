// Runs the code an earlier app has for the board and for a conversation over what it got from the new Rift.
import { execSync } from 'node:child_process';
import { readFileSync, existsSync } from 'node:fs';
import { isDeepStrictEqual } from 'node:util';
import { createRequire } from 'node:module';
const [src, out, version] = process.argv.slice(2);
const load = (name) => {
  execSync(`npx --yes esbuild@0.25.0 ${src}/${version}/shared/${name}.ts --bundle --format=cjs --platform=node --outfile=${out}/${version}-${name}.cjs`, { stdio: 'inherit' });
  return createRequire(import.meta.url)(`${out}/${version}-${name}.cjs`);
};
const read = (name) => JSON.parse(readFileSync(`${out}/${version}-${name}.json`, 'utf8'));
let bad = 0;
const want = (ok, what) => { console.log(ok ? 'ok  ' : 'FAIL', version, what); if (!ok) bad = 1; };
if (!existsSync(`${out}/${version}-events.json`)) { console.log('nothing was kept'); process.exit(1); }
const board = load('board'), state = load('state');

const evs = read('events');
const known = evs.filter((e) => e.type !== 'settled');
want(known.length === evs.length - 2, `the conversation holds two settled events (${evs.length - known.length})`);
for (const f of ['conversation', 'feed', 'queueOf', 'pendingRequests', 'initPending'])
  want(isDeepStrictEqual(state[f](evs), state[f](known)), `${f} is as without them`);
want(state.conversation(evs).length > 4, `the conversation shows ${state.conversation(evs).length} blocks`);

const now = new Date();
const thing = (file, title) => board.things({ here: read(file) }).find((t) => t.title === title);
const place = (t) => (board.placeOf ? board.placeOf(t) : t.column);
const show = (t) => ({ place: place(t), note: board.noteOf(t, now), end: board.endOf?.(t), acts: board.actsOf(t).main.map((a) => a.label), column: Object.entries(board.columnsOf([t])).filter(([, l]) => l.length).map(([k]) => k) });
const over = show(thing('settled', '短信服务对比')), aside = show(thing('settled', '插件市场方案'));
console.log(JSON.stringify({ over, aside }));
want(over.place === 'done' && over.column[0] === 'done' && over.acts.includes('还有问题'), 'what is over is under 已结束 and can be taken up');
want(aside.place === 'later' && aside.note.includes('先不做') && aside.acts.includes('拿出来做'), 'what was put aside is under 暂时不做 with the words');
want(isDeepStrictEqual(Object.keys(board.changeFor(thing('settled', '插件市场方案'), 'next')).sort(), ['remind_at', 'state', 'version']), 'it takes it back by the change the test sent');
for (const title of ['短信服务对比', '插件市场方案']) {
  const b = show(thing('back', title));
  console.log(JSON.stringify(b));
  want(b.place === 'you' && b.acts.includes('没问题'), `${title} is under 等你 again`);
}
process.exit(bad);
