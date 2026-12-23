import { routes } from '@shared/routes';
import { categoryDesc } from '@shared/settingsnav';
import type {
  AdminUser,
  InviteResponse,
  ResetPasswordResponse,
} from '@shared/types';
import { useState } from 'react';

import { Button } from '@/components/button';
import {
  Entry,
  Field,
  Group,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { ShareText } from '@/components/settings/share-text';
import { Sheet, SheetItem } from '@/components/sheet';
import { useAccount } from '@/rift/session';
import { useAsk, useRead } from '@/rift/use-ask';

type Act = 'disable' | 'enable' | 'reset-password';

// UsersPage is for admins: who uses this server, and inviting more.
export function UsersPage() {
  const ask = useAsk();
  const me = useAccount()?.account;
  const users = useRead<AdminUser[]>(routes.server('GET', 'admin/users'));
  const [picked, setPicked] = useState<AdminUser | null>(null);
  const [asking, setAsking] = useState<{ user: AdminUser; act: Act } | null>(
    null,
  );
  const [temp, setTemp] = useState<{ login: string; password: string }>();
  const [name, setName] = useState('');
  const [invite, setInvite] = useState<InviteResponse>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  if (!me?.is_admin)
    return (
      <SettingPage title="用户">
        <Note>只有管理员能管理用户。</Note>
      </SettingPage>
    );
  const run = async (u: AdminUser, act: Act) => {
    const r = await ask<ResetPasswordResponse>(
      routes.server('POST', `admin/users/${u.user_id}/${act}`)!,
    );
    if (!r.ok) return r.error;
    if (act === 'reset-password')
      setTemp({ login: u.login, password: r.data.temporary_password });
    await users.reload();
    return null;
  };
  const send = async () => {
    setBusy(true);
    setError('');
    const r = await ask<InviteResponse>(
      routes.server('POST', 'admin/invites', { display_name: name.trim() })!,
    );
    setBusy(false);
    if (!r.ok) return setError(r.error);
    setInvite(r.data);
    setName('');
  };
  const called = (u: AdminUser) => u.display_name || u.login;
  return (
    <SettingPage title="用户">
      <Note>{categoryDesc('users', 'phone')}</Note>
      <Problem>{users.error}</Problem>
      {users.loading && <Note>正在读取…</Note>}
      <Group>
        {users.data?.map((u) => {
          const own = u.user_id === me.user_id;
          return (
            <Entry
              key={u.user_id}
              label={called(u)}
              icon="user"
              note={[
                u.login,
                own && '你自己',
                u.is_admin && '管理员',
                u.disabled && '已停用',
                `${u.devices} 台设备`,
              ]
                .filter(Boolean)
                .join('，')}
              warn={u.disabled}
              disabled={own}
              end={own ? null : undefined}
              onPress={() => setPicked(u)}
            />
          );
        })}
      </Group>
      <Group title="邀请用户">
        <Field
          label="对方的名字"
          value={name}
          onChangeText={setName}
          placeholder="例如：小陈"
        />
        <Problem>{error}</Problem>
        <Button
          label="生成邀请链接"
          primary
          busy={busy}
          disabled={!name.trim()}
          onPress={() => void send()}
          style={{ marginTop: 14 }}
        />
        {invite && (
          <>
            <Note>
              把这条链接发给对方，7
              天内有效，只能用一次。对方打开后设置登录名和密码即可。
            </Note>
            <ShareText text={invite.link} label="邀请链接" />
          </>
        )}
      </Group>
      {picked && (
        <Sheet
          label={`管理 ${called(picked)}`}
          title={called(picked)}
          onClose={() => setPicked(null)}
        >
          <SheetItem
            label="重置密码"
            icon="lock"
            note="生成一个临时密码，对方登录后要马上改"
            onPress={() => {
              setAsking({ user: picked, act: 'reset-password' });
              setPicked(null);
            }}
          />
          <SheetItem
            label={picked.disabled ? '恢复使用' : '停用'}
            icon={picked.disabled ? 'check' : 'close'}
            danger={!picked.disabled}
            note={
              picked.disabled
                ? undefined
                : '停用后对方不能再登录和使用 Rift；以后可以恢复'
            }
            onPress={() => {
              setAsking({
                user: picked,
                act: picked.disabled ? 'enable' : 'disable',
              });
              setPicked(null);
            }}
          />
        </Sheet>
      )}
      {asking && (
        <Confirm
          {...{
            'reset-password': {
              title: `重置 ${called(asking.user)} 的密码？`,
              body: '原来的密码马上不能用了，新的临时密码只显示一次。',
              action: '重置',
            },
            disable: {
              title: `停用 ${called(asking.user)}？`,
              body: '停用后对方不能再登录和使用 Rift；以后可以恢复。',
              action: '停用',
            },
            enable: {
              title: `恢复 ${called(asking.user)}？`,
              body: '恢复后对方可以用原来的密码登录。',
              action: '恢复',
              danger: false,
            },
          }[asking.act]}
          onYes={() => run(asking.user, asking.act)}
          onClose={() => setAsking(null)}
        />
      )}
      {temp && !asking && (
        <Sheet
          label="临时密码"
          title={`${temp.login} 的临时密码`}
          onClose={() => setTemp(undefined)}
        >
          <Note>只显示这一次。把它告诉对方，对方登录后要马上改密码。</Note>
          <ShareText text={temp.password} label="临时密码" />
        </Sheet>
      )}
    </SettingPage>
  );
}
