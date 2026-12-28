import { type DeviceCategories, dutyOf } from '@shared/bosses';
import {
  deviceRows,
  type HeldProject,
  type OwnDevice,
  ownDevices,
  pageText,
  type ProjectRow,
  projectRows,
  readFrom,
  unseen,
} from '@shared/bosspage';
import { modeName } from '@shared/format';
import { styles as ways, workerModes } from '@shared/hub';
import { type Route, routes } from '@shared/routes';
import type {
  BossStyle,
  Category,
  CategoryChange,
  PermissionMode,
  WaysChange,
} from '@shared/types';
import { ruled, TOO_OLD, toggled, whereText, widened } from '@shared/where';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { View } from 'react-native';

import { Face } from '@/components/bosses';
import { Button } from '@/components/button';
import { AvatarSheet } from '@/components/settings/avatar-sheet';
import { BossHome } from '@/components/settings/boss-home';
import { Pick } from '@/components/settings/pick';
import {
  Entry,
  Fact,
  Group,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { Choice, Segments, Sheet } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { TextPrompt } from '@/components/text-prompt';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';

const HANDS = [1, 2, 3, 4, 5, 6, 7, 8];
const QUIET = ['', '22:00-08:00', '22:00-09:00', '23:00-09:00', '00:00-10:00'];
const quietName = (q: string) => (q ? q.replace('-', ' 到 ') : '不设');
// How often the page looks again: what another device changes comes with no notice.
const AGAIN = 5_000;

type Typing = 'name' | 'duty' | 'talk' | 'batch' | 'wish' | 'new boss' | '';

type Move = { places: HeldProject[]; to?: Category; say: string };

// BossesPage is how the bosses work: one for each kind of business, the same on all of the user's devices (decision
// 0213). What says where the work may be done is only shown; it is changed on a computer.
export function BossesPage() {
  const { devices, categories, putCategories } = useTaskStore();
  const own = useMemo(() => ownDevices(devices ?? [], ''), [devices]);
  const read = readFrom(own, categories);
  const [at, setAt] = useState('');
  const [error, setError] = useState('');
  const [typing, setTyping] = useState<Typing>('');
  const [moving, setMoving] = useState<Move>();
  const [looking, setLooking] = useState(false);
  const ask = useAsk();
  const online = own
    .filter((o) => o.online)
    .map((o) => o.at)
    .join('\n');
  const load = useCallback(
    (only?: string) =>
      Promise.all(
        (only ? [only] : online.split('\n').filter(Boolean)).map(async (d) => {
          const r = await ask<Category[]>(routes.categories(d));
          if (r.ok) putCategories(d, r.data);
          return r.ok ? '' : r.error;
        }),
      ),
    [online, ask, putCategories],
  );
  useEffect(() => {
    // One device alone may be too old to have any.
    void load().then((said) =>
      setError(said.every(Boolean) ? (said[0] ?? '') : ''),
    );
    const t = setInterval(() => void load(), AGAIN);
    return () => clearInterval(t);
  }, [load]);

  const list = read && categories[read.at];
  const c = list?.find((x) => x.id === at) ?? list?.[0];
  const run = async (
    route: Route,
    on: string,
    then?: (c: Category) => void,
  ) => {
    const r = await ask<Category>(route);
    setError(r.ok ? '' : r.error);
    // Another category may have lost a project to this one.
    if (r.ok) await load(on);
    if (r.ok) then?.(r.data);
    return r.ok ? null : r.error;
  };
  const rule = (req: CategoryChange) =>
    c && read
      ? run(routes.updateCategory(read.at, c.id, req), read.at)
      : Promise.resolve(null);
  const change = (w: WaysChange) => rule({ ways: w });
  // put moves projects, each on the device it is on, to a category or out of the one they are in.
  const put = async (places: HeldProject[], to?: Category) => {
    for (const p of places) {
      const there = categories[p.own.at]?.find(
        (x) => x.id === (to ?? p.category)?.id,
      );
      if (!there)
        return setError(`${p.own.name} 还不知道这个总管，过一会儿再试`);
      const e = await run(
        routes.updateCategory(p.own.at, there.id, {
          projects: toggled(there.projects, p.path, !!to),
        }),
        p.own.at,
      );
      if (e) return setError(`${p.own.name}：${e}`);
    }
  };
  const move = (row: ProjectRow, to?: Category) => {
    const say = widened(row.places[0]?.category, to, row.name);
    if (say) setMoving({ places: row.places, to, say });
    else void put(row.places, to);
  };
  const close = () => setTyping('');
  const prompt = (
    title: string,
    initial: string,
    onSave: (v: string) => Promise<string | null>,
  ) => (
    <TextPrompt
      title={title}
      label={title}
      initial={initial}
      onSave={(v) =>
        v.trim() ? onSave(v.trim()) : Promise.resolve('不能空着')
      }
      onClose={close}
    />
  );
  const quiet =
    c?.ways.quiet_from && c.ways.quiet_to
      ? `${c.ways.quiet_from}-${c.ways.quiet_to}`
      : '';

  return (
    <SettingPage title="总管">
      <Note>{pageText.lead}</Note>
      {devices !== null && !read && <Note>你的电脑和服务器都不在线。</Note>}
      <Problem>{error}</Problem>
      {list && c && read && (
        <View key={c.id}>
          <Group>
            <Segments
              label="总管"
              options={list.map((x) => [x.id, x.ways.name] as const)}
              value={c.id}
              onPick={setAt}
            />
          </Group>
          <BossHome
            category={c}
            own={own}
            read={read}
            onKeep={(keep_boss) => rule({ keep_boss })}
            onDone={() => void load()}
          />
          <Group>
            <Entry
              label="名字"
              value={c.ways.name}
              onPress={() => setTyping('name')}
            />
            {/* An older riftd keeps none. */}
            {c.avatar && (
              <Entry
                label="头像"
                mark={<Face name={c.ways.name} avatar={c.avatar} size={28} />}
                onPress={() => setLooking(true)}
              />
            )}
            <Entry
              label="负责什么"
              value={dutyOf(c) || '没写'}
              onPress={() => setTyping('duty')}
            />
          </Group>
          {looking && (
            <AvatarSheet
              name={c.ways.name}
              avatar={c.avatar}
              onPick={(avatar) => rule({ avatar })}
              onClose={() => setLooking(false)}
            />
          )}
          <Holds category={c} own={own} categories={categories} onMove={move} />
          {ruled(c) ? (
            <>
              {c.clash && (
                <Group title="看一下" note={whereText.clash}>
                  <Entry
                    label="没问题，就这样"
                    icon="check"
                    end={null}
                    onPress={() => void rule({ settled: true })}
                  />
                </Group>
              )}
              <Doers category={c} own={own} categories={categories} />
            </>
          ) : (
            <Note>{TOO_OLD}</Note>
          )}
          <Group title="怎么做事">
            {(Object.keys(ways) as BossStyle[]).map((s) => (
              <Choice
                key={s}
                label={ways[s].name}
                sub={ways[s].desc}
                on={c.ways.style === s}
                onPress={() => void change({ style: s })}
              />
            ))}
          </Group>
          <Group title="细节">
            <Pick
              label="派出去的权限"
              note={workerModes[c.ways.worker_mode]}
              value={c.ways.worker_mode}
              options={(Object.keys(modeName) as PermissionMode[]).map((m) => ({
                value: m,
                label: modeName[m],
                sub: workerModes[m],
              }))}
              onPick={(worker_mode) => void change({ worker_mode })}
            />
            <Pick
              label="同时最多做几件"
              note="Rift 会拦住超出的"
              value={String(c.ways.hands)}
              options={HANDS.map((n) => ({
                value: String(n),
                label: `${n} 件`,
              }))}
              onPick={(n) => void change({ hands: Number(n) })}
            />
            <Entry
              label="说话"
              value={c.ways.talk}
              onPress={() => setTyping('talk')}
            />
            <Entry
              label="合并"
              value={c.ways.batch}
              onPress={() => setTyping('batch')}
            />
            <Pick
              label="免打扰"
              note="这段时间只有它要问你的和出错的才弹通知"
              value={quiet}
              shown={quietName(quiet)}
              options={QUIET.map((q) => ({ value: q, label: quietName(q) }))}
              onPick={(q) => void change({ quiet: q })}
            />
          </Group>
          <Group
            title="你的要求"
            note="用平常的话写就行，它会尽量做到。在对话里说“以后都这样”，也会记到这里。"
          >
            {c.ways.wishes.map((w) => (
              <Entry
                key={w}
                label={w}
                end={
                  <TextButton
                    label="去掉"
                    quiet
                    onPress={() => void change({ drop_wish: w })}
                  />
                }
              />
            ))}
            <Entry
              label="加一条"
              icon="plus"
              end={null}
              onPress={() => setTyping('wish')}
            />
          </Group>
          <Note>{pageText.end}</Note>
          {c.can_undo && (
            <Entry
              label="撤销上一次修改"
              icon="rewind"
              end={null}
              onPress={() =>
                void run(routes.undoCategory(read.at, c.id), read.at)
              }
            />
          )}
          <Entry
            label="新总管"
            icon="plus"
            end={null}
            onPress={() => setTyping('new boss')}
          />
          {typing === 'name' &&
            prompt('总管的名字', c.ways.name, (name) => change({ name }))}
          {typing === 'duty' && (
            <TextPrompt
              title="负责什么"
              label="负责什么，可以空着"
              initial={dutyOf(c)}
              onSave={(name) => rule({ name: name.trim() })}
              onClose={close}
            />
          )}
          {typing === 'talk' &&
            prompt('给你看的话写多长、多细', c.ways.talk, (talk) =>
              change({ talk }),
            )}
          {typing === 'batch' &&
            prompt('攒多少再一起检查', c.ways.batch, (batch) =>
              change({ batch }),
            )}
          {typing === 'wish' &&
            prompt('加一条要求', '', (add_wish) => change({ add_wish }))}
          {moving && (
            <Sheet
              label="移过去？"
              title="移过去？"
              onClose={() => setMoving(undefined)}
            >
              <Note>{moving.say}</Note>
              <Button
                label="移过去"
                primary
                onPress={() => {
                  setMoving(undefined);
                  void put(moving.places, moving.to);
                }}
              />
              <TextButton
                label="取消"
                quiet
                onPress={() => setMoving(undefined)}
              />
            </Sheet>
          )}
          {typing === 'new boss' &&
            prompt('新总管的名字', '', (name) =>
              // An older riftd needs both.
              run(
                routes.makeCategory(read.at, { name, ways: { name } }),
                read.at,
                (made) => setAt(made.id),
              ),
            )}
        </View>
      )}
    </SettingPage>
  );
}

const places = (r: ProjectRow) =>
  [...new Set(r.places.map((p) => p.own.name))].join('、');

// Holds is what belongs to the boss, of all devices.
function Holds(props: {
  category: Category;
  own: OwnDevice[];
  categories: DeviceCategories;
  onMove(row: ProjectRow, to?: Category): void;
}) {
  const { category: c } = props;
  const { projects, same } = useTaskStore();
  const [open, setOpen] = useState(false);
  const rows = (pick: (x: Category | undefined) => boolean) =>
    projectRows({ ...props, projects, same, pick });
  const mine = rows((x) => x?.id === c.id);
  const free = rows((x) => !x);
  const others = rows((x) => !!x && x.id !== c.id);
  const away = unseen(props.own, props.categories);
  const line = (r: ProjectRow) => {
    const here = r.places[0]?.category?.id === c.id;
    const boss = r.places[0]?.category?.ways.name;
    const how = r.auto
      ? '自动归类'
      : r.away
        ? '离线'
        : here
          ? '手动选的'
          : boss && `现在归${boss}`;
    return (
      <Entry
        key={r.key}
        label={r.name}
        note={[places(r), how].filter(Boolean).join(' · ')}
        end={
          r.auto || r.away ? null : (
            <TextButton
              label={here ? '移出' : `归${c.ways.name}`}
              quiet
              onPress={() => props.onMove(r, here ? undefined : c)}
            />
          )
        }
      />
    );
  };
  return (
    <Group
      title="管哪些项目"
      note={
        away.length
          ? `${away.join('、')} 离线，上线后才能看到那里的项目。`
          : undefined
      }
    >
      {!!c.repos?.length && (
        <Note>{pageText.repos(c) + c.repos.join('、')}</Note>
      )}
      {mine.map(line)}
      {mine.length === 0 && <Note>还没有项目。</Note>}
      {free.length + others.length > 0 && (
        <Entry
          label={
            free.length ? pageText.free(free.length) : '从别的总管那里移过来'
          }
          note={free.length ? pageText.freeNote : ''}
          value={open ? '收起' : '展开'}
          end={null}
          onPress={() => setOpen(!open)}
        />
      )}
      {open && [...free, ...others].map(line)}
    </Group>
  );
}

// Doers is which devices do this kind of work, and which begin some by themselves.
function Doers(props: {
  category: Category;
  own: OwnDevice[];
  categories: DeviceCategories;
}) {
  const { category: c } = props;
  return (
    <Group
      title="哪些设备能干活"
      note={`${pageText.devices(c)}。仓库地址、能干活的设备和专用的技能在电脑上改。`}
    >
      {deviceRows({ c, own: props.own, categories: props.categories, rows: [] })
        // Where the boss lives is said by the line of the boss as well.
        .map((d) => (
          <Fact
            key={d.id || 'here'}
            name={d.name}
            value={[d.note, d.auto?.on && pageText.auto, d.on ? '能' : '不能']
              .filter(Boolean)
              .join(' · ')}
          />
        ))}
      <Fact name={pageText.anyNew} value={c.devices?.length ? '不能' : '能'} />
    </Group>
  );
}
