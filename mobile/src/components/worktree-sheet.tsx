import {
  baseOf,
  baseSummary,
  canCarryRepo,
  chosenRepos,
  commonBase,
  readSort,
  SORT_KEY,
  sortNames,
  usable,
  withBase,
} from '@shared/groupworktree';
import { canCarry, worktreeInfo, worktreeNote } from '@shared/newworktree';
import { routes } from '@shared/routes';
import type {
  BranchSort,
  WorktreeBranch,
  WorktreeBranches,
  WorktreeRepoOption,
} from '@shared/types';
import { useEffect, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { DockInput } from '@/components/dock';
import { Icon } from '@/components/icon';
import {
  Choice,
  Segments,
  Sheet,
  SheetError,
  SheetHeading,
  SheetSwitch,
} from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { RiftError } from '@/rift/client';
import { useRiftClient } from '@/rift/context';
import { local } from '@/rift/local';
import type { WorktreeStore } from '@/rift/use-worktree';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// What the sheet shows: the choices, or the branches one of them can start from.
type At = { branches: 'all' } | { branches: WorktreeRepoOption } | null;

// WorktreeSheet lets a new task work in a folder and on a branch of its own.
export function WorktreeSheet(props: {
  device: string;
  workdir: string;
  worktree: WorktreeStore;
  onClose(): void;
}) {
  const c = usePalette();
  const { worktree: wt, device, workdir } = props;
  const { opts, form, set } = wt;
  const [at, setAt] = useState<At>(null);
  const [q, setQ] = useState('');
  const chosen = opts ? chosenRepos(opts, form.group) : [];
  const group = (to: Partial<typeof form.group>) =>
    set({ group: { ...form.group, ...to } });

  if (at)
    return (
      <Sheet
        label="分支"
        title={
          at.branches === 'all'
            ? wt.isGroup
              ? '选中的仓库都从这里开始'
              : '新分支从哪里开始'
            : `${at.branches.name} 从哪里开始`
        }
        onClose={props.onClose}
      >
        <BranchList
          device={device}
          workdir={
            at.branches === 'all' ? workdir : `${workdir}/${at.branches.name}`
          }
          selected={
            at.branches !== 'all'
              ? baseOf(at.branches, form.group)
              : wt.isGroup
                ? commonBase(chosen, form.group)
                : form.base
          }
          known={wt.isGroup ? undefined : (opts?.branches ?? [])}
          repos={
            wt.isGroup && at.branches === 'all'
              ? chosen.map((o) => o.name)
              : undefined
          }
          onPick={(b) => {
            if (at.branches !== 'all')
              group({
                base: { ...form.group.base, [at.branches.name]: b.name },
              });
            else if (wt.isGroup && opts)
              set({ group: withBase(opts, form.group, b) });
            else set({ base: b.name });
            setAt(null);
          }}
        />
        <Button label="返回" onPress={() => setAt(null)} style={styles.done} />
      </Sheet>
    );

  const from = (label: string, value: string, onPress: () => void) => (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`${label}：${value || '当前所在的提交'}`}
      onPress={onPress}
      style={({ pressed }) => [styles.from, { opacity: pressed ? 0.5 : 1 }]}
    >
      <Text style={[styles.label, { color: c.textSecondary }]}>从</Text>
      <Text numberOfLines={1} style={[styles.value, { color: c.text }]}>
        {value || '当前所在的提交'}
      </Text>
      <Icon name="chevron" size={16} color={c.textTertiary} />
    </Pressable>
  );
  const repos = (opts?.repos ?? []).filter((o) =>
    o.name.toLowerCase().includes(q.trim().toLowerCase()),
  );
  const names = (opts?.repos ?? []).filter(usable).map((o) => o.name);
  return (
    <Sheet label="worktree" title="在哪里改文件" onClose={props.onClose}>
      <SheetSwitch
        label="新建 worktree"
        icon="branch"
        note={wt.on ? worktreeInfo(opts) : worktreeNote(opts, wt.error)}
        on={wt.on}
        disabled={!opts?.ok}
        onChange={wt.toggle}
      />
      {wt.on && opts && (
        <>
          <SheetHeading>新分支名</SheetHeading>
          <DockInput
            accessibilityLabel="新分支名"
            autoCapitalize="none"
            autoCorrect={false}
            value={form.branch}
            onChangeText={(branch) => set({ branch })}
            style={{ backgroundColor: c.fill }}
          />
          {!wt.isGroup ? (
            <>
              {from('基于分支', form.base, () => setAt({ branches: 'all' }))}
              {opts.has_changes && canCarry(opts, form.base) && (
                <SheetSwitch
                  label="带上未提交的改动"
                  on={form.carry}
                  onChange={(carry) => set({ carry })}
                />
              )}
            </>
          ) : (
            <>
              {chosen.length > 0 &&
                from('基于分支', baseSummary(chosen, form.group), () =>
                  setAt({ branches: 'all' }),
                )}
              <View style={styles.row}>
                <View style={styles.grow}>
                  <SheetHeading>给哪些仓库新建</SheetHeading>
                </View>
                <TextButton
                  label="全选"
                  quiet
                  onPress={() =>
                    group({
                      off: form.group.off.filter((n) => !names.includes(n)),
                    })
                  }
                />
                <TextButton
                  label="全不选"
                  quiet
                  onPress={() =>
                    group({ off: [...new Set([...form.group.off, ...names])] })
                  }
                />
              </View>
              {(opts.repos?.length ?? 0) > 8 && (
                <DockInput
                  accessibilityLabel="搜索仓库"
                  placeholder="搜索仓库"
                  value={q}
                  onChangeText={setQ}
                  style={{ backgroundColor: c.fill }}
                />
              )}
              {repos.map((o) => {
                const on = usable(o) && !form.group.off.includes(o.name);
                const base = baseOf(o, form.group);
                return (
                  <View key={o.name}>
                    <SheetSwitch
                      label={o.name}
                      note={o.reason}
                      on={on}
                      disabled={!usable(o)}
                      onChange={(to) =>
                        group({
                          off: to
                            ? form.group.off.filter((n) => n !== o.name)
                            : [...form.group.off, o.name],
                        })
                      }
                    />
                    {on && (
                      <View style={styles.inner}>
                        {from(`${o.name} 基于分支`, base, () =>
                          setAt({ branches: o }),
                        )}
                        {canCarryRepo(o, form.group) && (
                          <SheetSwitch
                            label={`带上 ${o.name} 里未提交的改动`}
                            on={!!form.group.carry[o.name]}
                            onChange={(to) =>
                              group({
                                carry: { ...form.group.carry, [o.name]: to },
                              })
                            }
                          />
                        )}
                      </View>
                    )}
                  </View>
                );
              })}
              {repos.length === 0 && (
                <Text style={[styles.note, { color: c.textTertiary }]}>
                  没有匹配的仓库
                </Text>
              )}
              <Text style={[styles.note, { color: c.textTertiary }]}>
                根目录下的其他文件软链到原目录，在任务里改了，原目录也会变。
              </Text>
            </>
          )}
        </>
      )}
      <Button label="好了" onPress={props.onClose} style={styles.done} />
    </Sheet>
  );
}

