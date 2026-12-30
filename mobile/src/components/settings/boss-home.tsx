import { prefsGroups } from '@shared/agentpick';
import { atItOf, bossFor } from '@shared/bosses';
import {
  homes,
  living,
  type OwnDevice,
  pageText,
  sleepNote,
  standing,
  standingText,
  startRequest,
} from '@shared/bosspage';
import { ago } from '@shared/devices';
import { routes } from '@shared/routes';
import { allows, loginHost, sourceOf } from '@shared/sources';
import { taskOf } from '@shared/state';
import type { Category, Task } from '@shared/types';
import { router } from 'expo-router';
import { useState } from 'react';

import { Face, useBosses } from '@/components/bosses';
import { Button } from '@/components/button';
import { Confirm } from '@/components/settings/confirm';
import { Pick } from '@/components/settings/pick';
import { Entry, Group, Note, Problem } from '@/components/setting-page';
import { Choice } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useNow } from '@/rift/use-now';
import { useProviders } from '@/rift/use-providers';

const SAME = '\n';

// BossHome is the boss itself: whether it works, on which device it lives, and the ways to start, move or pick it
// (decision 0213).
export function BossHome(props: {
  category: Category;
  own: OwnDevice[];
  read: OwnDevice;
  // Resolves with why it did not work, or null.
  onKeep(task: string): Promise<string | null>;
  onDone(): void;
}) {
  const { category: c, own, read } = props;
  const { interrupt } = useTaskStore();
  const bosses = useBosses();
  const [moving, setMoving] = useState(false);
  const [stopping, setStopping] = useState(false);
  const s = standing(c, own, read);
  const boss = bossFor(
    bosses,
    'home' in s ? { device: s.home.at, category_id: c.id } : undefined,
  );
  const going = boss ? atItOf(boss) : [];
  const say = standingText(c, s, boss?.running ?? 0);
  if (s.is === 'several') return <Several {...props} say={say} />;
  if (s.is === 'none' || moving)
    return (
      <Start
        {...props}
        now={'home' in s ? s.home : undefined}
        task={'home' in s ? s.task : ''}
        again={s.is !== 'none'}
        text={say.text}
        onCancel={() => setMoving(false)}
      />
    );
  const stopAll = async () => {
    const said: string[] = [];
    for (const t of going) {
      const e = await interrupt(t.device, t.id);
      if (e) said.push(`「${t.title}」没有停下：${e}`);
    }
    return said.join('\n') || null;
  };
  return (
    <Group>
      <Entry
        label={say.title}
        note={s.is === 'works' ? `住在“${s.home.name}”，那台要开着` : say.text}
        warn={say.warn}
        mark={<Face name={c.ways.name} avatar={c.avatar} size={36} />}
        onPress={
          s.is === 'works'
            ? () => router.push(taskHref(s.home.at, s.task))
            : undefined
        }
      />
      <Entry
        label={s.is === 'works' ? '换一个或换设备' : '换到别的设备'}
        note={s.is === 'works' ? '对话太长、想换模型或换台设备时用' : ''}
        icon="refresh"
        onPress={() => setMoving(true)}
      />
      {going.length > 0 && (
        <Entry
          label="全部停下"
          note={`它和它派出去的，有 ${going.length} 个在做或在等你`}
          icon="close"
          end={null}
          onPress={() => setStopping(true)}
        />
      )}
      {stopping && (
        <Confirm
          title={`停下${c.ways.name}和它派出去的？`}
          body="已经改的文件都留着，之后可以接着做。"
          action="全部停下"
          onYes={stopAll}
          onClose={() => setStopping(false)}
        />
      )}
    </Group>
  );
}

