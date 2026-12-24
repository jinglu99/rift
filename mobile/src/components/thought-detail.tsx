import { startTime } from '@shared/background';
import { findDetail } from '@shared/detail';
import { sizeText } from '@shared/files';
import { routes } from '@shared/routes';
import {
  conversation,
  isLive,
  runText,
  type Step,
  taskKey,
  withCarried,
} from '@shared/state';
import type { StepOutput } from '@shared/types';
import { memo, useEffect, useMemo, useRef, useState } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';

import { StepActions } from '@/components/feed-row';
import { IconButton } from '@/components/icon-button';
import { PanelPage } from '@/components/panel-page';
import { copy } from '@/components/toast';
import { useFollow } from '@/components/use-follow';
import { useRiftClient } from '@/rift/context';
import { useTaskStore } from '@/rift/tasks';
import { usePoll } from '@/rift/use-poll';
import { useStepAction } from '@/rift/use-step-action';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const PIECE = 1500;

// pieces cuts a text between lines: Android is slow with one that is many screens long, and only the last of them
// changes while the agent thinks.
export function pieces(text: string): string[] {
  const out: string[] = [];
  let part = '';
  for (const line of text.split('\n')) {
    if (part.length > PIECE) {
      out.push(part);
      part = line;
    } else part = part === '' && !out.length ? line : `${part}\n${line}`;
  }
  return [...out, part];
}

const Piece = memo(function Piece({ text }: { text: string }) {
  const c = usePalette();
  return (
    <Text selectable style={[styles.text, { color: c.textSecondary }]}>
      {text}
    </Text>
  );
});

// ThoughtDetail is all of one stretch of thinking, or a command with all of its output.
export function ThoughtDetail(props: {
  device: string;
  id: string;
  // By its key.
  thought: string;
  // To what it lies over.
  onBack?(): void;
  onClose(): void;
}) {
  const { device, id } = props;
  const c = usePalette();
  const { state, history, openHistory } = useTaskStore();
  const key = taskKey(device, id);
  const task = state.tasks[key];
  const known = !!task;
  const events = state.events[key];
  const carried = state.carried[key];
  useEffect(() => {
    if (known) openHistory(device, id);
  }, [known, openHistory, device, id]);
  const items = useMemo(
    () => conversation(withCarried(carried, events ?? [])),
    [carried, events],
  );
  const found = findDetail(items, props.thought);
  const loading = history(device, id);
  const page = { onBack: props.onBack, onClose: props.onClose };
  if (found?.kind === 'tool')
    return (
      <CommandDetail
        {...page}
        device={device}
        id={id}
        workdir={task?.workdir ?? ''}
        step={found}
      />
    );
  return (
    <PanelPage
      {...page}
      title="思考过程"
      sub={found ? (found.streaming ? '思考中' : '已结束') : undefined}
    >
      {found ? (
        <Whole text={found.text} streaming={found.streaming} />
      ) : (
        <Text style={[styles.p, { color: c.textTertiary }]}>
          {!known || loading.loading
            ? '正在加载对话记录…'
            : loading.error
              ? `没能加载对话记录：${loading.error}`
              : '找不到这一步。'}
        </Text>
      )}
    </PanelPage>
  );
}

const EVERY = 2000;

