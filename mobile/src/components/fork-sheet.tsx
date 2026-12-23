import { routes } from '@shared/routes';
import type { ForkOptions, Task } from '@shared/types';
import { useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { DockInput } from '@/components/dock';
import {
  Choice,
  Sheet,
  SheetError,
  SheetHeading,
  SheetSwitch,
} from '@/components/sheet';
import { useRiftClient } from '@/rift/context';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const msgId = () =>
  `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;

// ForkSheet starts a task that goes on from the end of a turn: in the same folder, or in a new worktree.
export function ForkSheet(props: {
  device: string;
  id: string;
  // The turn's turn_done.
  seq: number;
  // A chat's fork shares its folder, so there is nothing to choose.
  chat: boolean;
  onDone(t: Task): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { device, id, chat } = props;
  const client = useRiftClient();
  const [opts, setOpts] = useState<ForkOptions | null>(null);
  const [checked, setChecked] = useState('');
  const [apart, setApart] = useState(false);
  const [branch, setBranch] = useState('');
  const [carry, setCarry] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => {
    if (!client || chat) return;
    let live = true;
    client.run<ForkOptions>(routes.forkOptions(device, id)).then(
      (o) => {
        if (!live) return;
        setOpts(o);
        setBranch(o.default_branch ?? '');
      },
      (e: unknown) =>
        live && setChecked(e instanceof Error ? e.message : String(e)),
    );
    return () => {
      live = false;
    };
  }, [client, device, id, chat]);
  const go = async () => {
    if (!client) return;
    setBusy(true);
    setError('');
    try {
      props.onDone(
        await client.run<Task>(
          routes.fork(device, id, {
            at_seq: props.seq,
            client_msg_id: msgId(),
            ...(apart
              ? {
                  worktree: {
                    branch: branch.trim(),
                    carry_changes: carry && !!opts?.dirty,
                  },
                }
              : {}),
          }),
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };
  return (
    <Sheet
      label="分叉"
      title="从这一轮分叉出新任务？"
      onClose={() => !busy && props.onClose()}
    >
      <Text style={[styles.p, { color: c.textSecondary }]}>
        新任务带着到这一轮为止的对话，Agent
        也记得这些内容，之后两个任务互不影响。分叉只复制对话，不会把文件恢复到这一轮时的样子。
      </Text>
      {!chat && (
        <>
          <Choice
            label="留在当前目录"
            sub="和原任务用同一个目录里的文件"
            on={!apart}
            disabled={busy}
            onPress={() => setApart(false)}
          />
          <Choice
            label="新建 worktree"
            sub={
              checked
                ? `没能检查：${checked}`
                : !opts
                  ? '正在检查…'
                  : opts.worktree_ok
                    ? '在新分支的独立目录里改代码，和原任务的文件互不影响'
                    : (opts.worktree_reason ?? '不能新建 worktree')
            }
            on={apart}
            disabled={!opts?.worktree_ok || busy}
            onPress={() => setApart(true)}
          />
        </>
      )}
      {apart && (
        <>
          <SheetHeading>新分支名</SheetHeading>
          <DockInput
            accessibilityLabel="新分支名"
            autoCapitalize="none"
            autoCorrect={false}
            value={branch}
            onChangeText={setBranch}
            style={{ backgroundColor: c.fill }}
          />
          {opts?.dirty && (
            <SheetSwitch
              label="带上未提交的改动"
              on={carry}
              onChange={setCarry}
            />
          )}
        </>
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
          label={busy ? '正在分叉…' : '分叉'}
          primary
          disabled={busy || (apart && !branch.trim())}
          onPress={() => void go()}
          style={styles.half}
        />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  p: { fontSize: 15, lineHeight: 21, paddingBottom: space.sm },
  pair: { flexDirection: 'row', gap: space.sm, paddingTop: space.md },
  half: { flex: 1 },
});
