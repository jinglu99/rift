import { prefsGroups } from '@shared/agentpick';
import { bossTitle } from '@shared/bosses';
import { ownMachines } from '@shared/devices';
import { modeName } from '@shared/format';
import { styles as ways, workerModes } from '@shared/hub';
import { projectLabels } from '@shared/projects';
import { type Route, routes } from '@shared/routes';
import { categoryDesc } from '@shared/settingsnav';
import type {
  BossStyle,
  Category,
  PermissionMode,
  Task,
  WaysChange,
} from '@shared/types';
import { router } from 'expo-router';
import { useEffect, useState } from 'react';
import { View } from 'react-native';

import { Face } from '@/components/bosses';
import { Button } from '@/components/button';
import { Pick } from '@/components/settings/pick';
import {
  Entry,
  Group,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { Choice, Segments, SheetSwitch } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { TextPrompt } from '@/components/text-prompt';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk, useRead } from '@/rift/use-ask';
import { useProviders } from '@/rift/use-providers';

const HANDS = [1, 2, 3, 4, 5, 6, 7, 8];
const QUIET = ['', '22:00-08:00', '22:00-09:00', '23:00-09:00', '00:00-10:00'];
const quietName = (q: string) => (q ? q.replace('-', ' 到 ') : '不设');

type Typing =
  | 'name'
  | 'category'
  | 'talk'
  | 'batch'
  | 'wish'
  | 'new category'
  | '';