const WAIT = 150;

// BranchList searches on the device: a repository can have thousands, more than are worth sending. known stands in
// where riftd cannot search yet.
export function BranchList(props: {
  device: string;
  workdir: string;
  selected: string;
  known?: string[];
  // The repositories the pick is for, to say which lack a branch.
  repos?: string[];
  onPick(b: WorktreeBranch): void;
}) {
  const c = usePalette();
  const client = useRiftClient();
  const { device, workdir, repos } = props;
  const group = !!repos;
  const [q, setQ] = useState('');
  const [sort, setSort] = useState<BranchSort>(() => readSort(local, group));
  const [got, setGot] = useState<WorktreeBranches | null>(null);
  const [error, setError] = useState('');
  // As it was when the list was opened.
  const [known] = useState(props.known);
  useEffect(() => {
    if (!client) return;
    let live = true;
    const timer = setTimeout(
      () =>
        client
          .run<WorktreeBranches>(
            routes.worktreeBranches(device, workdir, q, sort),
          )
          .then(
            (r) => {
              if (!live) return;
              setError('');
              setGot(r);
            },
            (e: unknown) => {
              if (!live) return;
              if (!(e instanceof RiftError && e.status === 404 && known))
                return setError(e instanceof Error ? e.message : String(e));
              const words = q.toLowerCase().split(/\s+/);
              setGot({
                branches: known
                  .filter((b) =>
                    words.every((w) => b.toLowerCase().includes(w)),
                  )
                  .map((name) => ({ name })),
                more: false,
              });
            },
          ),
      q ? WAIT : 0,
    );
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [client, device, workdir, q, sort, known]);
  const lacking = (b: WorktreeBranch) => {
    if (!repos || !b.repos) return undefined;
    const have = repos.filter((r) => b.repos!.includes(r)).length;
    return have < repos.length
      ? `${have} / ${repos.length} 个仓库有`
      : undefined;
  };
  return (
    <>
      <DockInput
        accessibilityLabel="搜索分支"
        placeholder="搜索分支"
        autoCapitalize="none"
        autoCorrect={false}
        value={q}
        onChangeText={setQ}
        style={{ backgroundColor: c.fill }}
      />
      <Segments
        label="分支排序"
        options={(['shared', 'recent', 'name'] as const)
          .filter((s) => s !== 'shared' || group)
          .map((s) => [s, sortNames[s]] as const)}
        value={sort}
        onPick={(s) => {
          setSort(s);
          local.setItem(SORT_KEY, s);
        }}
      />
      {(got?.branches ?? []).map((b) => (
        <Choice
          key={b.name}
          label={b.name}
          sub={lacking(b)}
          on={b.name === props.selected}
          onPress={() => props.onPick(b)}
        />
      ))}
      <SheetError>{error}</SheetError>
      {!error && (!got || !got.branches.length || got.more) && (
        <Text style={[styles.note, { color: c.textTertiary }]}>
          {!got
            ? '正在读取…'
            : !got.branches.length
              ? '没有匹配的分支'
              : '只列出一部分，多输入几个字能找到其他的'}
        </Text>
      )}
    </>
  );
}

const styles = StyleSheet.create({
  from: { flexDirection: 'row', alignItems: 'center', gap: 10, minHeight: 50 },
  label: { fontSize: 16, lineHeight: 22 },
  value: { flex: 1, fontSize: 16, lineHeight: 22, fontWeight: '600' },
  row: { flexDirection: 'row', alignItems: 'flex-end' },
  grow: { flex: 1 },
  inner: { paddingLeft: space.lg },
  note: { fontSize: 13, lineHeight: 18, paddingVertical: space.sm },
  done: { marginTop: space.md },
});
