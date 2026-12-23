import {
  copyWarning,
  extensionDetail,
  forAgent,
  hostSwitchDetail,
  hostSwitchTitleFor,
  importLabel,
  libraryGroups,
  onFor,
  otherOn,
  scanGroups,
  selectable,
  toggle,
  withAgent,
} from '@shared/extensions';
import { ownMachines } from '@shared/devices';
import { type Route, routes } from '@shared/routes';
import type {
  AgentKind,
  DeviceSettings,
  Extension,
  FoundExtension,
} from '@shared/types';
import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import {
  Entry,
  Group,
  Heading,
  Note,
  Problem,
} from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { Pick } from '@/components/settings/pick';
import {
  Choice,
  Sheet,
  SheetHeading,
  SheetItem,
  SheetSwitch,
} from '@/components/sheet';
import { useTaskStore } from '@/rift/tasks';
import { useAsk, useRead } from '@/rift/use-ask';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Items = { items?: Extension[] };

const mcpText = (m?: { type?: string; command?: string; url?: string }) =>
  [m?.type, m?.command || m?.url].filter(Boolean).join('，');

// Extensions is one agent's view of the skills and MCP servers a device has in Rift (decision 0123).
export function Extensions(props: {
  device: string;
  deviceName: string;
  agent: AgentKind;
}) {
  const { device, deviceName, agent } = props;
  const ask = useAsk();
  const all = useRead<Items>(routes.extensions(device));
  const settings = useRead<DeviceSettings>(routes.deviceSettings(device));
  const [open, setOpen] = useState<'scan' | 'from' | null>(null);
  const [picked, setPicked] = useState<Extension | null>(null);
  const [removing, setRemoving] = useState<Extension | null>(null);
  const [error, setError] = useState('');
  const items = all.data?.items ?? [];
  const host = settings.data?.host_extensions_agents?.[agent] === true;
  const setHost = async (on: boolean) => {
    const r = await ask<DeviceSettings>(
      routes.setDeviceSettings(device, {
        host_extensions_agents: { [agent]: on },
      }),
    );
    setError(r.ok ? '' : r.error);
    if (r.ok) settings.set(r.data);
  };
  const enable = async (e: Extension, on: boolean) => {
    const r = await ask<Extension>(
      routes.setExtensionEnabled(device, e.id, withAgent(e, agent, on)),
    );
    setError(r.ok ? '' : r.error);
    if (r.ok)
      all.set({ items: items.map((x) => (x.id === e.id ? r.data : x)) });
  };
  const added = (more: Extension[]) => {
    all.set({ items: [...items, ...more] });
    setOpen(null);
  };
  return (
    <Group title="技能和 MCP">
      <Note>
        这台设备上的库，Claude Code 和 Antigravity 共用；开关只管现在选的
        Agent。
      </Note>
      <SheetSwitch
        label={hostSwitchTitleFor(agent)}
        note={hostSwitchDetail(host)}
        on={host}
        disabled={!settings.data}
        onChange={(on) => void setHost(on)}
      />
      {all.loading && <Note>正在读取…</Note>}
      {all.data && !items.length && (
        <Note>
          还没有导入技能或 MCP，点“扫描这台设备”把 Agent 装的导入进来。
        </Note>
      )}
      {libraryGroups(forAgent(items, agent)).map((g) => (
        <View key={g.key} accessibilityLabel={g.title}>
          <Heading>{g.title}</Heading>
          {g.items.map((e) => {
            const bad = e.status !== 'ok';
            const on = onFor(e, agent);
            return (
              <Entry
                key={e.id}
                label={e.name}
                note={[extensionDetail(e), !bad && otherOn(e, agent)]
                  .filter(Boolean)
                  .join('，')}
                warn={bad}
                value={bad ? undefined : on ? '已启用' : '没启用'}
                onPress={() => setPicked(e)}
              />
            );
          })}
        </View>
      ))}
      <Problem>{error || all.error || settings.error}</Problem>
      <Entry
        label="扫描这台设备"
        icon="search"
        note="把 Agent 自己装的导入成链接，原文件改了这里跟着变"
        onPress={() => setOpen('scan')}
      />
      <Entry
        label="从其他设备导入"
        icon="layers-down"
        note="复制一份过来，以后那边改了不会跟着变"
        onPress={() => setOpen('from')}
      />
      {picked && (
        <Sheet
          label={picked.name}
          title={picked.name}
          onClose={() => setPicked(null)}
        >
          <Note>{extensionDetail(picked)}</Note>
          {picked.status === 'ok' && (
            <SheetItem
              label={onFor(picked, agent) ? '停用' : '启用'}
              icon={onFor(picked, agent) ? 'close' : 'check'}
              onPress={() => {
                void enable(picked, !onFor(picked, agent));
                setPicked(null);
              }}
            />
          )}
          <SheetItem
            label="移除"
            icon="trash"
            danger
            note="只从 Rift 里去掉，不会删除原文件"
            onPress={() => {
              setRemoving(picked);
              setPicked(null);
            }}
          />
        </Sheet>
      )}
      {removing && (
        <Confirm
          title={`移除「${removing.name}」？`}
          body="两个 Agent 都不能再用它。只从 Rift 里去掉，不会删除原文件。"
          action="移除"
          onYes={async () => {
            const r = await ask(routes.removeExtension(device, removing.id));
            if (!r.ok) return r.error;
            all.set({ items: items.filter((x) => x.id !== removing.id) });
            return null;
          }}
          onClose={() => setRemoving(null)}
        />
      )}
      {open === 'scan' && (
        <Scan device={device} onDone={added} onClose={() => setOpen(null)} />
      )}
      {open === 'from' && (
        <FromDevice
          device={device}
          deviceName={deviceName}
          have={items}
          onDone={added}
          onClose={() => setOpen(null)}
        />
      )}
    </Group>
  );
}