// BossesPage is how the bosses on one device work: what is theirs, and their ways (decision 0204).
export function BossesPage() {
  const { devices, projects, putCategories } = useTaskStore();
  const own = ownMachines(devices ?? []).filter((d) => d.online);
  const [on, setOn] = useState('');
  const device = own.find((d) => d.info.device_id === on) ?? own[0];
  const id = device?.info.device_id ?? '';
  const read = useRead<Category[]>(id ? routes.categories(id) : null);
  const [at, setAt] = useState('');
  const [error, setError] = useState('');
  const [typing, setTyping] = useState<Typing>('');
  const ask = useAsk();
  const list = read.data;
  useEffect(() => {
    if (id && list) putCategories(id, list);
  }, [id, list, putCategories]);
  const c = list?.find((x) => x.id === at) ?? list?.[0];
  const run = async (route: Route) => {
    const r = await ask<Category>(route);
    setError(r.ok ? '' : r.error);
    // Another category may have lost a project to this one.
    if (r.ok) await read.reload();
    return r.ok ? null : r.error;
  };
  const change = (w: WaysChange) =>
    c
      ? run(routes.updateCategory(id, c.id, { ways: w }))
      : Promise.resolve(null);
  const labels = projectLabels(projects[id] ?? []);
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
      <Note>{categoryDesc('bosses', 'phone')}</Note>
      {devices !== null && !device && <Note>你的电脑和服务器都不在线。</Note>}
      {own.length > 1 && (
        <Pick
          label="设备"
          icon="monitor"
          value={id}
          options={own.map((d) => ({
            value: d.info.device_id,
            label: d.info.name,
          }))}
          onPick={(v) => {
            setError('');
            setOn(v);
          }}
        />
      )}
      <Problem>{error || read.error}</Problem>
      {list && c && (
        <View key={`${id} ${c.id}`}>
          <Group title="分类">
            <Segments
              label="分类"
              options={list.map((x) => [x.id, x.name] as const)}
              value={c.id}
              onPick={setAt}
            />
          </Group>
          <Start
            key={c.id}
            category={c}
            device={id}
            onDone={() => void read.reload()}
          />
          <Group title="名字">
            <Entry
              label="总管的名字"
              value={c.ways.name}
              onPress={() => setTyping('name')}
            />
            <Entry
              label="分类的名字"
              value={c.name}
              onPress={() => setTyping('category')}
            />
          </Group>
          <Group
            title="管哪些项目"
            note="一个项目只归一个总管。没选的项目，哪个总管都看不到。"
          >
            {[...labels].map(([path, name]) => {
              const other = list.find(
                (x) => x !== c && x.projects.includes(path),
              );
              return (
                <SheetSwitch
                  key={path}
                  label={name}
                  note={other && `现在归${other.ways.name}管`}
                  on={c.projects.includes(path)}
                  onChange={(yes) =>
                    void run(
                      routes.updateCategory(id, c.id, {
                        projects: yes
                          ? [...c.projects, path]
                          : c.projects.filter((p) => p !== path),
                      }),
                    )
                  }
                />
              );
            })}
            {labels.size === 0 && <Note>这台设备上还没有项目。</Note>}
          </Group>
          <Group title="做事风格">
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
          <Note>
            不管怎么设置，它都不能替你批准，也看不到别的分类的任务和记忆。
          </Note>
          {c.can_undo && (
            <Entry
              label="撤销上一次修改"
              icon="rewind"
              end={null}
              onPress={() => void run(routes.undoCategory(id, c.id))}
            />
          )}
          <Entry
            label="新分类"
            icon="plus"
            end={null}
            onPress={() => setTyping('new category')}
          />
          {typing === 'name' &&
            prompt('总管的名字', c.ways.name, (name) => change({ name }))}
          {typing === 'category' &&
            prompt('分类的名字', c.name, (name) =>
              run(routes.updateCategory(id, c.id, { name })),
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
          {typing === 'new category' &&
            prompt('新分类的名字', '', (name) =>
              // Its boss can be called something else right after.
              run(
                routes.makeCategory(id, {
                  name,
                  ways: { name: `小${name[0]}` },
                }),
              ),
            )}
        </View>
      )}
    </SettingPage>
  );
}

// Start opens a boss's conversation for the first time, or has another one take over.
function Start(props: { category: Category; device: string; onDone(): void }) {
  const { category: c, device } = props;
  const { devices } = useTaskStore();
  const ask = useAsk();
  const there = !!c.boss_task_id;
  const [again, setAgain] = useState(false);
  const [pick, setPick] = useState('\n');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const providers = useProviders(device);
  const info = devices?.find((d) => d.info.device_id === device)?.info ?? null;
  const go = (id: string) => router.push(taskHref(device, id));
  if (there && !again)
    return (
      <Group title={bossTitle(c)}>
        <Entry
          label={`${c.ways.name}在工作`}
          note="点这里打开它的会话"
          mark={<Face name={c.ways.name} size={36} />}
          onPress={() => go(c.boss_task_id!)}
        />
        <Entry
          label="换一个新的"
          note="对话太长或者想换模型时用。设置、记忆和派出去的事都由新的接手"
          icon="refresh"
          end={null}
          onPress={() => setAgain(true)}
        />
      </Group>
    );
  const start = async () => {
    const [provider_id, model] = pick.split('\n');
    setBusy(true);
    const r = await ask<Task>(
      routes.startBoss(device, c.id, {
        fresh: there,
        ...(provider_id ? { provider_id } : {}),
        ...(model ? { model } : {}),
      }),
    );
    setBusy(false);
    if (!r.ok) return setError(r.error);
    props.onDone();
    go(r.data.id);
  };
  return (
    <Group
      title={bossTitle(c)}
      note={
        there
          ? '原来的对话归档，设置、记忆和派出去的事都由新的接手。'
          : `你跟${c.ways.name}说要做什么，它拆开派给几个 Agent，做完合在一起检查，再告诉你可以测了。它只管你选给它的项目。`
      }
    >
      <Pick
        label="用什么模型"
        value={pick}
        options={[
          {
            value: '\n',
            label: there ? '和原来一样' : 'Claude Code 登录的账号',
          },
          ...prefsGroups('claude-code', info, providers.view).flatMap((g) =>
            g.models.length
              ? [
                  { heading: g.title },
                  ...g.models.map((m) => ({
                    value: `${g.provider_id}\n${m.id}`,
                    label: m.label,
                  })),
                ]
              : [],
          ),
        ]}
        onPick={setPick}
      />
      <Problem>{error}</Problem>
      <Button
        label={there ? `换一个新的${c.ways.name}` : `让${c.ways.name}开始工作`}
        primary
        busy={busy}
        onPress={() => void start()}
      />
      {there && (
        <TextButton label="不换了" quiet onPress={() => setAgain(false)} />
      )}
    </Group>
  );
}