// CommandDetail follows the output of a command in the background; that of any other comes when it ends.
function CommandDetail(props: {
  device: string;
  id: string;
  workdir: string;
  step: Step;
  onBack?(): void;
  onClose(): void;
}) {
  const c = usePalette();
  const client = useRiftClient();
  const { device, id, step } = props;
  const run = useStepAction(device, id);
  const live = isLive(step.state);
  const [out, setOut] = useState<StepOutput | null>(null);
  const [error, setError] = useState('');
  const read = () =>
    client?.run<StepOutput>(routes.stepOutput(device, id, step.id)).then(
      (o) => {
        setOut(o);
        setError('');
      },
      (e: unknown) => setError(e instanceof Error ? e.message : String(e)),
    );
  usePoll(() => void read(), EVERY, !!step.background && live);
  // Once more when it is over.
  const last = useRef(read);
  last.current = read;
  useEffect(() => {
    if (step.background && !live) void last.current();
  }, [step.background, live]);
  const command = String(step.input.command ?? '');
  const said = step.background
    ? out
      ? out.output || '还没有输出'
      : ''
    : step.result !== undefined
      ? step.result || '（没有输出）'
      : (step.denied ?? '命令结束后显示输出');
  const at = startTime(step.startedAt);
  const about = String(step.input.description ?? '').trim();
  const label = [styles.label, { color: c.textTertiary }];
  const follow = useFollow(live ? 'end' : 'start');
  return (
    <PanelPage
      title={about || '命令'}
      sub={[runText(step.state), at && `${at} 开始`].filter(Boolean).join('，')}
      onBack={props.onBack}
      onClose={props.onClose}
      right={
        <IconButton
          icon="copy"
          label="复制输出"
          disabled={!said}
          onPress={() => void copy(said, '已复制输出')}
        />
      }
    >
      <ScrollView
        {...follow.props}
        style={styles.scroll}
        contentContainerStyle={styles.body}
      >
        <StepActions
          id={step.id}
          tool={step.tool}
          state={step.state}
          onStep={run.run}
        />
        {run.notice !== '' && (
          <Text
            accessibilityRole="alert"
            style={[styles.text, { color: c.textAttention }]}
          >
            {run.notice}
          </Text>
        )}
        <Text style={label}>命令</Text>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel="复制命令"
          onPress={() => void copy(command, '已复制命令')}
          style={[styles.code, { backgroundColor: c.code }]}
        >
          <Text style={[styles.mono, { color: c.text }]}>{command}</Text>
        </Pressable>
        <Text style={label}>工作目录</Text>
        <Text selectable style={[styles.mono, { color: c.textSecondary }]}>
          {props.workdir}
        </Text>
        <Text style={label}>输出</Text>
        {error !== '' && (
          <Text
            accessibilityRole="alert"
            style={[styles.text, { color: c.textError }]}
          >
            读不到输出：{error}
          </Text>
        )}
        {step.background && out?.truncated && (
          <Text style={[styles.note, { color: c.textTertiary }]}>
            输出较长，只显示最后 8 KB（共 {sizeText(out.total_bytes)}）
          </Text>
        )}
        {said !== '' && (
          <View style={[styles.code, { backgroundColor: c.code }]}>
            {pieces(said).map((p, i) => (
              <Text
                key={i}
                selectable
                style={[
                  styles.mono,
                  { color: step.isError ? c.textError : c.textSecondary },
                ]}
              >
                {p}
              </Text>
            ))}
          </View>
        )}
      </ScrollView>
    </PanelPage>
  );
}

function Whole({ text, streaming }: { text: string; streaming: boolean }) {
  const follow = useFollow(streaming ? 'end' : 'start');
  return (
    <ScrollView
      {...follow.props}
      style={styles.scroll}
      contentContainerStyle={styles.body}
    >
      <View testID="thought-panel">
        {pieces(text).map((p, i) => (
          <Piece key={i} text={p} />
        ))}
      </View>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  scroll: { flex: 1 },
  body: { paddingHorizontal: 20, paddingBottom: space.xl },
  text: { fontSize: 15, lineHeight: 24 },
  p: { fontSize: 15, lineHeight: 21, paddingHorizontal: 20 },
  label: {
    fontSize: 13,
    lineHeight: 18,
    fontWeight: '600',
    paddingTop: space.lg,
    paddingBottom: space.xs,
  },
  note: { fontSize: 13, lineHeight: 18, paddingBottom: space.xs },
  code: { borderRadius: radius.control, padding: space.md },
  mono: { fontFamily: 'monospace', fontSize: 13, lineHeight: 20 },
});
