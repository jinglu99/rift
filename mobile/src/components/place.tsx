import { bossy } from '@shared/bosses';
import { repoBranch } from '@shared/groupworktree';
import { projectNamer } from '@shared/projects';
import { projectOf, taskDir } from '@shared/sameproject';
import type { DeviceTask } from '@shared/state';
import type { TaskGit } from '@shared/types';
import {
  type PlaceAct,
  placeLine,
  placeTitle,
  type Workplace,
  workplace,
} from '@shared/workplace';
import { router } from 'expo-router';
import { useEffect, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Icon } from '@/components/icon';
import { ProjectIcon } from '@/components/project-icon';
import { Sheet, SheetItem } from '@/components/sheet';
import { copy } from '@/components/toast';
import { usePanes } from '@/layout/panes';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useTaskGit } from '@/rift/use-task-git';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// usePlaceOf says where a task works, in the words every client uses for it (decision 0293).
export function usePlaceOf(): (
  t: DeviceTask,
  git: TaskGit | null,
) => Workplace {
  const { devices, deviceName, deviceOnline, me, projects, same } =
    useTaskStore();
  const called = projectNamer(projects);
  return (task, git) => {
    const on = devices?.find((d) => d.info.device_id === task.device);
    return workplace({
      task,
      git,
      // As its own device calls it, whatever the others do.
      project: called(task.device, taskDir(task)) ?? projectOf(task, same),
      deviceName: deviceName(task.device),
      online: deviceOnline(task.device),
      here: false,
      server: on?.kind === 'server' || !!on?.info.platform?.startsWith('linux'),
      me,
      phone: true,
    });
  };
}

// PlaceLine is that in one line below the title of a task, which leads to all of it.
export function PlaceLine(props: {
  task: DeviceTask;
  git: TaskGit | null;
  onPress(): void;
}) {
  const c = usePalette();
  const line = placeLine(usePlaceOf()(props.task, props.git));
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`${placeTitle}：${line.join('，')}`}
      hitSlop={{ top: 4, bottom: 10, left: 8, right: 8 }}
      onPress={props.onPress}
      style={({ pressed }) => [styles.line, { opacity: pressed ? 0.5 : 1 }]}
    >
      <Text
        numberOfLines={1}
        style={[styles.lineText, { color: c.textTertiary }]}
      >
        {line.join(' / ')}
      </Text>
      <Icon name="chevron-down" size={14} color={c.textTertiary} />
    </Pressable>
  );
}