type Row = {
  id: string;
  name: string;
  detail: string;
  // Why it cannot be picked; '' when it can.
  blocked: string;
  warning?: string;
};

function Import(props: {
  title: string;
  lead: string;
  head?: React.ReactNode;
  groups: { key: string; title: string; rows: Row[] }[];
  loading: boolean;
  empty: string;
  verb: string;
  error: string;
  take(ids: string[]): Route;
  onDone(added: Extension[]): void;
  onClose(): void;
}) {
  const c = usePalette();
  const ask = useAsk();
  const [picked, setPicked] = useState(new Set<string>());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  // Another device was chosen meanwhile.
  const known = new Set(props.groups.flatMap((g) => g.rows.map((r) => r.id)));
  const ids = [...picked].filter((id) => known.has(id));
  const go = async () => {
    setBusy(true);
    const r = await ask<Items>(props.take(ids));
    setBusy(false);
    if (r.ok) props.onDone(r.data.items ?? []);
    else setError(r.error);
  };
  return (
    <Sheet label={props.title} title={props.title} onClose={props.onClose}>
      <Note>{props.lead}</Note>
      {props.head}
      {props.loading && <Note>正在读取…</Note>}
      {!props.loading && !props.groups.length && <Note>{props.empty}</Note>}
      {props.groups.map((g) => (
        <View key={g.key}>
          <SheetHeading>{g.title}</SheetHeading>
          {g.rows.map((r) => (
            <View key={r.id}>
              <Choice
                label={r.name}
                sub={r.blocked || r.detail}
                on={picked.has(r.id)}
                disabled={!!r.blocked}
                onPress={() => setPicked((s) => toggle(s, r.id))}
              />
              {picked.has(r.id) && !!r.warning && (
                <Text style={[styles.warn, { color: c.textAttention }]}>
                  {r.warning}
                </Text>
              )}
            </View>
          ))}
        </View>
      ))}
      <Problem>{error || props.error}</Problem>
      <View style={styles.pair}>
        <Button label="取消" onPress={props.onClose} style={styles.half} />
        <Button
          label={importLabel(props.verb, ids.length)}
          primary
          busy={busy}
          disabled={!ids.length}
          onPress={() => void go()}
          style={styles.half}
        />
      </View>
    </Sheet>
  );
}

