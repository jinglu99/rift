import { defaultShareDir, shareDirs } from '@shared/account';
import { routes } from '@shared/routes';
import type { AccountDevice, Share, UserSummary } from '@shared/types';
import { useState } from 'react';

import { Button } from '@/components/button';
import { Entry, Field, Group, Note, Problem } from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { Choice, Sheet } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { kindLabel } from '@/rift/account';
import { useUser } from '@/rift/session';
import { useAsk, useRead } from '@/rift/use-ask';
import { variant } from '@/rift/variant';

const nameOf = (s: { display_name: string; login: string }) =>
  s.display_name || s.login;

// ShareDevice is who else may use one of the user's devices, and which folders there.
export function ShareDevice({ device }: { device: AccountDevice }) {
  const path = `devices/${device.device_id}/shares`;
  const ask = useAsk();
  const me = useUser();
  const shares = useRead<Share[]>(routes.server('GET', path));
  const users = useRead<UserSummary[]>(routes.server('GET', 'users'));
  const [picking, setPicking] = useState(false);
  const [editing, setEditing] = useState<{
    id: string;
    name: string;
    dirs: string;
  } | null>(null);
  const [revoking, setRevoking] = useState<Share | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const free = (users.data ?? []).filter(
    (u) =>
      u.user_id !== me && !shares.data?.some((s) => s.user_id === u.user_id),
  );
  const save = async () => {
    if (!editing) return;
    setBusy(true);
    setError('');
    const r = await ask(
      routes.server('PUT', path, {
        user_id: editing.id,
        workdirs: shareDirs(editing.dirs),
      })!,
    );
    setBusy(false);
    if (!r.ok) return setError(r.error);
    setEditing(null);
    await shares.reload();
  };
  const open = (id: string, name: string, dirs: string) => {
    setError('');
    setEditing({ id, name, dirs });
  };
  return (
    <Group
      title="分享"
      note={`被分享的人可以在这台${kindLabel(device.kind)}上、用上面已登录的 Agent 跑任务，只能用给他的目录；审批由他自己做。`}
    >
      <Problem>{shares.error}</Problem>
      {shares.data?.length === 0 && <Note>还没有分享给任何人。</Note>}
      {shares.data?.map((s) => (
        <Entry
          key={s.user_id}
          label={nameOf(s)}
          icon="user"
          note={s.workdirs.join('\n')}
          mono
          end={
            <TextButton label="撤销" danger onPress={() => setRevoking(s)} />
          }
          onPress={() => open(s.user_id, nameOf(s), s.workdirs.join('\n'))}
        />
      ))}
      {free.length > 0 && (
        <Entry
          label="分享给别人"
          icon="plus"
          onPress={() => setPicking(true)}
        />
      )}
      {picking && (
        <Sheet
          label="分享给谁"
          title="分享给谁"
          onClose={() => setPicking(false)}
        >
          {free.map((u) => (
            <Choice
              key={u.user_id}
              label={nameOf(u)}
              sub={u.login}
              on={false}
              onPress={() => {
                setPicking(false);
                open(
                  u.user_id,
                  nameOf(u),
                  defaultShareDir(u.login, variant.filesDir),
                );
              }}
            />
          ))}
        </Sheet>
      )}
      {editing && (
        <Sheet
          label={`分享给 ${editing.name}`}
          title={`分享给 ${editing.name}`}
          onClose={() => setEditing(null)}
        >
          <Field
            label="可以访问的目录"
            mono
            multiline
            value={editing.dirs}
            help="每行一个。对方只能读写这些目录里的文件。"
            onChangeText={(dirs) => setEditing({ ...editing, dirs })}
          />
          <Problem>{error}</Problem>
          <Button
            label="保存"
            primary
            busy={busy}
            disabled={!shareDirs(editing.dirs).length}
            onPress={() => void save()}
            style={{ marginTop: 14 }}
          />
        </Sheet>
      )}
      {revoking && (
        <Confirm
          title={`不再分享给 ${nameOf(revoking)}？`}
          body="撤销后对方不能再用这台设备，正在跑的任务会被中断。"
          action="撤销"
          onYes={async () => {
            const r = await ask(
              routes.server(
                'DELETE',
                `${path}?user_id=${encodeURIComponent(revoking.user_id)}`,
              )!,
            );
            if (!r.ok) return r.error;
            await shares.reload();
            return null;
          }}
          onClose={() => setRevoking(null)}
        />
      )}
    </Group>
  );
}
