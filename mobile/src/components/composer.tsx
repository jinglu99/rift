import type { DeviceTask } from '@shared/state';
import type { AttachmentRef, SendMode } from '@shared/types';
import { useEffect, useRef, useState } from 'react';
import { Pressable, StyleSheet, TextInput, View } from 'react-native';

import { Button } from '@/components/button';
import { Dock, DockError } from '@/components/dock';
import { CommandList } from '@/components/command-list';
import { DraftStrip } from '@/components/draft-strip';
import { Icon } from '@/components/icon';
import { EnterSends } from '@/components/input-view';
import { drafting, PastedStrip } from '@/components/pasted';
import { Planning, TaskOptions } from '@/components/task-options';
import { useKept } from '@/rift/kept';
import { useAttachments } from '@/rift/use-attachments';
import { useCommands } from '@/rift/use-commands';
import { radius, space } from '@/theme/tokens';
import { useSized } from '@/theme/look';
import { usePalette } from '@/theme/use-palette';

type Props = {
  // The task it writes to, whose draft it keeps.
  task: DeviceTask;
  // A message that was gone back on, by its count: its files are to go with the next one again.
  restore?: { n: number; refs: AttachmentRef[] };
  // The agent is working, so a message becomes an interjection and the stop button shows.
  active: boolean;
  // Why nothing can be sent right now; replaces the placeholder and locks the input.
  blocked: string | null;
  // The first message still waits for the init script, so text can only be queued.
  firstPending?: boolean;
  // Each resolves with an error message to show, or null on success.
  onSend(
    text: string,
    mode?: SendMode,
    attachments?: string[],
  ): Promise<string | null>;
  onInterrupt(): Promise<string | null>;
};

// What the buttons do: during a turn an empty box stops it and text is queued or steered in;
// otherwise text is simply sent.
export function composerMode(
  active: boolean,
  hasText: boolean,
): 'interrupt' | 'send' | 'queue' {
  if (!active) return 'send';
  return hasText ? 'queue' : 'interrupt';
}

export function Composer({
  task,
  restore,
  active,
  blocked,
  firstPending = false,
  onSend,
  onInterrupt,
}: Props) {
  const c = usePalette();
  const sized = useSized();
  const [text, setText] = useKept(`draft:${task.key}`, () => '');
  const [pastes, setPastes] = useKept<string[]>(`pastes:${task.key}`, () => []);
  const draft = drafting({ text, pastes }, (to) => {
    setText(to.text);
    setPastes(to.pastes);
  });
  const { device, id: taskId } = task;
  const files = useAttachments({ key: task.key, device, taskId });
  const back = useRef(files.restore);
  back.current = files.restore;
  useEffect(() => {
    if (restore?.n) back.current(restore.refs);
  }, [restore]);
  const commands = useCommands({
    device,
    agent: task.agent,
    workdir: task.workdir,
    ready: !blocked,
    text,
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const run = async (fn: () => Promise<string | null>) => {
    setBusy(true);
    setError('');
    const err = await fn();
    setBusy(false);
    if (err) setError(err);
    return err === null;
  };

  const send = async (mode?: SendMode) => {
    const t = draft.message;
    if (draft.problem) return setError(draft.problem);
    if (!hasText || files.uploading || busy || blocked) return;
    let ids: string[] = [];
    const sent = await run(async () => {
      const got = await files.ids();
      if (!got) return '附件没有传上去，先重试或移除它';
      ids = got;
      return onSend(t, mode, ids);
    });
    if (!sent) return;
    // More may have been written while it was on its way.
    setText((now) => (now.trim() === text.trim() ? '' : now));
    setPastes((now) => now.filter((p) => !pastes.includes(p)));
    files.sent(ids);
  };

  // A file alone is a message too.
  const hasText = draft.message !== '' || files.drafts.length > 0;
  const mode = composerMode(active || (firstPending && hasText), hasText);
  const canSend =
    (draft.message !== '' || files.ready) &&
    !files.uploading &&
    !busy &&
    !blocked;
  return (
    <Dock>
      <DockError>{error || files.error}</DockError>
      <CommandList
        items={commands.items}
        onPick={(x) => setText(commands.complete(x))}
      />
      <Planning task={task} disabled={!!blocked} />
      <DraftStrip files={files} device={device} taskId={taskId} />
      <PastedStrip
        pastes={pastes}
        onRemove={draft.remove}
        onOpen={draft.open}
      />
      <View style={styles.row}>
        <TaskOptions
          task={task}
          files={files}
          disabled={!!blocked}
          takeDraft={() => {
            setText('');
            setPastes([]);
            return { text, pastes };
          }}
        />
        <EnterSends
          onSend={
            canSend
              ? () => void send(mode === 'queue' ? 'queue' : undefined)
              : undefined
          }
          style={styles.field}
        >
          <TextInput
            accessibilityLabel="消息"
            editable={!blocked}
            multiline
            value={text}
            onChangeText={draft.type}
            placeholder={
              blocked ?? (active ? '插话，或者排到这一轮后面' : '继续说')
            }
            placeholderTextColor={c.textTertiary}
            style={[styles.text, sized(16, 24), { color: c.text }]}
          />
        </EnterSends>
        {canSend && mode === 'send' && (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel="发送"
            onPress={() => void send()}
            style={({ pressed }) => [
              styles.round,
              { backgroundColor: c.cta, opacity: pressed ? 0.7 : 1 },
            ]}
          >
            <Icon name="up" color={c.ctaText} />
          </Pressable>
        )}
        {mode === 'interrupt' && (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel="中断"
            disabled={busy || !!blocked}
            onPress={() => void run(onInterrupt)}
            style={({ pressed }) => [
              styles.round,
              {
                backgroundColor: c.cta,
                opacity: busy || blocked ? 0.5 : pressed ? 0.7 : 1,
              },
            ]}
          >
            <View style={[styles.square, { backgroundColor: c.ctaText }]} />
          </Pressable>
        )}
      </View>
      {mode === 'queue' && (
        <View style={styles.pair}>
          {!firstPending && (
            <Button
              label="插话"
              disabled={!canSend}
              onPress={() => void send('steer')}
              style={styles.half}
            />
          )}
          <Button
            label="排队"
            primary
            disabled={!canSend}
            onPress={() => void send('queue')}
            style={styles.half}
          />
        </View>
      )}
    </Dock>
  );
}

const styles = StyleSheet.create({
  row: {
    flexDirection: 'row',
    alignItems: 'flex-end',
    gap: space.sm,
    minHeight: 44,
    margin: -space.xs,
  },
  field: { flex: 1, minWidth: 0 },
  text: {
    maxHeight: 168,
    paddingVertical: 10,
    paddingHorizontal: space.sm,
  },
  round: {
    width: 44,
    height: 44,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  square: { width: 14, height: 14, borderRadius: 3 },
  pair: { flexDirection: 'row', gap: space.sm },
  half: { flex: 1 },
});