// PlaceSheet is where a task works in full. The path can be read and copied also while its device is away.
export function PlaceSheet(props: {
  task: DeviceTask;
  // Left out for a task that is not on screen: its branch is asked for here.
  git?: TaskGit | null;
  // Opens its folder beside the conversation; left out, that is opened first.
  onOpen?(act: Exclude<PlaceAct, 'finder'>): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { task } = props;
  const { deviceOnline } = useTaskStore();
  const { split, task: shown } = usePanes();
  const asked = useTaskGit(
    props.git === undefined && !bossy(task) ? task : undefined,
    deviceOnline(task.device),
    0,
  );
  const git = props.git === undefined ? asked : props.git;
  const w = usePlaceOf()(task, git);
  const [repos, setRepos] = useState(false);
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(t);
  }, [copied]);
  const open = (panel: Exclude<PlaceAct, 'finder'>) => {
    props.onClose();
    if (props.onOpen) return props.onOpen(panel);
    const to = taskHref(task.device, task.id);
    const href = { ...to, params: { ...to.params, panel } };
    if (split && shown !== undefined) router.replace(href);
    else router.push(href);
  };
  const small = [styles.small, { color: c.textTertiary }];
  const branch = w.branch !== '' && (
    <Text numberOfLines={1} style={[small, styles.rest]}>
      分支 {w.branch}
    </Text>
  );
  return (
    <Sheet label={placeTitle} title={placeTitle} onClose={props.onClose}>
      <View style={styles.row}>
        <Icon name={w.icon} size={19} color={c.textSecondary} />
        <Text style={[styles.text, { color: c.text }]}>{w.device}</Text>
        {w.how !== '' && <Text style={small}>{w.how}</Text>}
      </View>
      {w.project !== undefined && (
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={[w.project, w.branch && `分支 ${w.branch}`]
            .filter(Boolean)
            .join('，')}
          accessibilityHint={
            w.copy
              ? '点一下复制分支'
              : git?.repos?.length
                ? '点一下看每个仓库的分支'
                : undefined
          }
          accessibilityState={
            git?.repos?.length ? { expanded: repos } : undefined
          }
          disabled={!w.copy && !git?.repos?.length}
          onPress={() => (w.copy ? void copy(w.copy) : setRepos(!repos))}
          style={({ pressed }) => [styles.row, { opacity: pressed ? 0.5 : 1 }]}
        >
          <ProjectIcon name={w.project.split(' · ')[0]} size={19} />
          <Text numberOfLines={2} style={[styles.text, { color: c.text }]}>
            {w.project}
          </Text>
          {branch}
        </Pressable>
      )}
      {repos &&
        git?.repos?.map((r) => (
          <Pressable
            key={r.name}
            accessibilityRole="button"
            accessibilityLabel={`${r.name}：${repoBranch(r)}`}
            accessibilityHint="点一下复制"
            onPress={() => void copy(r.branch || r.commit || '')}
            style={({ pressed }) => [
              styles.repo,
              { opacity: pressed ? 0.5 : 1 },
            ]}
          >
            <Text style={[styles.small, { color: c.text }]}>{r.name}</Text>
            <Text numberOfLines={1} style={[small, styles.rest]}>
              {repoBranch(r)}
            </Text>
          </Pressable>
        ))}
      <View style={styles.kind}>
        <Text style={[styles.text, styles.bold, { color: c.text }]}>
          {w.kind}
          {!!w.tag && (
            <Text style={[styles.tag, { color: c.textTertiary }]}>
              {'  '}
              {w.tag}
            </Text>
          )}
        </Text>
        <Text style={[styles.about, { color: c.textSecondary }]}>
          {w.about}
        </Text>
      </View>
      <View style={[styles.path, { backgroundColor: c.fill }]}>
        <Text selectable style={[styles.mono, { color: c.text }]}>
          {w.path}
        </Text>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={copied ? '已复制路径' : '复制路径'}
          onPress={() => void copy(w.path).then(() => setCopied(true))}
          style={({ pressed }) => [
            styles.copy,
            { backgroundColor: c.surface, opacity: pressed ? 0.6 : 1 },
          ]}
        >
          <Icon name={copied ? 'check' : 'copy'} size={16} color={c.text} />
          <Text style={[styles.copyText, { color: c.text }]}>
            {copied ? '已复制' : '复制路径'}
          </Text>
        </Pressable>
      </View>
      {w.acts.map((a) => (
        <SheetItem
          key={a.act}
          label={a.label}
          icon={a.icon}
          why={a.why}
          disabled={a.why !== undefined}
          onPress={() => a.act !== 'finder' && open(a.act)}
        />
      ))}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  line: {
    flexDirection: 'row',
    alignItems: 'center',
    alignSelf: 'flex-start',
    gap: 4,
    maxWidth: '100%',
  },
  lineText: { flexShrink: 1, fontSize: 13, lineHeight: 18 },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 40,
  },
  text: { flexShrink: 1, fontSize: 16, lineHeight: 23 },
  bold: { fontWeight: '600' },
  small: { fontSize: 14, lineHeight: 20 },
  rest: { flex: 1, minWidth: 96 },
  repo: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 40,
    paddingLeft: 19 + space.md,
  },
  kind: { gap: 2, paddingTop: space.sm, paddingBottom: space.md },
  tag: { fontFamily: 'monospace', fontSize: 13, fontWeight: '400' },
  about: { fontSize: 14, lineHeight: 21 },
  path: {
    gap: space.md,
    marginBottom: space.sm,
    padding: 14,
    borderRadius: radius.container,
  },
  mono: { fontFamily: 'monospace', fontSize: 14, lineHeight: 21 },
  copy: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: space.sm,
    minHeight: 44,
    borderRadius: 12,
  },
  copyText: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
});
