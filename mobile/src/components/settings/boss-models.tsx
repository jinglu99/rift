import { taskOf } from '@shared/state';
import {
  held,
  type OwnDevice,
  ownDevices,
  projectRows,
  readFrom,
  standing,
  withDevice,
} from '@shared/bosspage';
import { passedOn, saysTo } from '@shared/recipient';
import { routes } from '@shared/routes';
import {
  type ChoiceGroup,
  choiceFrom,
  choiceGroups,
  choiceOf,
  choiceValue,
  crosses,
  firstLimit,
  modelsText as say,
  oldText,
  type SourceRow,
  sourceRows,
  tooOld,
  widening,
  withSource,
} from '@shared/sources';
import type {
  AgentKind,
  Category,
  CategoryChange,
  ModelLimit,
  Task,
} from '@shared/types';
import { router, useLocalSearchParams } from 'expo-router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Confirm } from '@/components/settings/confirm';
import { type Option, Pick } from '@/components/settings/pick';
import {
  Entry,
  Group,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { Segments, SheetSwitch } from '@/components/sheet';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useProviders } from '@/rift/use-providers';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Asking =
  | { is: 'widen'; row?: SourceRow; to: ModelLimit }
  | { is: 'old'; to: ModelLimit; old: OwnDevice[] }
  | { is: 'renew'; value: string };

// limitNote is what the page of all bosses says of it.
export const limitNote = (c: Category): string =>
  c.models?.on ? `只用选中的 ${c.models.sources.length} 家` : '不限制';

// BossModelsPage is which models the work of a boss may use, and which it uses when nobody said (decision 0268).
export function BossModelsPage() {
  const { boss: id } = useLocalSearchParams<{ boss: string }>();
  const { devices, categories, putCategories, projects, same } = useTaskStore();
  const ask = useAsk();
  const own = useMemo(() => ownDevices(devices ?? [], ''), [devices]);
  const read = readFrom(own, categories);
  const at = read?.at ?? '';
  const load = useCallback(async () => {
    if (!at) return;
    const r = await ask<Category[]>(routes.categories(at));
    if (r.ok) putCategories(at, r.data);
  }, [at, ask, putCategories]);
  useEffect(() => void load(), [load]);
  const c = categories[at]?.find((x) => x.id === id);
  if (!read || !c)
    return (
      <SettingPage title={say.title} below>
        <Note>
          {read || devices === null ? '正在读取' : '你的电脑和服务器都不在线。'}
        </Note>
      </SettingPage>
    );
  return (
    <SettingPage title={`${c.ways.name}能用哪些模型`} below>
      {c.models ? (
        <Models
          category={c}
          own={own}
          read={read}
          projects={projectRows({
            own,
            categories,
            projects,
            same,
            pick: held(c),
          }).map((r) => r.name)}
          onChange={async (req) => {
            const r = await ask<Category>(
              routes.updateCategory(read.at, c.id, req),
            );
            if (!r.ok) return r.error;
            await load();
            return null;
          }}
          onDone={() => void load()}
        />
      ) : (
        <Note>{say.tooOld}</Note>
      )}
    </SettingPage>
  );
}

const from = (groups: ChoiceGroup[], value: string, more: string) =>
  [choiceFrom(groups, value), more].filter(Boolean).join(' · ');

const options = (groups: ChoiceGroup[]): Option<string>[] =>
  groups.flatMap((g) => [{ heading: g.title }, ...g.options]);

