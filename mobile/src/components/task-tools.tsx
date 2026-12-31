import { contextCategory, contextLevel, tokenCount } from '@shared/format';
import { bossy } from '@shared/bosses';
import { routes } from '@shared/routes';
import type { DeviceTask } from '@shared/state';
import type { ContextUsage, TaskGit } from '@shared/types';
import { placeLine, placeTitle } from '@shared/workplace';
import { router } from 'expo-router';
import { useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { useOpenPanel, type PanelKind } from '@/components/panels';
import { settingsHref } from '@/components/settings/at';
import { usePlaceOf } from '@/components/place';
import { Sheet, SheetItem } from '@/components/sheet';
import {
  nameOf,
  TaskActions,
  TaskOffline,
  useTaskAction,
} from '@/components/task-menu';
import { useRiftClient } from '@/rift/context';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export const contextPercent = (t: DeviceTask) =>
  t.context_max_tokens
    ? ((t.context_tokens ?? 0) * 100) / t.context_max_tokens
    : undefined;

// TaskTools leads to what can be seen beside a task, offers what can be done with it, leads to where it works and says
// how full its context is.
export function TaskTools(props: {
  task: DeviceTask;
  git: TaskGit | null;
  // Forks from the end of its last turn; why says what keeps that from being done.
  fork: { go(): void; why?: string };
  // Leads to where it works.
  onWhere(): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { task, git } = props;
  const { me } = useTaskStore();
  const placeOf = usePlaceOf();
  const open = useOpenPanel();
  const act = useTaskAction();
  const client = useRiftClient();
  const [live, setLive] = useState<ContextUsage | null>(null);
  const { device, id } = task;
  const known = contextPercent(task) !== undefined;
  useEffect(() => {
    if (!client || !known) return;
    let on = true;
    client.run<ContextUsage>(routes.contextUsage(device, id)).then(
      (u) => on && setLive(u),
      () => {},
    );
    return () => {
      on = false;
    };
  }, [client, known, device, id]);
  const usage: ContextUsage | null = known
    ? (live ?? {
        tokens: task.context_tokens ?? 0,
        max_tokens: task.context_max_tokens!,
        percent: contextPercent(task)!,
        live: true,
      })
    : null;
  const level = usage ? contextLevel(usage.percent) : 'ok';
  const to = (panel: PanelKind) => () => {
    props.onClose();
    open({ panel });
  };
  // The terminal and the project's files are for the device's owner only; riftd refuses anybody else.
  const own = !task.created_by || task.created_by === me;
  return (
    <Sheet label={`${nameOf(task)} 的操作`} onClose={props.onClose}>
      {bossy(task) ? (
        <>
          {task.role === 'boss' && (
            <SheetItem
              label="它的做法"
              icon="settings"
              note="管哪些项目、怎么做事、你的要求"
              onPress={() => {
                props.onClose();
                router.push(settingsHref({ cat: 'bosses' }));
              }}
            />
          )}
        </>
      ) : (
        <>
          <SheetItem label="看改动" icon="diff" onPress={to('review')} />
          <SheetItem label="浏览文件" icon="folder" onPress={to('files')} />
          {own && (
            <SheetItem label="终端" icon="terminal" onPress={to('terminal')} />
          )}
          <SheetItem
            label={placeTitle}
            icon="laptop"
            note={placeLine(placeOf(task, git)).join(' · ')}
            leads
            onPress={() => {
              props.onClose();
              props.onWhere();
            }}
          />
          {task.agent === 'claude-code' && (
            <SheetItem
              label="侧边追问"
              icon="messages"
              note="问一个问题，不打断任务"
              onPress={to('aside')}
            />
          )}
          <SheetItem
            label="后台任务"
            icon="layers-down"
            onPress={to('background')}
          />
          <SheetItem
            label="分叉"
            icon="fork"
            note="从最新一轮分出一个新任务"
            why={props.fork.why}
            disabled={!!props.fork.why}
            onPress={() => {
              props.onClose();
              props.fork.go();
            }}
          />
        </>
      )}
      <View style={[styles.group, { borderTopColor: c.separator }]}>
        <TaskOffline task={task} />
        <TaskActions
          task={task}
          onPick={(a) => {
            props.onClose();
            void act(task, a);
          }}
        />
      </View>
      {usage && (
        <View style={[styles.group, { borderTopColor: c.separator }]}>
          <View accessibilityLabel="上下文用量">
            <View style={styles.fact}>
              <Text style={[styles.name, { color: c.textTertiary }]}>
                上下文
              </Text>
              <Text
                style={[
                  styles.value,
                  {
                    color:
                      level === 'danger'
                        ? c.textError
                        : level === 'warn'
                          ? c.textAttention
                          : c.text,
                  },
                ]}
              >
                已用 {Math.round(usage.percent)}%，{tokenCount(usage.tokens)} /{' '}
                {tokenCount(usage.max_tokens)}
              </Text>
            </View>
            {level !== 'ok' && (
              <Text style={[styles.small, { color: c.textAttention }]}>
                快满了，Claude 会自动压缩较早的对话
              </Text>
            )}
            {usage.categories?.map((x) => (
              <View key={x.name} style={styles.part}>
                <Text style={[styles.small, { color: c.textTertiary }]}>
                  {contextCategory(x.name)}
                </Text>
                <Text style={[styles.small, { color: c.textTertiary }]}>
                  {tokenCount(x.tokens)}
                </Text>
              </View>
            ))}
            {!usage.live && (
              <Text style={[styles.small, { color: c.textTertiary }]}>
                上次一轮结束时的用量
              </Text>
            )}
          </View>
        </View>
      )}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  group: {
    marginTop: space.sm,
    paddingTop: space.sm,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  fact: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 40,
    paddingVertical: space.xs,
  },
  name: { width: 84, fontSize: 14, lineHeight: 20 },
  value: { flex: 1, fontSize: 15, lineHeight: 21 },
  small: { fontSize: 13, lineHeight: 20 },
  part: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    paddingLeft: 84 + space.md,
  },
});
