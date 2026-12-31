import { ownFiles } from '@shared/attachments';
import { joinMessage, messageProblem, splitMessage } from '@shared/pasted';
import { labelsOf, takenWhole } from '@shared/projectref';
import { retryFrom } from '@shared/rewind';
import { routes } from '@shared/routes';
import type { AttachmentRef } from '@shared/types';
import { useState } from 'react';
import { StyleSheet, Text, TextInput, View } from 'react-native';

import { Button } from '@/components/button';
import { useTagged } from '@/components/tagged';
import { Attached } from '@/components/media';
import { PastedCards } from '@/components/pasted';
import { QuoteCards } from '@/components/quotes';
import { RewindFiles, useRewindOptions } from '@/components/rewind-sheet';
import { Sheet, SheetError, SheetSwitch } from '@/components/sheet';
import { useTaskStore } from '@/rift/tasks';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// EditSheet changes a message and sends it again from where it was: it goes back to before the message first.
export function EditSheet(props: {
  device: string;
  id: string;
  // The message's event.
  seq: number;
  message: string;
  attachments: AttachmentRef[];
  // Why the task cannot go back right now.
  blocked?: string;
  // unsent is what could not be sent although the conversation went back already, and why.
  onDone(unsent?: { message: string; why: string }): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { device, id, seq, attachments } = props;
  const { act, send } = useTaskStore();
  const { opts, error: unchecked } = useRewindOptions(device, id, seq);
  const [said] = useState(() => splitMessage(props.message));
  const [text, setText] = useState(said.text);
  const [restore, setRestore] = useState(true);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState('');
  const { pastes, quotes } = said;
  const labels = labelsOf(quotes);
  const shown = useTagged(text, labels);
  const message = joinMessage({ text, pastes, quotes });
  const own = ownFiles(attachments, quotes);
  const empty = joinMessage({ text, pastes }) === '' && own.length === 0;
  const canRestore = !!opts?.code_ok && !!opts.files?.length;
  const tooLong = messageProblem(message);
  const problem =
    failed ||
    (!busy && props.blocked) ||
    unchecked ||
    (opts && !opts.conversation_ok
      ? (opts.conversation_reason ?? '不能回退对话')
      : '') ||
    tooLong ||
    '';
  const can = !props.blocked && !!opts?.conversation_ok && !tooLong && !empty;
  const go = async () => {
    setBusy(true);
    setFailed('');
    const { went, error } = await retryFrom(
      () =>
        act(
          routes.rewind(device, id, {
            at_seq: seq,
            conversation: true,
            code: canRestore && restore,
          }),
        ),
      () =>
        send(
          device,
          id,
          message,
          undefined,
          attachments.map((a) => a.id),
        ),
    );
    setBusy(false);
    if (went) props.onDone(error ? { message, why: error } : undefined);
    else setFailed(error ?? '');
  };
  const quiet = { color: c.textTertiary };
  return (
    <Sheet
      label="编辑后重试"
      title="编辑后重试"
      onClose={() => !busy && props.onClose()}
    >
      <QuoteCards quotes={quotes} home={{ device, id }} />
      {own.length > 0 && <Attached list={own} own />}
      <PastedCards pastes={pastes} />
      <TextInput
        accessibilityLabel="修改这条消息"
        autoFocus
        multiline
        editable={!busy}
        {...shown}
        onChangeText={(next) =>
          setText(takenWhole(text, next, labels)?.text ?? next)
        }
        style={[styles.input, { color: c.text, backgroundColor: c.fill }]}
      />
      {!opts && !unchecked && (
        <Text style={[styles.note, quiet]}>正在检查 Claude 改过的文件…</Text>
      )}
      {canRestore && (
        <>
          <SheetSwitch
            label="同时恢复文件"
            note="把 Claude 改过的文件恢复到这条消息发出之前"
            on={restore}
            disabled={busy}
            onChange={setRestore}
          />
          {restore && <RewindFiles opts={opts} />}
        </>
      )}
      {opts?.conversation_ok && !opts.code_ok && (
        <Text style={[styles.note, quiet]}>
          文件保持现在的样子：{opts.code_reason ?? '不能恢复文件'}
        </Text>
      )}
      <Text style={[styles.note, quiet]}>
        发送后，这条消息之后的对话会收起，Claude 不再记得。
      </Text>
      <SheetError>{problem}</SheetError>
      <View style={styles.pair}>
        <Button
          label="取消"
          disabled={busy}
          onPress={props.onClose}
          style={styles.half}
        />
        <Button
          label="发送"
          primary
          busy={busy}
          disabled={!can}
          onPress={() => void go()}
          style={styles.half}
        />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  input: {
    minHeight: 110,
    maxHeight: 240,
    marginVertical: space.sm,
    paddingHorizontal: 14,
    paddingVertical: space.md,
    borderRadius: radius.container,
    fontSize: 16,
    lineHeight: 24,
    textAlignVertical: 'top',
  },
  note: { fontSize: 13, lineHeight: 18 },
  pair: { flexDirection: 'row', gap: space.sm, paddingTop: space.md },
  half: { flex: 1 },
});
