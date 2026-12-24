import { TerminalClient, type TerminalEvent } from '@shared/terminal';
import { terminalStatus, type TerminalView } from '@shared/terminalview';
import { toBase64 } from '@shared/attachments';
import * as Clipboard from 'expo-clipboard';
import { useCallback, useEffect, useRef, useState } from 'react';
import {
  AppState,
  Keyboard,
  KeyboardAvoidingView,
  Linking,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { WebView, type WebViewMessageEvent } from 'react-native-webview';

import page from '../../assets/terminal/page.json';
import { Icon, type IconName } from '@/components/icon';
import { TextButton } from '@/components/text-button';
import { copy, toast } from '@/components/toast';
import { useMedia } from '@/markdown/context';
import { useRiftClient } from '@/rift/context';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Which shell each terminal last showed, so that one that was started over can be told from the same one.
const sessions = new Map<string, string>();

// forgetTerminal is for one the user ended on purpose: the next is new, not started over.
export const forgetTerminal = (path: string) => void sessions.delete(path);

type FromPage =
  | { type: 'loaded' }
  | { type: 'ready'; cols: number; rows: number }
  | { type: 'size'; cols: number; rows: number }
  | { type: 'input'; data: string }
  | { type: 'text'; selected: string; all: string }
  | { type: 'link'; url: string };

const ESC = '\u001b';
// What a phone's keyboard lacks.
const keys: [label: string, send: string, icon?: IconName][] = [
  ['Esc', ESC],
  ['Tab', '\t'],
  ['上', `${ESC}[A`, 'up'],
  ['下', `${ESC}[B`, 'down'],
  ['左', `${ESC}[D`, 'back'],
  ['右', `${ESC}[C`, 'chevron'],
  ['/', '/'],
  ['-', '-'],
  ['|', '|'],
  ['~', '~'],
];

// withCtrl is what a letter sends with Ctrl held down.
export function withCtrl(data: string): string {
  if (data.length !== 1) return data;
  const at = data.toUpperCase().charCodeAt(0);
  // @ A–Z [ \ ] ^ _ are the control characters 0–31.
  return at >= 64 && at <= 95 ? String.fromCharCode(at - 64) : data;
}

// Terminal draws what a shell on another device says. The page inside only draws and takes keys: it loads nothing, and
// the connection and its secret stay on this side (decision 0145).
export function Terminal({ path }: { path: string }) {
  const c = usePalette();
  const client = useRiftClient();
  // Absent for a login's terminal, which belongs to no task.
  const media = useMedia();
  const web = useRef<WebView<object>>(null);
  const link = useRef<TerminalClient | null>(null);
  const [view, setView] = useState<TerminalView>({
    state: 'connecting',
    text: '正在连接…',
  });
  const [size, setSize] = useState<{ cols: number; rows: number }>();
  const [ctrl, setCtrl] = useState(false);
  const held = useRef(ctrl);
  held.current = ctrl;
  const theme = {
    background: c.code,
    foreground: c.text,
    cursor: c.text,
    selectionBackground: c.separator,
  };
  const ask = useCallback(
    (what: string, arg?: unknown) =>
      web.current?.injectJavaScript(
        `window.rift.${what}(${arg === undefined ? '' : JSON.stringify(arg)});true;`,
      ),
    [],
  );

  // A frame's output goes over at once: crossing for each piece would be slow.
  const waiting = useRef<Uint8Array[]>([]);
  const draw = useCallback(
    (data: Uint8Array) => {
      waiting.current.push(data);
      if (waiting.current.length > 1) return;
      requestAnimationFrame(() => {
        const parts = waiting.current;
        waiting.current = [];
        const all = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
        let at = 0;
        for (const p of parts) {
          all.set(p, at);
          at += p.length;
        }
        ask('write', toBase64(all));
      });
    },
    [ask],
  );

  const first = useRef(size);
  first.current = size;
  const ready = !!size;
  const start = useCallback(() => {
    if (!client || !first.current) return;
    link.current?.detach();
    const { cols, rows } = first.current;
    const known = () => sessions.get(path) ?? '';
    const t = new TerminalClient(path, known(), cols, rows, {
      connect: (p) => client.connect(p),
      onEvent: (ev: TerminalEvent) => {
        if (ev.type === 'data') return draw(ev.data);
        const was = known();
        if (ev.type === 'hello') {
          if (was !== '' && was !== ev.session) ask('reset');
          sessions.set(path, ev.session);
        }
        if (ev.type === 'exit') sessions.delete(path);
        setView((v) => terminalStatus(v, ev, was));
      },
      setTimeout: (f, ms) => setTimeout(f, ms),
      clearTimeout: (id) => clearTimeout(id as ReturnType<typeof setTimeout>),
    });
    link.current = t;
    // One that begins anew is sent all there is.
    ask('reset');
    t.open();
  }, [client, path, ask, draw]);
  useEffect(() => {
    if (!ready) return;
    start();
    return () => {
      link.current?.detach();
      link.current = null;
    };
  }, [ready, start]);

  // Android drops the connections of an app that is put away without telling it.
  const ended = useRef(false);
  ended.current = view.state === 'ended' || view.state === 'error';
  useEffect(() => {
    if (!ready) return;
    const sub = AppState.addEventListener('change', (s) => {
      if (s === 'background') link.current?.detach();
      else if (s === 'active' && !ended.current) start();
    });
    return () => sub.remove();
  }, [ready, start]);

  const look = JSON.stringify({ theme, fontSize: 13 });
  useEffect(() => {
    ask('style', JSON.parse(look));
  }, [ask, look]);

  const send = (data: string) => {
    link.current?.write(held.current ? withCtrl(data) : data);
    setCtrl(false);
  };
  const hear = (e: WebViewMessageEvent) => {
    const m = JSON.parse(e.nativeEvent.data) as FromPage;
    if (m.type === 'loaded') ask('open', JSON.parse(look));
    else if (m.type === 'ready') setSize({ cols: m.cols, rows: m.rows });
    else if (m.type === 'size') link.current?.resize(m.cols, m.rows);
    else if (m.type === 'input') send(m.data);
    else if (m.type === 'text') void copy(m.selected || m.all);
    else if (m.type === 'link')
      if (m.url && media) media.openUrl(m.url);
      else if (m.url)
        void Linking.openURL(m.url).catch(() => toast('没能打开链接'));
      else toast('终端里没有链接');
  };
  const key = (
    label: string,
    onPress: () => void,
    icon?: IconName,
    on = false,
  ) => (
    <Pressable
      key={label}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ selected: on }}
      onPress={onPress}
      style={({ pressed }) => [
        styles.key,
        {
          backgroundColor: on ? c.cta : c.surface,
          opacity: pressed ? 0.6 : 1,
        },
      ]}
    >
      {icon ? (
        <Icon name={icon} size={18} color={c.text} />
      ) : (
        <Text style={[styles.keyText, { color: on ? c.ctaText : c.text }]}>
          {label}
        </Text>
      )}
    </Pressable>
  );
  return (
    // The keys above the keyboard are what it lacks.
    <KeyboardAvoidingView behavior="padding" style={styles.root}>
      {!!view.text && (
        <View style={styles.bar}>
          <Text
            accessibilityRole={view.state === 'error' ? 'alert' : 'summary'}
            style={[
              styles.says,
              {
                color: view.state === 'error' ? c.textError : c.textSecondary,
              },
            ]}
          >
            {view.text}
          </Text>
          {view.action && <TextButton label={view.action} onPress={start} />}
        </View>
      )}
      <WebView<object>
        ref={web}
        testID="terminal"
        accessibilityLabel="终端"
        source={{ html: page.html }}
        originWhitelist={['about:*']}
        // The page has nowhere to go.
        onShouldStartLoadWithRequest={(r) => r.url.startsWith('about:')}
        setSupportMultipleWindows={false}
        allowFileAccess={false}
        domStorageEnabled={false}
        incognito
        hideKeyboardAccessoryView
        keyboardDisplayRequiresUserAction={false}
        overScrollMode="never"
        onMessage={hear}
        style={{ backgroundColor: c.code }}
      />
      <ScrollView
        horizontal
        keyboardShouldPersistTaps="always"
        showsHorizontalScrollIndicator={false}
        style={[styles.keys, { backgroundColor: c.fill }]}
        contentContainerStyle={styles.keysIn}
      >
        {key('Ctrl', () => setCtrl(!ctrl), undefined, ctrl)}
        {keys.map(([label, data, icon]) => key(label, () => send(data), icon))}
        {key('粘贴', () => {
          void Clipboard.getStringAsync().then((t) => t && send(t));
        })}
        {key('复制', () => ask('copy'))}
        {key('打开链接', () => ask('link'))}
        {key('收起键盘', () => {
          ask('blur');
          Keyboard.dismiss();
        })}
      </ScrollView>
    </KeyboardAvoidingView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  bar: {
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 40,
    paddingLeft: 20,
    paddingRight: space.sm,
  },
  says: { flex: 1, fontSize: 14, lineHeight: 20 },
  keys: { flexGrow: 0 },
  keysIn: { gap: 6, padding: 6 },
  key: {
    minWidth: 44,
    height: 40,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: space.md,
    borderRadius: radius.small,
  },
  keyText: { fontSize: 15, lineHeight: 20, fontWeight: '600' },
});