function Scan(props: {
  device: string;
  onDone(added: Extension[]): void;
  onClose(): void;
}) {
  const scan = useRead<{ found?: FoundExtension[] }>(
    routes.scanExtensions(props.device),
  );
  const detail = (f: FoundExtension) =>
    f.status !== 'ok'
      ? `无法读取：${f.status_text ?? ''}`
      : f.kind === 'mcp'
        ? mcpText(f.mcp)
        : (f.description ?? '');
  return (
    <Import
      title="导入 Agent 装的技能和 MCP"
      lead="导入的是链接，原文件改了 Rift 里跟着变。插件只导入其中的技能和 MCP。"
      groups={scanGroups(scan.data?.found ?? []).map((g) => ({
        key: g.key,
        title: g.title,
        rows: g.items.map((f) => ({
          id: f.id,
          name: f.name,
          detail: detail(f),
          blocked: f.imported ? '已导入' : selectable(f) ? '' : '读不到',
        })),
      }))}
      loading={scan.loading}
      empty="没有找到 Agent 装的技能或 MCP"
      verb="导入"
      error={scan.error}
      take={(ids) => routes.importExtensions(props.device, ids)}
      onDone={props.onDone}
      onClose={props.onClose}
    />
  );
}

function FromDevice(props: {
  device: string;
  deviceName: string;
  have: Extension[];
  onDone(added: Extension[]): void;
  onClose(): void;
}) {
  const { devices } = useTaskStore();
  const others = ownMachines(devices ?? []).filter(
    (d) => d.online && !d.local && d.info.device_id !== props.device,
  );
  const [chosen, setChosen] = useState('');
  const from = others.find((d) => d.info.device_id === chosen) ?? others.at(0);
  const id = from?.info.device_id ?? '';
  const all = useRead<Items>(id ? routes.extensions(id) : null);
  const taken = (e: Extension) =>
    props.have.some((h) => h.kind === e.kind && h.name === e.name);
  return (
    <Import
      key={id}
      title={`从其他设备导入到 ${props.deviceName}`}
      lead="复制一份到这台设备，原设备上以后改了不会跟着变。只列出它在 Rift 里的。"
      head={
        others.length > 0 && (
          <Pick
            label="从哪台设备"
            value={id}
            options={others.map((d) => ({
              value: d.info.device_id,
              label: d.info.name,
            }))}
            onPick={setChosen}
          />
        )
      }
      groups={libraryGroups(all.data?.items ?? []).map((g) => ({
        key: g.key,
        title: g.title,
        rows: g.items.map((e) => ({
          id: e.id,
          name: e.name,
          detail: e.kind === 'mcp' ? mcpText(e.mcp) : (e.description ?? ''),
          blocked: taken(e)
            ? '这台设备已有同名的'
            : e.status !== 'ok'
              ? '读不到'
              : '',
          warning: copyWarning(e.name, e.mcp, props.deviceName),
        })),
      }))}
      loading={all.loading}
      empty={
        others.length
          ? '这台设备的 Rift 里还没有技能或 MCP'
          : '没有其他在线的设备'
      }
      verb="复制"
      error={all.error}
      take={(ids) => routes.importExtensionsFromDevice(props.device, id, ids)}
      onDone={props.onDone}
      onClose={props.onClose}
    />
  );
}

const styles = StyleSheet.create({
  warn: { fontSize: 13, lineHeight: 19, paddingBottom: space.sm },
  pair: { flexDirection: 'row', gap: space.sm, paddingTop: space.md },
  half: { flex: 1 },
});