// Start has the boss begin, or a new one take over, on the device it is to live on.
function Start(props: {
  category: Category;
  own: OwnDevice[];
  read: OwnDevice;
  now?: OwnDevice;
  task: string;
  again: boolean;
  text: string;
  onDone(): void;
  onCancel(): void;
}) {
  const { category: c, now, again } = props;
  const { categories, state } = useTaskStore();
  const ask = useAsk();
  const [at, setAt] = useState<string>();
  const [model, setModel] = useState(SAME);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const { list, pick } = homes({ ...props, c, categories });
  const home = list.find((h) => h.own.at === (at ?? pick) && !h.no)?.own;
  const providers = useProviders(home?.at ?? '');
  const old = now && taskOf(state.tasks, now.at, props.task);
  const start = async () => {
    if (!home) return;
    const [provider_id = '', id = ''] = model.split('\n');
    setBusy(true);
    const r = await ask<Task>(
      routes.startBoss(
        home.at,
        c.id,
        startRequest(
          model === SAME ? undefined : { provider_id, model: id },
          old,
          again,
        ),
      ),
    );
    setBusy(false);
    if (!r.ok) return setError(r.error);
    props.onDone();
    router.push(taskHref(home.at, r.data.id));
  };
  return (
    <Group
      title={
        again ? `让${c.ways.name}住到哪台设备？` : `${c.ways.name}还没开始工作`
      }
      note={again ? pageText.move : props.text}
    >
      {list.map((h) => (
        <Choice
          key={h.own.at}
          label={h.own.name}
          sub={h.note}
          on={h.own === home}
          disabled={!!h.no}
          onPress={() => {
            setAt(h.own.at);
            // The other device has models of its own.
            setModel(SAME);
          }}
        />
      ))}
      {home && !home.server && <Note>{sleepNote(c.ways.name)}</Note>}
      <Pick
        label="用什么模型"
        value={model}
        options={[
          {
            value: SAME,
            label: again ? '和原来一样' : 'Claude Code 登录的账号',
          },
          ...prefsGroups(
            'claude-code',
            home?.d.info ?? null,
            providers.view,
          ).flatMap((g) =>
            g.models.length &&
            allows(
              c.models,
              sourceOf('claude-code', g.provider_id),
              providers.view,
              loginHost(home?.d.info, 'claude-code'),
            )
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
        onPick={setModel}
      />
      <Problem>{error}</Problem>
      <Button
        label={
          !again
            ? `让${c.ways.name}开始工作`
            : home && home === now
              ? '换一段新对话'
              : '换过去'
        }
        primary
        busy={busy}
        disabled={!home}
        onPress={() => void start()}
      />
      {again && <TextButton label="不换了" quiet onPress={props.onCancel} />}
    </Group>
  );
}

// Several has the user pick which of them to keep; each goes on in its own ways until then.
function Several(props: {
  category: Category;
  own: OwnDevice[];
  say: { title: string; text: string };
  onKeep(task: string): Promise<string | null>;
}) {
  const { category: c } = props;
  const { state } = useTaskStore();
  const now = useNow();
  const [at, setAt] = useState('');
  const [busy, setBusy] = useState(false);
  const list = living(c, props.own, state.tasks, (iso) => ago(iso, now));
  const pick =
    list.find((b) => b.task === at) ??
    list.find((b) => b.task === c.boss_task_id) ??
    list[0];
  return (
    <Group
      title={props.say.title}
      note="没选的那个对话归档，不会删除。每台设备上手动选过的项目都保留。"
    >
      <Note>{props.say.text}</Note>
      {list.map((b) => (
        <Choice
          key={b.task}
          label={b.at}
          sub={b.note}
          on={b === pick}
          onPress={() => setAt(b.task)}
        />
      ))}
      {!!pick?.own?.online && (
        <TextButton
          label="看它的对话"
          quiet
          onPress={() => router.push(taskHref(pick.own!.at, pick.task))}
        />
      )}
      <Button
        label={`就用 ${pick?.own?.name ?? '这台设备'} 上的`}
        primary
        busy={busy}
        onPress={async () => {
          setBusy(true);
          await props.onKeep(pick.task);
          setBusy(false);
        }}
      />
    </Group>
  );
}
