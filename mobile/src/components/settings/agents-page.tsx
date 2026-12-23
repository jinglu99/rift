import { AGENT_ENV_KINDS, projectsOverriding } from '@shared/agentenv';
import {
  effortLabel,
  efforts,
  isHidden,
  prefsForm,
  prefsGroups,
  takesEffort,
  withHidden,
} from '@shared/agentpick';
import { agentStatus, ownMachines } from '@shared/devices';
import { agentName } from '@shared/format';
import { routes } from '@shared/routes';
import { categoryDesc } from '@shared/settingsnav';
import type {
  AgentKind,
  AgentPrefs,
  Device,
  DeviceAgentEnv,
  Project,
  SaveAgentPrefsRequest,
} from '@shared/types';
import { type Href, router } from 'expo-router';
import { useState } from 'react';

import { Button } from '@/components/button';
import {
  Entry,
  Field,
  Group,
  Heading,
  Note,
  Problem,
  SettingPage,
} from '@/components/setting-page';
import { EnvTest } from '@/components/settings/agent-env';
import { projectHref } from '@/components/settings/at';
import { Extensions } from '@/components/settings/extensions';
import { Pick } from '@/components/settings/pick';
import { Segments, SheetSwitch } from '@/components/sheet';
import { toast } from '@/components/toast';
import { deviceHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk, useRead } from '@/rift/use-ask';
import { usePrefs } from '@/rift/use-prefs';
import { useProviders } from '@/rift/use-providers';

// AgentsPage is what each agent is set to: its models for the whole account, the rest on one device (decision 0123).
export function AgentsPage(props: { agent?: AgentKind; device?: string }) {
  const { devices } = useTaskStore();
  const prefs = usePrefs();
  const [agent, setAgent] = useState<AgentKind>(props.agent ?? 'claude-code');
  const [picked, setPicked] = useState(props.device);
  const list = ownMachines(devices ?? []).filter((d) => !d.local);
  const chosen =
    list.find((d) => d.info.device_id === picked) ??
    list.find((d) => d.online) ??
    list.at(0);
  const id = chosen?.info.device_id ?? '';
  const providers = useProviders(chosen?.online ? id : '');
  const a = chosen?.info.agents?.find((x) => x.kind === agent);
  const status = a ? agentStatus(a) : { text: '没有检查到', warn: true };
  const saved = prefs.prefs.find((p) => p.agent === agent);
  return (
    <SettingPage title="Agent 配置">
      <Note>{categoryDesc('agents', 'phone')}</Note>
      <Segments<AgentKind>
        label="Agent"
        options={AGENT_ENV_KINDS.map((k) => [k.kind, k.label] as const)}
        value={agent}
        onPick={setAgent}
      />
      {devices === null ? (
        <Note>正在读取设备…</Note>
      ) : !chosen ? (
        <Note>你还没有可以设置的设备。</Note>
      ) : (
        <>
          <Pick
            label="设备"
            icon={chosen.kind === 'server' ? 'server' : 'laptop'}
            value={id}
            options={list.map((d) => ({
              value: d.info.device_id,
              label: d.info.name,
              sub: d.online ? undefined : '不在线',
            }))}
            onPick={setPicked}
          />
          {chosen.online && (
            <Entry
              label={`${agentName[agent]} 在这台设备上`}
              value={[status.text, a?.version].filter(Boolean).join('，')}
              warn={status.warn}
              onPress={() => {
                const need =
                  a && !a.installed
                    ? 'install'
                    : a && !a.logged_in
                      ? 'login'
                      : undefined;
                router.push(
                  (need
                    ? {
                        pathname: '/devices/[id]',
                        params: { id, setup: agent, need },
                      }
                    : deviceHref(id)) as Href,
                );
              }}
            />
          )}
        </>
      )}
      <Models
        // What was changed elsewhere meanwhile starts it over.
        key={`${agent} ${saved?.revision ?? 0}`}
        agent={agent}
        saved={saved}
        locked={!!prefs.error || prefs.loading}
        error={prefs.error}
        device={chosen}
        providers={providers.view}
        onSave={(req) => prefs.save(agent, req)}
      />
      {chosen &&
        (chosen.online ? (
          <>
            <StartupEnv key={`env ${id} ${agent}`} device={id} agent={agent} />
            <Extensions
              key={`ext ${id} ${agent}`}
              device={id}
              deviceName={chosen.info.name}
              agent={agent}
            />
          </>
        ) : (
          <Note>
            {`${chosen.info.name} 不在线，上线后才能修改它的启动环境、技能和 MCP。`}
          </Note>
        ))}
    </SettingPage>
  );
}

