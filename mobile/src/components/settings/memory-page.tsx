import {
  bossScopes,
  groupNote,
  legacyLeft,
  legacyPicked,
  maxSummary,
  maxTitle,
  type MemoryAt,
  memoryBy,
  memoryDeviceDot,
  memoryDeviceText,
  memoryLead,
  memoryProblem,
  memoryRows,
  placeBrief,
  placeRows,
  planCards,
  planText,
  planWaits,
  projectScopes,
  sameTitles,
  scopeName,
  searchMemories,
  userScope,
  whoseText,
} from '@shared/memory';
import { routes } from '@shared/routes';
import type {
  Device,
  DeviceSettings,
  LegacyProject,
  Memory,
  MemoryPlan,
  MemoryScopeView,
  MemoryVersion,
} from '@shared/types';
import { router, useFocusEffect } from 'expo-router';
import { useCallback, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import {
  Entry,
  Field,
  Group,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { settingsHref } from '@/components/settings/at';
import { Confirm } from '@/components/settings/confirm';
import { Pick } from '@/components/settings/pick';
import { Choice, SheetSwitch } from '@/components/sheet';
import { goBack } from '@/layout/go';
import { useTaskStore } from '@/rift/tasks';
import { useAsk, useRead } from '@/rift/use-ask';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const refreshEvery = 5000;

const go = (at: MemoryAt) =>
  router.push(settingsHref({ cat: 'memory', ...at }));

const nameIn = (devices: Device[] | null) => (id: string) =>
  devices?.find((d) => d.info.device_id === id)?.info.name ?? '';

// where is one line for the devices that share a scope and how far each is.
function where(v: MemoryScopeView, devices: Device[] | null): string {
  if (v.join_scope) return '还没放进项目，只在那台设备上，请到它的桌面端操作';
  const rows = memoryRows(devices ?? []);
  if (v.auto) {
    const brief = placeBrief(v, rows);
    return (
      brief.rows
        .map((r) =>
          r.dot || r.state === '等你同意'
            ? `${r.name}（${r.state || r.why}）`
            : r.name,
        )
        .join('、') + (brief.only ? `（${brief.only}）` : '')
    );
  }
  if (v.scope.startsWith('dir:')) return '没有仓库地址，只能留在那台设备上';
  return v.devices
    .map((d) => {
      const row = rows.find((r) => r.id === d.device_id);
      const text = memoryDeviceText(d, !!row?.online);
      return `${row?.name ?? '另一台设备'}${text ? `（${text}）` : ''}`;
    })
    .join('、');
}

// MemoryPage lists what the agents of one of the user's devices remember; which devices share it is set on a computer.
export function MemoryPage({ on: asked }: { on?: string }) {
  const { devices } = useTaskStore();
  const [chosen, setChosen] = useState(asked ?? '');
  const rows = memoryRows(devices ?? []);
  const on = chosen || (rows.find((r) => r.online)?.id ?? '');
  return (
    <SettingPage title="记忆">
      <Note>{memoryLead}</Note>
      {rows.length > 1 && (
        <Pick
          label="看哪台设备上的记忆"
          icon="monitor"
          value={on}
          options={rows.map((r) => ({
            value: r.id,
            label: r.name,
            sub: r.online ? undefined : '离线',
          }))}
          onPick={setChosen}
        />
      )}
      {on ? (
        <Scopes key={on} on={on} devices={devices} />
      ) : (
        <Note>你的电脑和服务器都不在线，暂时看不到记忆。</Note>
      )}
    </SettingPage>
  );
}

function Scopes({ on, devices }: { on: string; devices: Device[] | null }) {
  const ask = useAsk();
  const scopes = useRead<MemoryScopeView[]>(
    routes.memoryScopes(on),
    refreshEvery,
  );
  const settings = useRead<DeviceSettings>(routes.deviceSettings(on));
  // A Rift from before has none, which is nothing to tell the user.
  const plan = useRead<MemoryPlan>(routes.memoryPlan(on), refreshEvery).data;
  const legacy = useRead<LegacyProject[]>(routes.legacyMemories(on));
  // Read when the page is looked at, not all the time: the device goes through all its projects for it.
  const { reload } = legacy;
  useFocusEffect(useCallback(() => void reload(), [reload]));
  const [error, setError] = useState('');
  const save = async (memory: boolean) => {
    const r = await ask<DeviceSettings>(
      routes.setDeviceSettings(on, { memory }),
    );
    setError(r.ok ? '' : r.error);
    if (r.ok) settings.set(r.data);
  };
  const user = scopes.data?.find((v) => v.scope === userScope);
  const bosses = bossScopes(scopes.data ?? []);
  const projects = projectScopes(scopes.data ?? []);
  const left = legacyLeft(legacy.data ?? null);
  const warns = (v: MemoryScopeView) =>
    v.conflicts > 0 ||
    !!v.same_titles ||
    (v.auto
      ? placeBrief(v, memoryRows(devices ?? [])).rows.some(
          (r) => r.dot === 'warn',
        )
      : v.devices.some((d) => memoryDeviceDot(d) === 'warn'));
  const row = (v: MemoryScopeView) => (
    <Entry
      key={v.scope}
      label={scopeName(v)}
      value={`${v.count} 条`}
      note={
        (v.conflicts ? `${v.conflicts} 条有冲突 · ` : '') +
        (v.same_titles ? `${v.same_titles} 条标题一样 · ` : '') +
        where(v, devices)
      }
      warn={warns(v)}
      whole
      onPress={() => go({ on, scope: v.scope })}
    />
  );
  return (
    <>
      <Group>
        <SheetSwitch
          label="让 Agent 使用记忆"
          note="关掉后，新开始的任务不再读取和保存这里的记忆，已经记下的都保留"
          on={settings.data?.memory !== false}
          disabled={!settings.data}
          onChange={(v) => void save(v)}
        />
        {planWaits(plan ?? null) && (
          <Entry
            label="项目的记忆还没开始共用"
            note="看看每个项目会放到哪几台"
            warn
            whole
            onPress={() => go({ on, plan: true })}
          />
        )}
        {left.length > 0 && (
          <Entry
            label="Claude Code 以前的记忆"
            note={`${left.map((p) => p.name).join('、')} 还在用它自己的记忆，请选择导入或跳过`}
            warn
            whole
            onPress={() => go({ on, legacy: true })}
          />
        )}
        <Problem>{error || settings.error || scopes.error}</Problem>
      </Group>
      {user && <Group title="所有项目都用">{row(user)}</Group>}
      {bosses.length > 0 && (
        <Group title="总管" note={`${groupNote.boss}。`}>
          {bosses.map(row)}
        </Group>
      )}
      {scopes.data && (
        <Group
          title="项目"
          note={
            projects.length > 0 && !projects.some((v) => v.auto)
              ? '保存到哪些设备，请在电脑上设置。'
              : projects.some((v) => v.paused)
                ? '还没开始自动共用。'
                : `${groupNote.project}。`
          }
        >
          {projects.map(row)}
          {!projects.length && (
            <Note>
              还没有。在对话里纠正 Agent 的做法，或者说“记住……”，它就会记下来。
            </Note>
          )}
        </Group>
      )}
    </>
  );
}

// MemoryInside is a page the list leads to: a scope, one memory, or the import.
export function MemoryInside({ at }: { at: MemoryAt }) {
  if (at.legacy) return <Legacy on={at.on} />;
  if (at.plan) return <Plan on={at.on} />;
  if (at.memory === 'new')
    return <Editor on={at.on} scope={at.scope ?? ''} onDone={goBack} />;
  if (at.memory)
    return <One on={at.on} scope={at.scope ?? ''} id={at.memory} />;
  return <Scope on={at.on} scope={at.scope ?? ''} />;
}

// Plan shows where the memories of each project go once they are shared; that is begun on a computer.
function Plan({ on }: { on: string }) {
  const { devices } = useTaskStore();
  const plan = useRead<MemoryPlan>(routes.memoryPlan(on), refreshEvery);
  const shown = plan.data && planCards(plan.data, memoryRows(devices ?? []));
  return (
    <SettingPage title="记忆会放到哪" below>
      <Problem>{plan.error}</Problem>
      {plan.data?.begun ? (
        <Note>已经开始共用。有这个项目的设备会自动跟上。</Note>
      ) : (
        shown && (
          <>
            <Note>{`${planText.lead}请在电脑上点“开始共用”。`}</Note>
            {shown.cards.map((c) => (
              <Group
                key={c.scope}
                title={c.name}
                note={[c.whose, c.together].filter(Boolean).join(' · ')}
              >
                {c.rows.map((r) => (
                  <Entry
                    key={r.id}
                    label={r.name}
                    note={r.why}
                    value={r.state || undefined}
                    warn={r.dot === 'warn'}
                    whole
                  />
                ))}
              </Group>
            ))}
            {shown.same.length > 0 && (
              <Note>
                {`另外 ${shown.same.length} 个项目没有变化，只在现在的设备上：${shown.same.join('、')}。`}
              </Note>
            )}
            <Note>{planText.after(false)}</Note>
          </>
        )
      )}
    </SettingPage>
  );
}

function Scope({ on, scope }: { on: string; scope: string }) {
  const ask = useAsk();
  const { devices } = useTaskStore();
  const scopes = useRead<MemoryScopeView[]>(routes.memoryScopes(on));
  const live = useRead<Memory[]>(
    routes.memories(on, scope, false),
    refreshEvery,
  );
  const gone = useRead<Memory[]>(
    routes.memories(on, scope, true),
    refreshEvery,
  );
  const [query, setQuery] = useState('');
  const [error, setError] = useState('');
  const v = scopes.data?.find((x) => x.scope === scope);
  const name = scopeName(v ?? { scope });
  const same = sameTitles(live.data ?? []);
  const now = new Date();
  const nameOf = nameIn(devices);
  const found = searchMemories(live.data ?? [], query);
  const restore = async (m: Memory) => {
    const old = await ask<MemoryVersion[]>(routes.memoryVersions(on, m.id));
    const r = old.ok
      ? await ask(
          routes.restoreMemory(on, m.id, old.data[0]?.memory.version ?? ''),
        )
      : old;
    setError(r.ok ? '' : r.error);
    await Promise.all([live.reload(), gone.reload()]);
  };
  return (
    <SettingPage title={name} below>
      <Field
        label="搜索记忆"
        value={query}
        onChangeText={setQuery}
        placeholder="搜索"
      />
      <Problem>{error || live.error}</Problem>
      <Group title={`${live.data?.length ?? 0} 条记忆`}>
        {found.map((m) => (
          <Entry
            key={m.id}
            label={m.title}
            note={[
              m.conflict ? '有冲突' : '',
              (same.has(m.id) ? '标题一样 · ' : '') + m.summary,
              memoryBy(m, nameOf, now),
            ]
              .filter(Boolean)
              .join('\n')}
            warn={m.conflict || same.has(m.id)}
            onPress={() => go({ on, scope, memory: m.id })}
          />
        ))}
        {live.data && !found.length && (
          <Note>{query ? '没有找到相关的记忆。' : '还没有记忆。'}</Note>
        )}
        <Entry
          label="添加记忆"
          icon="plus"
          onPress={() => go({ on, scope, memory: 'new' })}
        />
      </Group>
      {same.size > 0 && (
        <Note>
          {`有 ${same.size} 条标题一样，可能是几台设备各记过一次。都留着，看看要不要合成一条。`}
        </Note>
      )}
      {v?.auto && (
        <Group
          title="在哪几台上"
          note={`${whoseText(v)}。不想放在哪台，请在电脑上改。`}
        >
          {placeRows(v, memoryRows(devices ?? [])).map((r) => (
            <Entry
              key={r.id}
              label={r.name}
              note={r.why}
              value={r.state || undefined}
              warn={r.dot === 'warn'}
              whole
            />
          ))}
        </Group>
      )}
      {!!gone.data?.length && (
        <Group title="最近删除" note="30 天内可以找回。">
          {gone.data.map((m) => (
            <Entry
              key={m.id}
              label={m.title}
              value="恢复"
              onPress={() => void restore(m)}
            />
          ))}
        </Group>
      )}
    </SettingPage>
  );
}

function Said({ m, by }: { m: Memory; by: string }) {
  const c = usePalette();
  return (
    <View style={styles.said}>
      <Text selectable style={[styles.title, { color: c.text }]}>
        {m.title}
      </Text>
      {!!m.summary && (
        <Text selectable style={[styles.body, { color: c.textSecondary }]}>
          {m.summary}
        </Text>
      )}
      {!!m.body && (
        <Text selectable style={[styles.body, { color: c.textSecondary }]}>
          {m.body}
        </Text>
      )}
      <Note>{by}</Note>
    </View>
  );
}

function One({ on, scope, id }: { on: string; scope: string; id: string }) {
  const ask = useAsk();
  const { devices } = useTaskStore();
  const list = useRead<Memory[]>(routes.memories(on, scope, false));
  const old = useRead<MemoryVersion[]>(routes.memoryVersions(on, id));
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [restoring, setRestoring] = useState<Memory | null>(null);
  const [error, setError] = useState('');
  const m = list.data?.find((x) => x.id === id);
  const now = new Date();
  const by = (x: Memory) => memoryBy(x, nameIn(devices), now);
  const reload = () => Promise.all([list.reload(), old.reload()]);
  if (!m)
    return (
      <SettingPage title="记忆" below>
        <Problem>{list.error}</Problem>
        {!list.error && (
          <Note>{list.data ? '这条记忆已经删除了。' : '正在读取…'}</Note>
        )}
      </SettingPage>
    );
  if (editing)
    return (
      <Editor
        on={on}
        scope={scope}
        m={m}
        onStale={() => void reload()}
        onDone={() => {
          setEditing(false);
          void reload();
        }}
      />
    );
  const act = async (r: ReturnType<typeof ask>) => {
    const done = await r;
    setError(done.ok ? '' : done.error);
    await reload();
  };
  const rival = m.conflict ? old.data?.find((v) => v.conflict) : undefined;
  if (rival)
    return (
      <SettingPage title="有冲突" below>
        <Note>两台设备同时改了这条。Agent 现在看到的是第一份。</Note>
        <Problem>{error}</Problem>
        <Group title="现在用的">
          <Said m={m} by={by(m)} />
          <Button
            label="保留这份"
            primary
            onPress={() => void act(ask(routes.keepMemory(on, id)))}
          />
        </Group>
        <Group title="另一份" note="没用上的那份仍在旧版本里。">
          <Said m={rival.memory} by={by(rival.memory)} />
          <Button
            label="改用这份"
            onPress={() =>
              void act(
                ask(routes.restoreMemory(on, id, rival.memory.version ?? '')),
              )
            }
          />
        </Group>
      </SettingPage>
    );
  return (
    <SettingPage title="记忆" below>
      <Said m={m} by={by(m)} />
      <Problem>{error}</Problem>
      <View style={styles.acts}>
        <Button label="编辑" onPress={() => setEditing(true)} />
        <Button label="删除" danger onPress={() => setDeleting(true)} />
      </View>
      {!!old.data?.length && (
        <Group title="旧版本" note="点一个旧版本查看，可以恢复成它。">
          {old.data.map((v) => (
            <Entry
              key={v.memory.version}
              label={v.memory.title}
              note={by(v.memory)}
              onPress={() => setRestoring(v.memory)}
            />
          ))}
        </Group>
      )}
      {restoring && (
        <Confirm
          title="恢复成这个旧版本？"
          body="现在的内容会留在旧版本里。"
          action="恢复"
          danger={false}
          onYes={async () => {
            const r = await ask(
              routes.restoreMemory(on, id, restoring.version ?? ''),
            );
            await reload();
            return r.ok ? null : r.error;
          }}
          onClose={() => setRestoring(null)}
        >
          <Said m={restoring} by={by(restoring)} />
        </Confirm>
      )}
      {deleting && (
        <Confirm
          title={`删除“${m.title}”？`}
          body="共享这份记忆的设备上都会删除，Agent 不会再看到它。30 天内可以在“最近删除”里找回。"
          action="删除"
          onYes={async () => {
            const r = await ask(routes.deleteMemory(on, id));
            if (!r.ok) return r.error;
            goBack();
            return null;
          }}
          onClose={() => setDeleting(false)}
        />
      )}
    </SettingPage>
  );
}

function Editor(props: {
  on: string;
  scope: string;
  m?: Memory;
  onStale?(): void;
  onDone(): void;
}) {
  const { on, scope, m } = props;
  const ask = useAsk();
  const [title, setTitle] = useState(m?.title ?? '');
  const [summary, setSummary] = useState(m?.summary ?? '');
  const [body, setBody] = useState(m?.body ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [secret, setSecret] = useState(false);
  const save = async (sure: boolean): Promise<string | null> => {
    const wrong = memoryProblem({ title, summary, body });
    setError(wrong);
    if (wrong) return wrong;
    setBusy(true);
    const r = await ask(
      routes.saveMemory(on, {
        ...(m ? { id: m.id, version: m.version } : {}),
        scope,
        title,
        summary,
        body,
        ...(sure ? { not_a_secret: true } : {}),
      }),
    );
    setBusy(false);
    if (r.ok) {
      props.onDone();
      return null;
    }
    if (r.status === 422 && !sure) {
      setSecret(true);
      return null;
    }
    let why = r.error;
    if (r.status === 409 && m) {
      // What was typed stays; the version it goes over is the one read now.
      props.onStale?.();
      why =
        '这条记忆刚刚在别处改过。再点一次“保存”会用你写的覆盖，那边的内容留在旧版本里。';
    }
    setError(why);
    return why;
  };
  return (
    <SettingPage title={m ? '编辑记忆' : '添加记忆'} below>
      <Field
        label="标题"
        value={title}
        onChangeText={setTitle}
        maxLength={maxTitle}
      />
      <Field
        label="摘要"
        value={summary}
        onChangeText={setSummary}
        maxLength={maxSummary}
        help="Agent 平时只看到标题和摘要，觉得有用才读正文。"
      />
      <Field label="正文" value={body} onChangeText={setBody} multiline />
      <Problem>{error}</Problem>
      <View style={styles.acts}>
        <Button
          label="保存"
          primary
          busy={busy}
          onPress={() => void save(false)}
        />
        {m && <Button label="取消" onPress={props.onDone} />}
      </View>
      {secret && (
        <Confirm
          title="里面有像密码的内容"
          body="记忆会存到共用它的设备，Agent 也会读到。凭证请在电脑上存成环境变量，这里只写变量名。Rift 只能认出常见的写法，没有提示不代表没有凭证。"
          action="不是凭证，仍要保存"
          onYes={() => save(true)}
          onClose={() => setSecret(false)}
        />
      )}
    </SettingPage>
  );
}

function Legacy({ on }: { on: string }) {
  const list = useRead<LegacyProject[]>(routes.legacyMemories(on));
  const left = legacyLeft(list.data ?? null);
  return (
    <SettingPage title="以前的记忆" below>
      <Note>
        复制进 Rift 的记忆，原来的文件不变。处理之后，这个项目新开始的任务就改用
        Rift 的记忆，放到有这个项目的设备上。
      </Note>
      <Problem>{list.error}</Problem>
      {list.data && !left.length && <Note>都处理好了。</Note>}
      {left.map((p) => (
        <LegacyProjectGroup
          key={p.path}
          p={p}
          on={on}
          onDone={() => void list.reload()}
        />
      ))}
    </SettingPage>
  );
}

function LegacyProjectGroup(props: {
  p: LegacyProject;
  on: string;
  onDone(): void;
}) {
  const { p, on } = props;
  const ask = useAsk();
  const [picked, setPicked] = useState(() => legacyPicked(p));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const settle = async (files: string[]) => {
    setBusy(true);
    const r = await ask(routes.importMemories(on, { path: p.path, files }));
    setBusy(false);
    setError(r.ok ? '' : r.error);
    if (r.ok) props.onDone();
  };
  return (
    <Group title={`${p.name} · ${p.memories.length} 条`}>
      {p.memories.map((m) =>
        m.problem ? (
          <Entry
            key={m.file}
            label={m.title}
            note={m.problem}
            warn
            whole
            disabled
          />
        ) : (
          <Choice
            key={m.file}
            label={m.title}
            sub={m.scope === userScope ? '放到“我的偏好”' : m.summary}
            on={picked.includes(m.file)}
            onPress={() =>
              setPicked(
                picked.includes(m.file)
                  ? picked.filter((f) => f !== m.file)
                  : [...picked, m.file],
              )
            }
          />
        ),
      )}
      <Problem>{error}</Problem>
      <View style={styles.acts}>
        <Button
          label={`导入选中的 ${picked.length} 条`}
          primary
          busy={busy}
          disabled={!picked.length}
          onPress={() => void settle(picked)}
        />
        <Button
          label="这个项目不导入"
          disabled={busy}
          onPress={() => void settle([])}
        />
      </View>
    </Group>
  );
}

const styles = StyleSheet.create({
  said: { gap: space.xs, paddingVertical: space.md },
  title: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  body: { fontSize: 15, lineHeight: 24 },
  acts: { gap: space.sm, paddingVertical: space.md },
});
