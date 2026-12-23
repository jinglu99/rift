import { agentAction, watchAgent } from '@shared/agentinstall';
import { agentLabel, agentStatus } from '@shared/devices';
import { routes } from '@shared/routes';
import type { AgentInfo, AgentInstallState, Info } from '@shared/types';
import { useEffect, useRef, useState } from 'react';
import { Modal, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { IconButton } from '@/components/icon-button';
import { Entry, Note, Problem } from '@/components/setting-page';
import { Sheet } from '@/components/sheet';
import { forgetTerminal, Terminal } from '@/components/terminal-view';
import { TextButton } from '@/components/text-button';
import { useAsk, useRead } from '@/rift/use-ask';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// AgentSetup is an agent on a device: how it is, and for the owner the way to install it and sign it in there
// (decision 0099).
export function AgentSetup(props: {
  device: string;
  a: AgentInfo;
  mine: boolean;
  // What the user asked for elsewhere: done on arrival.
  start?: 'install' | 'login';
}) {
  const c = usePalette();
  const { device, mine, start } = props;
  const ask = useAsk();
  // The device's own answer, read while the list's copy is known to lag behind.
  const [fresh, setFresh] = useState<{ of: AgentInfo; a: AgentInfo }>();
  const same = (x: AgentInfo, y: AgentInfo) =>
    x.installed === y.installed && x.logged_in === y.logged_in;
  const a = fresh && same(fresh.of, props.a) ? fresh.a : props.a;
  const [login, setLogin] = useState(start === 'login');
  const [output, setOutput] = useState(false);
  const [error, setError] = useState('');
  const [polling, setPolling] = useState(false);
  const install = useRead<AgentInstallState>(
    mine ? routes.installState(device, a.kind) : null,
    polling ? 1000 : undefined,
  );
  const st = install.data;
  if ((st?.status === 'running') !== polling)
    setPolling(st?.status === 'running');

  const watch = mine && watchAgent(device, a, st, login);
  const latest = useRef(props.a);
  latest.current = props.a;
  useEffect(() => {
    if (!watch) return;
    let live = true;
    const timer = setInterval(async () => {
      const r = await ask<Info>(routes.deviceInfo(device));
      const got = r.ok && r.data.agents?.find((x) => x.kind === a.kind);
      if (live && got) setFresh({ of: latest.current, a: got });
    }, 2000);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [ask, device, a.kind, watch]);

  const run = async () => {
    setError('');
    const r = await ask<AgentInstallState>(routes.installAgent(device, a.kind));
    if (r.ok) install.set(r.data);
    else setError(r.error);
  };
  const arrived = useRef(false);
  useEffect(() => {
    if (arrived.current) return;
    arrived.current = true;
    if (mine && start === 'install' && !a.installed) void run();
  });

  const status = agentStatus(a);
  const act = agentAction(a, st, mine);
  const name = agentLabel(a);
  const said = 'output' in act ? act.output : '';
  const path = routes.agentLogin(device, a.kind);
  const close = () => {
    setLogin(false);
    forgetTerminal(path);
  };
  return (
    <>
      <Entry
        label={name}
        note={
          act.type === 'installing'
            ? act.text
            : [status.text, a.version].filter(Boolean).join('，')
        }
        warn={status.warn && act.type !== 'installing'}
        disabled={act.type === 'none' || act.type === 'installing'}
        end={
          act.type === 'install' ? (
            <TextButton label="安装" onPress={() => void run()} />
          ) : act.type === 'login' ? (
            <TextButton label="登录" onPress={() => setLogin(true)} />
          ) : act.type === 'failed' ? (
            <TextButton label="重试" onPress={() => void run()} />
          ) : null
        }
        onPress={() => (act.type === 'login' ? setLogin(true) : void run())}
      />
      {act.type === 'failed' && (
        <>
          <Problem>{act.error || '没能装上'}</Problem>
          {!!act.manual && (
            <>
              <Note>也可以在那台设备的终端里自己运行：</Note>
              <Text
                selectable
                style={[
                  styles.code,
                  { color: c.text, backgroundColor: c.code },
                ]}
              >
                {act.manual}
              </Text>
            </>
          )}
        </>
      )}
      {!!said && <Entry label="看安装输出" onPress={() => setOutput(true)} />}
      <Problem>{error}</Problem>
      {output && (
        <Sheet
          label="安装输出"
          title={`${name} 的安装输出`}
          onClose={() => setOutput(false)}
        >
          <Text
            selectable
            style={[styles.code, { color: c.text, backgroundColor: c.code }]}
          >
            {said || '没有输出'}
          </Text>
        </Sheet>
      )}
      {login && act.type !== 'none' && (
        <Modal animationType="slide" onRequestClose={close}>
          <SafeAreaView style={[styles.page, { backgroundColor: c.bg }]}>
            <View style={styles.head}>
              <IconButton icon="close" label="关闭" onPress={close} />
              <View style={styles.words}>
                <Text
                  accessibilityRole="header"
                  style={[styles.title, { color: c.text }]}
                >
                  登录 {name}
                </Text>
                <Text style={[styles.under, { color: c.textTertiary }]}>
                  点下面的“打开链接”完成授权，再把授权码粘贴进来按回车
                </Text>
              </View>
            </View>
            <Terminal path={path} />
          </SafeAreaView>
        </Modal>
      )}
    </>
  );
}

const styles = StyleSheet.create({
  code: {
    fontFamily: 'monospace',
    fontSize: 13,
    lineHeight: 20,
    padding: space.md,
    marginTop: space.sm,
    borderRadius: radius.control,
    overflow: 'hidden',
  },
  page: { flex: 1 },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 60,
    paddingHorizontal: space.sm,
  },
  words: { flex: 1, minWidth: 0, marginLeft: space.xs },
  title: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  under: { fontSize: 13, lineHeight: 18 },
});
