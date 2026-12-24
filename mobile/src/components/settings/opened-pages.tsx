import { portError, untilText } from '@shared/portgrants';
import { routes } from '@shared/routes';
import type { PortGrants } from '@shared/types';
import { useEffect, useState } from 'react';

import { Button } from '@/components/button';
import { Entry, Field, Group, Note, Problem } from '@/components/setting-page';
import { Choice, Sheet } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { useRiftClient } from '@/rift/context';
import { openPage } from '@/rift/pages';
import { useAsk, useRead } from '@/rift/use-ask';

// useGrants keeps up with whom the device is shared with, which may change on this very page.
function useGrants(device: string) {
  const got = useRead<PortGrants>(routes.portGrants(device));
  const { reload } = got;
  useEffect(() => {
    const again = setInterval(() => void reload(), 5_000);
    return () => clearInterval(again);
  }, [reload]);
  return got;
}

// OpenedPages is for a device's owner: which of its pages people it is shared with may open (decision 0169).
export function OpenedPages({ device }: { device: string }) {
  const ask = useAsk();
  const got = useGrants(device);
  const [adding, setAdding] = useState(false);
  const [port, setPort] = useState('');
  const [user, setUser] = useState('');
  const [error, setError] = useState('');
  const people = got.data?.people;
  // Nobody to open one to, or a device too old for it.
  if (!people?.length) return null;
  const who = user || people[0].user_id;
  const open = async () => {
    const bad = portError(port);
    if (bad) return setError(bad);
    const r = await ask<PortGrants>(
      routes.putPortGrant(device, { port: Number(port), user_id: who }),
    );
    if (!r.ok) return setError(r.error);
    got.set(r.data);
    setAdding(false);
    setPort('');
  };
  const takeBack = async (at: number, id: string) => {
    const r = await ask<PortGrants>(routes.removePortGrant(device, at, id));
    setError(r.ok ? '' : r.error);
    if (r.ok) got.set(r.data);
  };
  return (
    <Group
      title="开放给别人的网页"
      note="这台设备分享给的人，只能打开你在这里开放的网页，24 小时后自动收回。"
    >
      {got.data?.grants.map((g) => (
        <Entry
          key={`${g.port} ${g.user_id}`}
          icon="globe"
          label={`localhost:${g.port} 开放给 ${g.user_name}`}
          note={untilText(g.expires_at, new Date())}
          end={
            <TextButton
              label="收回"
              danger
              onPress={() => void takeBack(g.port, g.user_id)}
            />
          }
        />
      ))}
      <Entry
        icon="plus"
        label="开放一个网页"
        onPress={() => {
          setError('');
          setAdding(true);
        }}
      />
      {!adding && <Problem>{error}</Problem>}
      {adding && (
        <Sheet
          label="开放网页"
          title="开放网页"
          onClose={() => setAdding(false)}
        >
          <Field
            label="端口"
            value={port}
            keyboardType="number-pad"
            placeholder="3000"
            help="网址 localhost: 后面的数字。只认端口：期间换成别的服务，对方也能看到。"
            onChangeText={(t) => {
              setPort(t);
              setError('');
            }}
          />
          {people.map((p) => (
            <Choice
              key={p.user_id}
              label={p.name}
              on={p.user_id === who}
              onPress={() => setUser(p.user_id)}
            />
          ))}
          <Problem>{error}</Problem>
          <Button
            label="开放"
            primary
            disabled={!port}
            onPress={() => void open()}
            style={{ marginTop: 14 }}
          />
        </Sheet>
      )}
    </Group>
  );
}

// PagesForMe lists what the owner of a shared device opened to this user.
export function PagesForMe({ device }: { device: string }) {
  const client = useRiftClient();
  const got = useGrants(device);
  if (!got.data?.grants.length) return null;
  return (
    <Group title="开放给你的网页">
      {got.data.grants.map((g) => (
        <Entry
          key={g.port}
          icon="globe"
          label={`localhost:${g.port}`}
          note={untilText(g.expires_at, new Date())}
          onPress={() =>
            void openPage(client, device, `http://localhost:${g.port}/`)
          }
        />
      ))}
      <Note>点一下，用浏览器打开。</Note>
    </Group>
  );
}
