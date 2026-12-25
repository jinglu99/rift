import { routes } from '@shared/routes';
import type { RewindOptions } from '@shared/types';
import { useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Choice, Sheet, SheetError } from '@/components/sheet';
import { useRiftClient } from '@/rift/context';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Kind = 'both' | 'conversation' | 'code';

const kinds: { kind: Kind; label: string; sub: string }[] = [
  {
    kind: 'both',
    label: '对话和代码',
    sub: '对话回到这条消息之前，Claude 改过的文件也恢复到那时',
  },
  { kind: 'conversation', label: '只回退对话', sub: '文件保持现在的样子' },
  {
    kind: 'code',
    label: '只回退代码',
    sub: '对话不动，只把文件恢复到这条消息发出之前',
  },
];

const FILES = 8;

// useRewindOptions asks the device what going back to before the message at seq can take back.
export function useRewindOptions(device: string, id: string, seq: number) {
  const client = useRiftClient();
  const [opts, setOpts] = useState<RewindOptions | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    if (!client) return;
    let live = true;
    client.run<RewindOptions>(routes.rewindOptions(device, id, seq)).then(
      (o) => live && setOpts(o),
      (e: unknown) =>
        live &&
        setError(`没能检查：${e instanceof Error ? e.message : String(e)}`),
    );
    return () => {
      live = false;
    };
  }, [client, device, id, seq]);
  return { opts, error };
}

// RewindFiles lists the files going back would restore.
export function RewindFiles({ opts }: { opts: RewindOptions }) {
  const c = usePalette();
  const files = opts.files ?? [];
  const quiet = { color: c.textTertiary };
  return (
    <View style={styles.files}>
      <Text style={[styles.note, { color: c.textSecondary }]}>
        会恢复 {files.length} 个文件（+{opts.insertions ?? 0} −
        {opts.deletions ?? 0}）
      </Text>
      {files.slice(0, FILES).map((f) => (
        <Text key={f} style={[styles.file, { color: c.textSecondary }]}>
          {f}
        </Text>
      ))}
      {files.length > FILES && (
        <Text style={[styles.note, quiet]}>
          等 {files.length - FILES} 个文件
        </Text>
      )}
      <Text style={[styles.note, quiet]}>
        只能恢复 Claude
        用编辑、写文件工具改过的文件；它在终端里跑命令改出的东西恢复不了。
      </Text>
    </View>
  );
}

// RewindSheet asks what going back to before a message takes back (decision 0144).
export function RewindSheet(props: {
  device: string;
  id: string;
  // The message's event.
  seq: number;
  // talk: the conversation went back too, so the message is to be written again.
  onDone(talk: boolean): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { device, id, seq } = props;
  const { act } = useTaskStore();
  const { opts, error: unchecked } = useRewindOptions(device, id, seq);
  const [failed, setFailed] = useState('');
  const error = failed || unchecked;
  const [wanted, setWanted] = useState<Kind>();
  const [busy, setBusy] = useState(false);
  const files = opts?.files ?? [];
  const code = !opts
    ? ''
    : !opts.code_ok
      ? (opts.code_reason ?? '不能恢复文件')
      : files.length
        ? ''
        : '这条消息之后 Claude 没有改过文件';
  const talk =
    !opts || opts.conversation_ok
      ? ''
      : (opts.conversation_reason ?? '不能回退对话');
  const why: Record<Kind, string> = {
    both: talk || code,
    conversation: talk,
    code,
  };
  const can = (k: Kind) => !!opts && !why[k];
  const kind =
    wanted && can(wanted) ? wanted : kinds.find((k) => can(k.kind))?.kind;
  const go = async () => {
    if (!kind) return;
    setBusy(true);
    setFailed('');
    const err = await act(
      routes.rewind(device, id, {
        at_seq: seq,
        conversation: kind !== 'code',
        code: kind !== 'conversation',
      }),
    );
    setBusy(false);
    if (err) setFailed(err);
    else props.onDone(kind !== 'code');
  };
  const quiet = { color: c.textTertiary };
  return (
    <Sheet
      label="回退"
      title="回退到这条消息之前？"
      onClose={() => !busy && props.onClose()}
    >
      <Text style={[styles.p, { color: c.textSecondary }]}>
        回退对话后，这条消息会放回输入框，Claude
        不再记得之后的内容；回退掉的几轮仍保留在记录里，可以展开查看。
      </Text>
      {!opts && !error && (
        <Text style={[styles.note, quiet]}>正在检查 Claude 改过的文件…</Text>
      )}
      {opts &&
        kinds.map((k) => (
          <Choice
            key={k.kind}
            label={k.label}
            sub={why[k.kind] || k.sub}
            on={kind === k.kind}
            disabled={!can(k.kind) || busy}
            onPress={() => setWanted(k.kind)}
          />
        ))}
      {opts && files.length > 0 && kind !== 'conversation' && (
        <RewindFiles opts={opts} />
      )}
      <SheetError>{error}</SheetError>
      <View style={styles.pair}>
        <Button
          label="取消"
          disabled={busy}
          onPress={props.onClose}
          style={styles.half}
        />
        <Button
          label={busy ? '正在回退…' : '回退'}
          danger
          disabled={busy || !kind}
          onPress={() => void go()}
          style={styles.half}
        />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  p: { fontSize: 15, lineHeight: 21, paddingBottom: space.sm },
  note: { fontSize: 13, lineHeight: 18 },
  files: { gap: space.xs, paddingVertical: space.sm },
  file: { fontFamily: 'monospace', fontSize: 13, lineHeight: 18 },
  pair: { flexDirection: 'row', gap: space.sm, paddingTop: space.md },
  half: { flex: 1 },
});