function Models(props: {
  category: Category;
  own: OwnDevice[];
  read: OwnDevice;
  projects: string[];
  onChange(req: CategoryChange): Promise<string | null>;
  onDone(): void;
}) {
  const { category: c, own, read, onChange } = props;
  const { state } = useTaskStore();
  const ask = useAsk();
  const { view: providers } = useProviders(read.at);
  const [asking, setAsking] = useState<Asking>();
  const [error, setError] = useState('');
  const name = c.ways.name;
  const s = standing(c, own, read);
  const home = 'home' in s ? s.home : undefined;
  const boss = 'home' in s ? taskOf(state.tasks, s.home.at, s.task) : undefined;
  const rows = sourceRows({ c, own, providers, boss, home });
  const on = !!c.models?.on;
  const now = boss && {
    agent: boss.agent,
    provider_id: boss.provider_id,
    model: boss.model,
  };
  const groups = (agents: AgentKind[], pick = now) =>
    choiceGroups({
      c,
      info: (home ?? read).d.info,
      providers,
      agents,
      now: pick,
    });
  const save = async (req: CategoryChange) =>
    setError((await onChange(req)) ?? '');
  const begin = () => {
    const to = firstLimit(c.models, boss, home);
    const old = tooOld(c, own);
    if (old.length) setAsking({ is: 'old', to, old });
    else void save({ models: to });
  };
  const flip = (row: SourceRow, to: boolean) => {
    const next = withSource(c.models!, row, to);
    if (to) setAsking({ is: 'widen', row, to: next });
    else void save({ models: next });
  };
  const use = async (value: string): Promise<string | null> => {
    if (!boss || !home) return null;
    const to = choiceOf(value);
    const provider = to.provider_id ?? '';
    const r = await ask(
      provider !== (boss.provider_id ?? '')
        ? routes.setProvider(home.at, boss.id, provider, to.model ?? '')
        : routes.setModel(home.at, boss.id, to.model ?? ''),
    );
    return r.ok ? null : r.error;
  };
  const renew = async (value: string): Promise<string | null> => {
    if (!boss || !home) return null;
    const to = choiceOf(value);
    const r = await ask<Task>(
      routes.startBoss(home.at, c.id, {
        fresh: true,
        provider_id: to.provider_id,
        model: to.model,
        effort: boss.effort,
      }),
    );
    if (!r.ok) return r.error;
    props.onDone();
    router.push(taskHref(home.at, r.data.id));
    return null;
  };
  const close = () => setAsking(undefined);

  return (
    <>
      <Problem>{error}</Problem>
      <Group note={on ? say.mobile(name) : say.any}>
        <Segments
          label={say.label}
          options={say.modes}
          value={on ? 'only' : 'any'}
          onPick={(v) => {
            if (v === (on ? 'only' : 'any')) return;
            if (v === 'only') begin();
            else setAsking({ is: 'widen', to: { ...c.models!, on: false } });
          }}
        />
      </Group>
      {on && (
        <Group title="打开的才能用" note={say.later}>
          {rows.map((r) => (
            <SheetSwitch
              key={r.key}
              label={r.name}
              spoken={r.label}
              note={[
                passedOn(r.host) ? saysTo(r.host) : r.to && `发给 ${r.to}`,
                r.note,
                r.fixed && '不能关',
              ]
                .filter(Boolean)
                .join(' · ')}
              on={r.on}
              disabled={!!r.fixed || (!r.to && !r.on && !r.moved)}
              onChange={(to) => flip(r, to)}
            />
          ))}
        </Group>
      )}
      <Group title={say.use}>
        {boss ? (
          <Pick
            label={`${name}自己用`}
            note={from(groups(['claude-code']), choiceValue(now), say.own)}
            value={choiceValue(now)}
            options={options(groups(['claude-code']))}
            disabled={!home?.online}
            onPick={(v) =>
              crosses(boss, choiceOf(v))
                ? setAsking({ is: 'renew', value: v })
                : void use(v).then((e) => setError(e ?? ''))
            }
          />
        ) : (
          <Entry label={`${name}自己用`} note={say.notStarted} />
        )}
        <Pick
          label="派出去默认用"
          note={from(
            groups(['claude-code', 'agy'], c.worker_model as typeof now),
            choiceValue(c.worker_model),
            on ? say.worker : say.anyWorker,
          )}
          value={choiceValue(c.worker_model)}
          options={[
            { value: '', label: say.same(name) },
            ...options(
              groups(['claude-code', 'agy'], c.worker_model as typeof now),
            ),
          ]}
          onPick={(v) => void save({ worker_model: choiceOf(v) })}
        />
      </Group>
      {on && <Note>{`它挡不住的：${say.cannot}`}</Note>}
      {asking?.is === 'widen' && (
        <Widen
          category={c}
          row={asking.row}
          projects={props.projects}
          onYes={() => onChange({ models: asking.to })}
          onClose={close}
        />
      )}
      {asking?.is === 'old' && (
        <Old
          category={c}
          own={own}
          old={asking.old}
          onYes={(left) => onChange({ models: asking.to, devices: left })}
          onClose={close}
        />
      )}
      {asking?.is === 'renew' && (
        <Confirm
          title={say.renew(name)}
          body={say.renewNote}
          action="换一段新对话"
          danger={false}
          onYes={() => renew(asking.value)}
          onClose={close}
        />
      )}
    </>
  );
}

function Widen(props: {
  category: Category;
  row?: SourceRow;
  projects: string[];
  onYes(): Promise<string | null>;
  onClose(): void;
}) {
  const c = usePalette();
  const w = widening(props.category, props.row, props.projects);
  return (
    <Confirm
      title={w.title}
      body={w.body.join('')}
      action={w.yes}
      cancel={w.no}
      danger={false}
      onYes={props.onYes}
      onClose={props.onClose}
    >
      <View style={[styles.facts, { backgroundColor: c.bg }]}>
        {w.facts.map(([k, v]) => (
          <View key={k} style={styles.fact}>
            <Text style={[styles.key, { color: c.textTertiary }]}>{k}</Text>
            <Text style={[styles.value, { color: c.text }]}>{v}</Text>
          </View>
        ))}
      </View>
      <Note>{w.note}</Note>
    </Confirm>
  );
}

function Old(props: {
  category: Category;
  own: OwnDevice[];
  old: OwnDevice[];
  onYes(left: string[]): Promise<string | null>;
  onClose(): void;
}) {
  const { category: c } = props;
  const left = props.old.reduce(
    (list, o) => withDevice({ ...c, devices: list }, props.own, o.id, false),
    c.devices ?? [],
  );
  const t = oldText(c, props.old, left.length > 0);
  return (
    <Confirm
      title={t.title}
      body={t.body}
      action={left.length ? t.yes : '知道了'}
      cancel={t.no}
      danger={false}
      onYes={() => (left.length ? props.onYes(left) : Promise.resolve(null))}
      onClose={props.onClose}
    />
  );
}

const styles = StyleSheet.create({
  facts: {
    borderRadius: radius.control,
    paddingHorizontal: 14,
    paddingVertical: space.xs,
  },
  fact: { flexDirection: 'row', gap: space.md, paddingVertical: space.sm },
  key: { width: 64, fontSize: 14, lineHeight: 21 },
  value: { flex: 1, minWidth: 0, fontSize: 14, lineHeight: 21 },
});
