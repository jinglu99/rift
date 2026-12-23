import { serverCapabilitiesLabel } from '@shared/devices';
import { routes } from '@shared/routes';
import { useState } from 'react';

import {
  Entry,
  Fact,
  Group,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { PasswordForm } from '@/components/settings/password-form';
import { Sheet, SheetSwitch } from '@/components/sheet';
import { toast } from '@/components/toast';
import { useSession } from '@/rift/session';
import { useAsk } from '@/rift/use-ask';

export function AccountPage() {
  const session = useSession();
  const ask = useAsk();
  const [open, setOpen] = useState<'password' | 'logout' | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const { account } = session;
  const me = account?.account;
  const setDirect = async (on: boolean) => {
    setBusy(true);
    const r = await ask(routes.setTryDirect(on));
    if (r.ok) await session.refresh();
    setError(r.ok ? '' : r.error);
    setBusy(false);
  };
  return (
    <SettingPage title="账号">
      <Fact name="名字" value={me?.display_name || me?.login || '—'} />
      <Fact name="登录名" value={me?.login ?? '—'} />
      <Fact name="服务端" value={account?.server_url ?? '—'} />
      {account && (account.server_tailnet || account.server_relay) && (
        <Fact name="连接能力" value={serverCapabilitiesLabel(account)} />
      )}
      {account?.server_tailnet && account.server_relay && (
        <SheetSwitch
          label="尝试直连"
          note="能直接连到设备时不绕服务端，速度更快"
          on={account.try_direct ?? true}
          disabled={busy}
          onChange={(on) => void setDirect(on)}
        />
      )}
      <Problem>{error}</Problem>
      <Group>
        <Entry label="修改密码" onPress={() => setOpen('password')} />
        <Entry label="退出登录" danger onPress={() => setOpen('logout')} />
      </Group>
      {open === 'password' && (
        <Sheet label="修改密码" title="修改密码" onClose={() => setOpen(null)}>
          <PasswordForm
            onDone={() => {
              setOpen(null);
              toast('密码已修改，已登录的设备不受影响');
            }}
          />
        </Sheet>
      )}
      {open === 'logout' && (
        <Confirm
          title="退出登录？"
          body="退出后，这台设备就用不了你的其他设备了，需要重新登录。"
          action="确定退出"
          onYes={() =>
            session.logout().then(
              () => null,
              (e: unknown) => (e instanceof Error ? e.message : String(e)),
            )
          }
          onClose={() => setOpen(null)}
        />
      )}
    </SettingPage>
  );
}
