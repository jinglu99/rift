import {
  AGENT_ENV_KINDS,
  countScriptLines,
  formatElapsed,
} from '@shared/agentenv';
import { routes } from '@shared/routes';
import type {
  AgentKind,
  AgentStartupEnv,
  DeviceAgentEnv,
  TestAgentEnvRequest,
  TestAgentEnvResponse,
} from '@shared/types';
import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Entry, Field, Note, Problem } from '@/components/setting-page';
import { Segments, SheetSwitch } from '@/components/sheet';
import { useAsk, useRead } from '@/rift/use-ask';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// What a startup script did: names of variables only, never their values, which may be keys.
function EnvResult({ result: r }: { result: TestAgentEnvResponse }) {
  const c = usePalette();
  const names = [
    ...(r.added ?? []).map((k) => `+ ${k}`),
    ...(r.changed ?? []).map((k) => `~ ${k}`),
    ...(r.removed ?? []).map((k) => `- ${k}`),
  ];
  return (
    <View
      accessibilityLabel="测试结果"
      style={[styles.result, { borderColor: c.separator }]}
    >
      <Text
        style={[styles.verdict, { color: r.ok ? c.textDone : c.textError }]}
      >
        {[
          r.ok
            ? '通过'
            : r.timed_out
              ? '超时'
              : r.exit_code >= 0
                ? `失败，退出码 ${r.exit_code}`
                : '未能启动',
          formatElapsed(r.elapsed_ms),
        ]
          .filter(Boolean)
          .join('，')}
      </Text>
      {r.ok && (
        <Text style={[styles.names, { color: c.textSecondary }]}>
          {names.length
            ? names.join('\n')
            : '环境变量和 Rift 默认的一样，没有变化。'}
        </Text>
      )}
      {r.warnings?.map((w) => (
        <Text key={w} style={[styles.p, { color: c.textAttention }]}>
          {w}
        </Text>
      ))}
      {!r.ok && !!(r.stderr || r.error) && (
        <Text selectable style={[styles.names, { color: c.textSecondary }]}>
          {r.stderr || r.error}
        </Text>
      )}
      <Text style={[styles.p, { color: c.textTertiary }]}>
        {r.ok
          ? '只显示变量名，不显示值。'
          : '只有你在这里测试时能看到输出，任务启动失败时只提示退出码或超时。'}
      </Text>
    </View>
  );
}

// EnvTest runs a script on the device as an agent would get it, without saving it.
export function EnvTest(props: {
  device: string;
  label: string;
  req: TestAgentEnvRequest;
}) {
  const ask = useAsk();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [got, setGot] = useState<{ of: string; r: TestAgentEnvResponse }>();
  // An answer is for the script it was asked with.
  const of = JSON.stringify(props.req);
  const test = async () => {
    setBusy(true);
    setError('');
    const r = await ask<TestAgentEnvResponse>(
      routes.testAgentEnv(props.device, props.req),
    );
    setBusy(false);
    if (r.ok) setGot({ of, r: r.data });
    else setError(r.error);
  };
  return (
    <>
      <Button
        label={props.label}
        busy={busy}
        onPress={() => void test()}
        style={styles.test}
      />
      <Problem>{error}</Problem>
      {got?.of === of && <EnvResult result={got.r} />}
    </>
  );
}

type Envs = Partial<Record<AgentKind, AgentStartupEnv>>;

// ProjectEnv is what runs before each agent starts in a project, on top of what the device has for all of them.
export function ProjectEnv(props: {
  device: string;
  deviceName: string;
  path: string;
  value: Envs;
  onChange(next: Envs): void;
}) {
  const c = usePalette();
  const { device, deviceName, path, value, onChange } = props;
  const [agent, setAgent] = useState<AgentKind>('claude-code');
  const [open, setOpen] = useState(false);
  const all = useRead<DeviceAgentEnv>(routes.deviceAgentEnv(device));
  const now = value[agent] ?? {};
  const script = now.script ?? '';
  const inherit = !now.no_inherit;
  const base = all.data?.agents?.[agent] ?? '';
  const lines = countScriptLines(base);
  const name = AGENT_ENV_KINDS.find((a) => a.kind === agent)!.label;
  const put = (next: AgentStartupEnv) => {
    const copy = { ...value };
    if (!next.script?.trim() && !next.no_inherit) delete copy[agent];
    else copy[agent] = next;
    onChange(copy);
  };
  return (
    <>
      <Segments<AgentKind>
        label="选择 Agent"
        options={AGENT_ENV_KINDS.map((a) => [a.kind, a.label] as const)}
        value={agent}
        onPick={setAgent}
      />
      <SheetSwitch
        label="先用设备默认的"
        note={
          lines
            ? `${deviceName} 给 ${name} 设了 ${lines} 行`
            : `${deviceName} 还没给 ${name} 设过`
        }
        on={inherit}
        onChange={(on) => put({ script, no_inherit: !on })}
      />
      {inherit && lines > 0 && (
        <>
          <Entry
            label={open ? '收起设备默认的内容' : '看设备默认的内容'}
            end={null}
            onPress={() => setOpen(!open)}
          />
          {open && (
            <Text
              selectable
              style={[
                styles.code,
                { color: c.textSecondary, backgroundColor: c.code },
              ]}
            >
              {base}
            </Text>
          )}
        </>
      )}
      <Field
        label={`${name} 在这个项目里的启动环境`}
        mono
        multiline
        value={script}
        placeholder={
          inherit ? '留空表示只用设备默认的' : 'export HTTPS_PROXY=http://…'
        }
        help={
          inherit
            ? '在设备默认的之后运行，可以加变量、改代理，或用 unset 去掉。'
            : '不用设备默认的；留空表示什么都不运行。'
        }
        onChangeText={(t) => put({ script: t, no_inherit: !inherit })}
      />
      <EnvTest
        device={device}
        label="测试"
        req={{
          agent,
          scope: 'project',
          project_path: path,
          script,
          no_inherit: !inherit,
        }}
      />
      <Note>每次启动 Agent 前运行。只取它导出的环境变量，内容不进日志。</Note>
    </>
  );
}

const styles = StyleSheet.create({
  test: { marginTop: space.md },
  result: {
    gap: space.sm,
    marginTop: space.md,
    padding: space.md,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
  },
  verdict: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  names: { fontFamily: 'monospace', fontSize: 13, lineHeight: 20 },
  p: { fontSize: 13, lineHeight: 18 },
  code: {
    fontFamily: 'monospace',
    fontSize: 13,
    lineHeight: 20,
    padding: space.md,
    borderRadius: radius.control,
    overflow: 'hidden',
  },
});
