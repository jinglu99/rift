import {
  canShare,
  devicesOfflineNote,
  formOf,
  perDevice,
  probesHere,
  providerKindTag,
  providerRequest,
  type SharingChoice,
  sharingChoices,
  sharingLabel,
  sharingNote,
  sharingShown,
  testSummary,
} from '@shared/providers';
import { ownMachines } from '@shared/devices';
import { sendingDevices } from '@shared/netproxy';
import { routes } from '@shared/routes';
import { type AgentSetupAt, categoryDesc } from '@shared/settingsnav';
import type {
  DeviceSettings,
  ProviderTestResult,
  ProviderView,
} from '@shared/types';
import { router } from 'expo-router';
import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import {
  Entry,
  Group,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { AgentAccounts } from '@/components/settings/agent-accounts';
import { ProxyEntry } from '@/components/settings/proxy-entry';
import { settingsHref } from '@/components/settings/at';
import { Pick } from '@/components/settings/pick';
import { RoutePick } from '@/components/settings/route-pick';
import { useProviderView } from '@/components/settings/use-provider-view';
import { TextButton } from '@/components/text-button';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useProxies } from '@/rift/use-proxies';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function useDeviceNamer() {
  const { devices, deviceName } = useTaskStore();
  return (id: string) =>
    devices?.some((d) => d.info.device_id === id)
      ? deviceName(id)
      : '另一台设备';
}

// ProvidersPage is where models come from: the agents' own accounts on each device, then the providers the user added.
export function ProvidersPage(props: {
  // An agent the user came to install or sign in.
  setup?: AgentSetupAt;
}) {
  const all = useProviderView();
  const { devices } = useTaskStore();
  const { settings } = useProxies(
    ownMachines(devices ?? [])
      .filter((d) => d.online)
      .map((d) => d.info.device_id),
  );
  return (
    <SettingPage title="模型供应商">
      <Note>{categoryDesc('providers', 'phone')}</Note>
      <AgentAccounts setup={props.setup} settings={settings} />
      <Note>
        手机上可以查看、修改和测试，添加供应商和填写密钥请在电脑上操作。
      </Note>
      {all.offline && <Note>{devicesOfflineNote}</Note>}
      {!all.synced && <Note>暂时连不上服务端，显示的是上次同步的内容。</Note>}
      <Problem>{all.error}</Problem>
      {!all.list && !all.error && <Note>正在读取…</Note>}
      {all.list?.length === 0 && <Note>还没有添加模型供应商。</Note>}
      {all.list?.map((v) => (
        <Card
          key={v.provider.id}
          v={v}
          through={all.through}
          settings={settings}
          onChanged={all.replace}
        />
      ))}
    </SettingPage>
  );
}

// Card is one provider: what it is, a test of its first model, and how each device uses it.
function Card(props: {
  v: ProviderView;
  // The device that is asked; '' when none is online.
  through: string;
  settings: Record<string, DeviceSettings | undefined>;
  onChanged(v: ProviderView): void;
}) {
  const { devices } = useTaskStore();
  const c = usePalette();
  const { v, through } = props;
  const { provider: p } = v;
  const ask = useAsk();
  const name = useDeviceNamer();
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<ProviderTestResult>();
  const here = probesHere(v);
  const model = p.models[0]?.id ?? '';
  const test = async () => {
    setBusy(true);
    const r = await ask<ProviderTestResult>(
      routes.testProvider(through, {
        provider_id: p.id,
        kind: p.kind,
        base_url: p.base_url,
        ...(p.key_header ? { key_header: p.key_header } : {}),
        model,
      }),
    );
    setBusy(false);
    setResult(r.ok ? r.data : { ok: false, message: r.error });
  };
  const [sharing, setSharing] = useState(false);
  const [error, setError] = useState('');
  const share = async (c: SharingChoice) => {
    if (c === sharingShown(p.sharing)) return;
    setSharing(true);
    const r = await ask<ProviderView>(
      routes.updateProvider(through, p.id, {
        ...providerRequest(formOf(v), p.revision),
        sharing: c,
      }),
    );
    setSharing(false);
    setError(r.ok ? '' : r.error);
    if (r.ok) props.onChanged(r.data);
  };
  return (
    <Group title={p.name}>
      <Entry
        label={providerKindTag[p.kind]}
        icon={p.kind === 'local_model' ? 'cpu' : 'cloud'}
        note={`${p.base_url}\n${p.models.length} 个模型：${p.models.map((m) => m.id).join('、')}`}
        disabled={!through}
        end={
          <View style={styles.acts}>
            <TextButton
              label={busy ? '测试中…' : '测试'}
              quiet
              disabled={!through || !here || busy || !model}
              onPress={() => void test()}
            />
          </View>
        }
        onPress={() =>
          router.push(settingsHref({ cat: 'providers', provider: p.id }))
        }
      />
      {!!through && !here && (
        <Note>{`要在 ${name(p.home_device_id)} 上才能测试。`}</Note>
      )}
      {result && (
        <Text
          accessibilityRole="alert"
          style={[
            styles.result,
            { color: result.ok ? c.textDone : c.textError },
          ]}
        >
          {testSummary(model, result)}
        </Text>
      )}
      <Entry
        label="编辑"
        disabled={!through}
        onPress={() =>
          router.push(settingsHref({ cat: 'providers', provider: p.id }))
        }
      />
      <Pick
        label="谁能用"
        note={sharingNote(p.sharing, p.kind, name(p.home_device_id))}
        value={sharingShown(p.sharing)}
        disabled={!through || sharing}
        options={sharingChoices
          .filter((s) => s !== 'shared' || canShare(p.kind, p.base_url))
          .map((s) => ({ value: s, label: sharingLabel[s] }))}
        onPick={(s) => void share(s)}
      />
      <Problem>{error}</Problem>
      {perDevice(p.sharing) &&
        v.devices.map((st) => (
          <RoutePick
            key={st.device_id}
            label={name(st.device_id)}
            through={through}
            v={v}
            st={st}
            name={name}
            disabled={!through}
            onChanged={props.onChanged}
          />
        ))}
      <ProxyEntry
        source={p.id}
        devices={sendingDevices(v, devices ?? [])}
        settings={props.settings}
      />
    </Group>
  );
}

const styles = StyleSheet.create({
  acts: { flexDirection: 'row' },
  result: { fontSize: 14, lineHeight: 20, paddingVertical: space.sm },
});
