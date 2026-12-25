import { agentAccounts } from '@shared/devices';
import { agentName } from '@shared/format';
import {
  agentProxyNote,
  agentSource,
  knowsProxies,
  proxyDraft,
  type ProxyDraft,
  proxyExample,
  proxyHint,
  proxyModes,
  proxyProblem,
  proxySetting,
  proxyTooOld,
  sendingDevices,
} from '@shared/netproxy';
import { routes } from '@shared/routes';
import type {
  Device,
  DeviceSettings,
  ProviderView,
  ProxySetting,
  ProxyTestResult,
} from '@shared/types';
import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import {
  Field,
  Group,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { Pick } from '@/components/settings/pick';
import { useProviderView } from '@/components/settings/use-provider-view';
import { Choice, SheetSwitch } from '@/components/sheet';
import { toast } from '@/components/toast';
import { goBack } from '@/layout/go';
import { useTaskStore } from '@/rift/tasks';
import { type Answer, useAsk } from '@/rift/use-ask';
import { useProxies } from '@/rift/use-proxies';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// ProxyPage sets how one source of models, a provider or an agent's own account, is reached from each device.
export function ProxyPage({ source }: { source: string }) {
  const { devices } = useTaskStore();
  const all = useProviderView();
  const account = agentAccounts(devices ?? []).accounts.find(
    (x) => agentSource(x.kind) === source,
  );
  const provider = all.list?.find((v) => v.provider.id === source);
  const list = account
    ? account.on.map((x) => x.d)
    : provider
      ? sendingDevices(provider, devices ?? [])
      : [];
  const { settings, error, save } = useProxies(
    list.map((d) => d.info.device_id),
  );
  const ready = list.filter((d) => knowsProxies(settings[d.info.device_id]));
  const waiting = list.some((d) => !settings[d.info.device_id]);
  const name = account
    ? `${agentName[account.kind]} 账号`
    : (provider?.provider.name ?? '');
  return (
    <SettingPage title="代理" sub={name} below>
      {ready.length ? (
        <Form
          source={source}
          provider={provider}
          list={ready}
          settings={settings}
          onSave={save}
        />
      ) : (
        <>
          <Problem>{error}</Problem>
          {!error && (
            <Note>
              {waiting || !devices || (!account && !all.list && !all.error)
                ? '正在读取…'
                : list.length
                  ? proxyTooOld
                  : '现在没有在线的设备直接连接它。'}
            </Note>
          )}
        </>
      )}
    </SettingPage>
  );
}

function Form(props: {
  source: string;
  provider?: ProviderView;
  list: Device[];
  settings: Record<string, DeviceSettings | undefined>;
  onSave(devices: string[], source: string, set: ProxySetting): Promise<string>;
}) {
  const { source, provider, list, settings } = props;
  const c = usePalette();
  const ask = useAsk();
  const saved = (id: string) => settings[id]?.proxies?.[source];
  const [device, setDevice] = useState(
    () =>
      // The one that has something set is the likeliest to be changed.
      (list.find((d) => saved(d.info.device_id)) ?? list[0]).info.device_id,
  );
  const [d, setD] = useState(() => proxyDraft(saved(device)));
  const [also, setAlso] = useState<string[]>([]);
  const [busy, setBusy] = useState<'' | 'save' | 'test'>('');
  const [error, setError] = useState('');
  const [result, setResult] = useState<ProxyTestResult>();
  const now = saved(device);
  const kept = !!now?.has_password && now.url === d.url.trim();
  const others = list.filter((x) => x.info.device_id !== device);
  const change = (next: ProxyDraft) => {
    setD(next);
    setError('');
    setResult(undefined);
  };
  const test = (proxy: ProxySetting): Promise<Answer<ProxyTestResult>> => {
    const p = provider?.provider;
    return ask<ProxyTestResult>(
      p
        ? routes.testProvider(device, {
            provider_id: p.id,
            kind: p.kind,
            base_url: p.base_url,
            ...(p.key_header ? { key_header: p.key_header } : {}),
            model: p.models[0]?.id ?? '',
            proxy,
          })
        : routes.testProxy(device, { source, proxy }),
    );
  };
  const go = async (what: 'save' | 'test') => {
    const bad = proxyProblem(d);
    setError(bad);
    setResult(undefined);
    if (bad) return;
    setBusy(what);
    if (what === 'test') {
      const r = await test(proxySetting(d));
      setResult(r.ok ? r.data : { ok: false, message: r.error });
    } else {
      const err = await props.onSave(
        [device, ...also],
        source,
        proxySetting(d),
      );
      setError(err);
      if (!err) {
        toast('已保存');
        goBack();
      }
    }
    setBusy('');
  };
  return (
    <>
      {list.length > 1 && (
        <Pick
          label="设备"
          value={device}
          disabled={!!busy}
          options={list.map((x) => ({
            value: x.info.device_id,
            label: x.info.name,
          }))}
          onPick={(id) => {
            setDevice(id);
            setAlso([]);
            change(proxyDraft(saved(id)));
          }}
        />
      )}
      <Group title="怎么连接" note={provider ? undefined : agentProxyNote}>
        {proxyModes.map(([mode, label]) => (
          <Choice
            key={mode}
            label={label}
            sub={proxyHint[mode]}
            on={d.mode === mode}
            onPress={() => {
              if (!busy) change({ ...d, mode });
            }}
          />
        ))}
        {d.mode === 'custom' && (
          <Field
            label="代理地址"
            mono
            value={d.url}
            editable={!busy}
            placeholder={proxyExample}
            help={
              kept
                ? '密码已保存，地址不变就不用再填。'
                : '支持 http、https、socks5。要密码就写成 http://用户名:密码@地址:端口，密码只存在用它的设备上。'
            }
            onChangeText={(url) => change({ ...d, url })}
          />
        )}
      </Group>
      {others.length > 0 && (
        <Group
          title="同时用到"
          note={
            also.length && kept
              ? '已保存的密码不会带到其他设备，要带过去请重新填写完整地址。'
              : undefined
          }
        >
          {others.map((x) => {
            const id = x.info.device_id;
            return (
              <SheetSwitch
                key={id}
                label={x.info.name}
                on={also.includes(id)}
                disabled={!!busy}
                onChange={(on) =>
                  setAlso((a) => (on ? [...a, id] : a.filter((y) => y !== id)))
                }
              />
            );
          })}
        </Group>
      )}
      <Problem>{error}</Problem>
      {result && (
        <Text
          accessibilityRole="alert"
          style={[
            styles.result,
            { color: result.ok ? c.textDone : c.textError },
          ]}
        >
          {result.ok
            ? `能连上，${((result.latency_ms ?? 0) / 1000).toFixed(1)} 秒`
            : result.message}
        </Text>
      )}
      <View style={styles.acts}>
        <Button
          label="保存"
          primary
          busy={busy === 'save'}
          disabled={!!busy}
          onPress={() => void go('save')}
        />
        <Button
          label="测试"
          busy={busy === 'test'}
          disabled={!!busy}
          onPress={() => void go('test')}
        />
      </View>
    </>
  );
}

const styles = StyleSheet.create({
  result: { fontSize: 14, lineHeight: 20, paddingTop: space.md },
  acts: { gap: space.sm, paddingTop: space.lg },
});
