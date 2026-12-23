import { accountDeviceFor } from '@shared/account';
import { ago } from '@shared/devices';
import { routes } from '@shared/routes';
import type { AccountDevice, Device, LoginCodeResponse } from '@shared/types';
import { useState } from 'react';

import { Entry, Group, Note, Problem } from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { ShareText } from '@/components/settings/share-text';
import { Sheet } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { kindLabel } from '@/rift/account';
import { useAsk, useRead } from '@/rift/use-ask';
import { useNow } from '@/rift/use-now';

export const removalOf = (name: string) =>
  `移除后，${name} 马上和你的其他设备断开，需要重新登录才能再用。`;

// OtherDevices are those of the account that no task can be on, as phones, and the way to add a server.
export function OtherDevices({ devices }: { devices: Device[] }) {
  const ask = useAsk();
  const now = useNow();
  const all = useRead<AccountDevice[]>(routes.server('GET', 'devices'), 15_000);
  const [removing, setRemoving] = useState<AccountDevice | null>(null);
  const [code, setCode] = useState<LoginCodeResponse>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const seen = devices.filter((d) => !d.local && d.kind !== 'phone');
  const rest = (all.data ?? []).filter(
    (a) => !seen.some((d) => accountDeviceFor([a], d)),
  );
  const addServer = async () => {
    setBusy(true);
    const r = await ask<LoginCodeResponse>(
      routes.server('POST', 'login-codes')!,
    );
    setBusy(false);
    setError(r.ok ? '' : r.error);
    if (r.ok) setCode(r.data);
  };
  return (
    <>
      <Group title="添加设备">
        <Entry
          label="添加服务器"
          icon="plus"
          note="生成一条安装命令，在服务器上运行"
          disabled={busy}
          onPress={() => void addServer()}
        />
        <Problem>{error}</Problem>
        <Note>电脑上装好 Rift 并登录这个账号后，会自动出现在这里。</Note>
      </Group>
      {(rest.length > 0 || !!all.error) && (
        <Group title="登录过的其他设备">
          <Problem>{all.error}</Problem>
          {rest.map((d) => (
            <Entry
              key={d.device_id}
              label={d.name}
              icon={
                d.kind === 'phone'
                  ? 'smartphone'
                  : d.kind === 'server'
                    ? 'server'
                    : 'laptop'
              }
              note={`${kindLabel(d.kind)}，${
                d.current
                  ? '这部手机'
                  : d.last_seen_at
                    ? `${ago(d.last_seen_at, now)}在线`
                    : '离线'
              }`}
              end={
                d.current ? null : (
                  <TextButton
                    label="移除"
                    danger
                    onPress={() => setRemoving(d)}
                  />
                )
              }
              disabled={d.current}
              onPress={() => setRemoving(d)}
            />
          ))}
        </Group>
      )}
      {code && (
        <Sheet
          label="添加服务器"
          title="添加服务器"
          onClose={() => setCode(undefined)}
        >
          <Note>
            在服务器的终端里运行这条命令，它会装好 Rift 并以你的账号登录。10
            分钟内有效，只能用一次。
          </Note>
          <ShareText text={code.command} label="安装命令" />
        </Sheet>
      )}
      {removing && (
        <Confirm
          title={`移除 ${removing.name}？`}
          body={removalOf(removing.name)}
          action="确定移除"
          onYes={async () => {
            const r = await ask(
              routes.server('DELETE', `devices/${removing.device_id}`)!,
            );
            if (!r.ok) return r.error;
            await all.reload();
            return null;
          }}
          onClose={() => setRemoving(null)}
        />
      )}
    </>
  );
}