function Models(props: {
  agent: AgentKind;
  saved?: AgentPrefs;
  locked: boolean;
  error: string;
  // The one whose sign-in the models are read from.
  device?: Device;
  providers: Parameters<typeof prefsGroups>[2];
  onSave(req: SaveAgentPrefsRequest): Promise<string | null>;
}) {
  const { agent, locked } = props;
  const [f, setF] = useState(() => prefsForm(props.saved, agent));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [open, setOpen] = useState(false);
  const groups = prefsGroups(
    agent,
    props.device?.info ?? null,
    props.providers,
  );
  const value = `${f.default_provider_id}\n${f.default_model}`;
  const gone =
    f.default_provider_id &&
    !groups.some((g) => g.provider_id === f.default_provider_id);
  const save = async () => {
    setBusy(true);
    const err = await props.onSave(f);
    setBusy(false);
    setError(err ?? '');
    if (!err) toast('已保存');
  };
  return (
    <Group title="模型" note="跟着账号走，你所有的设备都一样。">
      <Problem>{props.error}</Problem>
      <Pick
        label="默认模型"
        note="新建任务没选过模型时用它"
        value={value}
        shown={`${f.default_model}${gone ? '（供应商已删除）' : ''}`}
        disabled={locked}
        options={[
          { value: '\n', label: 'Agent 自己的默认模型' },
          ...groups.flatMap((g) => [
            { heading: g.title },
            ...g.models.map((m) => ({
              value: `${g.provider_id}\n${m.id}`,
              label: m.label,
            })),
          ]),
        ]}
        onPick={(v) => {
          const [provider, model] = v.split('\n');
          setF({
            ...f,
            default_provider_id: provider,
            default_model: model,
          });
        }}
      />
      {takesEffort(agent) && (
        <Pick
          label="默认推理强度"
          value={f.default_effort || 'none'}
          disabled={locked}
          options={efforts.map((e) => ({
            value: e || 'none',
            label: effortLabel[e],
          }))}
          onPick={(e) =>
            setF({
              ...f,
              default_effort: (e === 'none'
                ? ''
                : e) as typeof f.default_effort,
            })
          }
        />
      )}
      <Entry
        label={open ? '收起模型列表' : '菜单里显示哪些模型'}
        value={
          f.hidden_models.length
            ? `藏了 ${f.hidden_models.length} 个`
            : undefined
        }
        end={null}
        onPress={() => setOpen(!open)}
      />
      {open &&
        groups.map((g) => (
          <Group key={g.provider_id} title={g.title}>
            {!g.models.length && <Note>这台设备没有列出模型</Note>}
            {g.models.map((m) => {
              const ref = { provider_id: g.provider_id, model: m.id };
              return (
                <SheetSwitch
                  key={m.id}
                  label={m.label}
                  on={!isHidden(f.hidden_models, ref)}
                  disabled={locked}
                  onChange={(on) =>
                    setF({
                      ...f,
                      hidden_models: withHidden(f.hidden_models, ref, !on),
                    })
                  }
                />
              );
            })}
          </Group>
        ))}
      <Problem>{error}</Problem>
      <Button
        label="保存模型设置"
        primary
        busy={busy}
        disabled={locked}
        onPress={() => void save()}
        style={{ marginTop: 14 }}
      />
    </Group>
  );
}

// StartupEnv is what runs on a device before an agent starts there.
function StartupEnv(props: { device: string; agent: AgentKind }) {
  const { device, agent } = props;
  const ask = useAsk();
  const env = useRead<DeviceAgentEnv>(routes.deviceAgentEnv(device));
  const projects = useRead<Project[]>(routes.projects(device));
  const [typed, setTyped] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const script = typed ?? env.data?.agents?.[agent] ?? '';
  const own = projectsOverriding(projects.data ?? [], agent);
  const save = async () => {
    setBusy(true);
    setError('');
    // All agents' scripts are saved together, so the others are taken as they are now.
    const now = await ask<DeviceAgentEnv>(routes.deviceAgentEnv(device));
    if (now.ok) {
      const agents = { ...now.data.agents };
      if (script.trim()) agents[agent] = script;
      else delete agents[agent];
      const r = await ask<DeviceAgentEnv>(
        routes.setDeviceAgentEnv(device, { agents }),
      );
      if (r.ok) {
        env.set(r.data);
        setTyped(undefined);
        toast('已保存');
      } else setError(r.error);
    } else setError(now.error);
    setBusy(false);
  };
  return (
    <Group title="启动环境">
      <Note>
        {`只在这台设备上生效。每次启动 ${agentName[agent]} 前先运行这段脚本，比如设置网络代理。被分享的人在这台设备上跑任务也会用它，但看不到内容。`}
      </Note>
      <Field
        label="脚本"
        mono
        multiline
        value={script}
        editable={!!env.data && !busy}
        placeholder="export HTTPS_PROXY=http://127.0.0.1:7890"
        help="只取导出的环境变量，内容不进日志。项目默认用这一段。"
        onChangeText={setTyped}
      />
      <Problem>{error || env.error}</Problem>
      <Button
        label="保存启动环境"
        primary
        busy={busy}
        disabled={!env.data || typed === undefined}
        onPress={() => void save()}
        style={{ marginTop: 14 }}
      />
      {!!env.data && (
        <EnvTest
          device={device}
          label="测试"
          req={{ agent, scope: 'device', script }}
        />
      )}
      {own.length > 0 && (
        <>
          <Heading>{`${own.length} 个项目单独设置了启动环境`}</Heading>
          {own.map((p) => (
            <Entry
              key={p.path}
              label={p.name}
              note={p.path}
              mono
              onPress={() => router.push(projectHref(device, p.path))}
            />
          ))}
        </>
      )}
    </Group>
  );
}
