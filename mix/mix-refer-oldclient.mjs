// What earlier apps make of a message that today's app writes.
import { execSync } from 'node:child_process'; import { createRequire } from 'node:module';
const [src, ...versions] = process.argv.slice(2);
const load = (root, name, tag) => { execSync(`npx --yes esbuild@0.25.0 ${root}/shared/${name}.ts --bundle --format=cjs --platform=node --outfile=/tmp/old/${tag}-${name}.cjs`, { stdio: 'pipe' }); return createRequire(import.meta.url)(`/tmp/old/${tag}-${name}.cjs`); };
let bad = 0; const want = (ok, what) => { console.log(ok ? 'ok  ' : 'FAIL', what); if (!ok) bad = 1; };
const now = { ...load('.', 'pasted', 'new'), ...load('.', 'projectref', 'new') };
const offer = { key: 'k', name: 'web-app', label: 'web-app', repo: 'example.com/shop/web-app', places: [{ id: 'd', device: '书房 Mac', path: '/code/web-app', online: true }] };
const { quotes, label } = now.withProject([{ by: '小北', text: '好' }], offer, undefined, new Date());
const msg = now.joinMessage({ text: `看看「${label}」`, pastes: ['日志'], quotes });
for (const v of versions) {
  const { splitMessage, messageLine } = load(`${src}/${v}`, 'pasted', v), { quoteFrom, quoteLook } = load(`${src}/${v}`, 'quote', v);
  const got = splitMessage(msg); const q = got.quotes?.[1];
  want(got.text === '看看「web-app」' && got.pastes[0] === '日志' && got.quotes?.length === 2 && q.text.includes('路径 /code/web-app'), `${v} reads it: ${got.text}`);
  want(!/undefined|quoted_message/.test(quoteFrom(q) + quoteLook(q).line), `${v} shows “${quoteFrom(q)}”: ${quoteLook(q).line}`); console.log('     ', messageLine(msg));
}
process.exit(bad);
