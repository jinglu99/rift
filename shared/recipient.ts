import type { ModelPick, PickPlace } from './agentpick';

// Who gets a conversation, as told before it goes there (decisions 0265 and 0267). No agent is known by name here.

// Fact is one line of what the user is told before a switch; strong is the part that must not be missed.
export type Fact = { strong?: string; text: string };

const loopback = /^(localhost|127(\.\d+){3}|\[::1\])$/;

type Recipient = { id: string; says: string; here?: boolean };

export const led = (name: string) => (/^[!-~]/.test(name) ? ` ${name}` : name);
// amid is a name within a Chinese sentence.
export const amid = (name: string) => led(name) + (/[!-~]$/.test(name) ? ' ' : '');

// hostname leaves out the port: the same server is the same recipient.
const hostname = (at: string | undefined): string =>
  (at ?? '').replace(/:\d+$/, '').toLowerCase();

// recipient is who gets what is said with a pick: what matters is where its model is, not which agent it is.
function recipient(p: ModelPick, place: PickPlace): Recipient {
  if (!p.provider_id) {
    const id = `login:${p.agent}`;
    // The user may have set a login to go elsewhere than to its maker (decision 0265).
    const info = place.hosts[0]?.info?.agents?.find(
      (a) => a.kind === p.agent,
    );
    const set = info?.sends_to;
    if (set) return { id: hostname(set.to) || id, says: set.to ?? '' };
    return { id, says: info?.card?.company ?? '' };
  }
  const v = place.providers?.providers.find(
    (x) => x.provider.id === p.provider_id,
  )?.provider;
  let host = '';
  try {
    host = new URL(v?.base_url ?? '').hostname;
  } catch {
    // Without an address its name says what is known.
  }
  const id = `provider:${p.provider_id}`;
  if (!v) return { id, says: '' };
  if (loopback.test(host)) return { id, says: '', here: true };
  return {
    id: host || id,
    says: host ? `「${v.name}」（${host}）` : `「${v.name}」`,
  };
}

// goesTo is what the user is told of where a conversation goes with p, when that is not where it went with from.
export function goesTo(p: ModelPick, from: ModelPick, place: PickPlace): Fact | null {
  const to = recipient(p, place);
  const was = recipient(from, place);
  if (to.id === was.id) return null;
  if (to.here) return { text: '前面的对话留在那台设备上，不发到外面' };
  if (!to.says)
    return {
      strong: '不知道内容会发给谁',
      text: '，前面的对话和你贴过的内容都会发过去',
    };
  return {
    strong: `前面的对话会发给${led(to.says)}`,
    text: '，包括你贴过的内容',
  };
}

