import {
  addable,
  addAgain,
  addFirst,
  byHand,
  type CloseAll,
  closeAllAsk,
  copyText,
  loadAdded,
  MAX_PORTS,
  movedText,
  openedNone,
  pageOf,
  portAddress,
  portGroups,
  PORTS_OFF,
  saveAdded,
  stateText,
} from '@shared/ports';
import { portError, untilText } from '@shared/portgrants';
import { routes } from '@shared/routes';
import { taskKey } from '@shared/state';
import type { Device, PortMap } from '@shared/types';
import { router } from 'expo-router';
import { useState } from 'react';
import { Linking, Pressable, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { Field, Note, Problem, SettingPage } from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { Choice, Sheet } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { copy, toast } from '@/components/toast';
import { open } from '@/layout/go';
import { usePanes } from '@/layout/panes';
import { local } from '@/rift/local';
import { mayConnect, viaServer } from '@/rift/pages';
import { deviceHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useOpened, usePortMaps } from '@/rift/use-ports';
import { colors, radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const HERE = '这台手机';
const keyOf = (m: PortMap) => `${m.device_id} ${m.port}`;

// PortsEntry leads to the ports from the list of devices, and says how many there are.
export function PortsEntry() {
  const c = usePalette();
  const { split, device } = usePanes();
  const { devices } = useTaskStore();
  const count = usePortMaps().data?.length ?? 0;
  const { opened } = useOpened(devices, 60_000);
  const shared = opened.reduce((n, o) => n + o.grants.length, 0);
  const here = split && device === 'ports';
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={[
        '端口转发',
        count > 0 && `${count} 个`,
        shared > 0 && `${shared} 个网页开放给了别人`,
      ]
        .filter(Boolean)
        .join('，')}
      accessibilityState={{ selected: here }}
      onPress={() => {
        if (!here) open('/devices/ports', split);
      }}
      style={({ pressed }) => [
        styles.entry,
        {
          backgroundColor: here ? c.selected : c.surface,
          boxShadow: here ? undefined : shadow.token,
        },
        pressed && { opacity: 0.7 },
      ]}
    >
      <Icon name="globe" size={20} color={c.text} />
      <Text numberOfLines={1} style={[styles.entryText, { color: c.text }]}>
        端口转发
      </Text>
      {shared > 0 && (
        <View style={styles.who}>
          <Icon name="users" size={16} color={c.textAttention} />
          <Text style={[styles.count, { color: c.textAttention }]}>
            {shared}
          </Text>
        </View>
      )}
      {count > 0 && (
        <Text style={[styles.count, { color: c.textSecondary }]}>{count}</Text>
      )}
      {!split && <Icon name="chevron" size={17} color={c.textTertiary} />}
    </Pressable>
  );
}

// PortsPage lists the ports of other devices open on this phone, and what the user's devices have opened to others. An
// iPad or iPhone opens none: there the server shows the pages (decision 0168).
export function PortsPage() {
  const c = usePalette();
  const ask = useAsk();
  // Drawn anew with every look at the ports; the time to the minute would be a minute off.
  const now = new Date();
  const { state, devices } = useTaskStore();
  const got = usePortMaps();
  const { opened, reload } = useOpened(devices);
  const [closed, setClosed] = useState<PortMap[]>([]);
  const [busy, setBusy] = useState('');
  const [failed, setFailed] = useState<Record<string, string>>({});
  const [asking, setAsking] = useState<CloseAll | null>(null);
  const [error, setError] = useState('');
  const [adding, setAdding] = useState(false);
  // The one just asked for by its number, and whether it was there before.
  const [fresh, setFresh] = useState<{ key: string; old: boolean } | null>(
    null,
  );
  const maps = got.data ?? [];
  const titleOf = (m: PortMap) =>
    m.task_id ? state.tasks[taskKey(m.device_id, m.task_id)]?.title : undefined;

  // reach asks for the port once more, which says at once when the device is away or the service has stopped.
  const reach = async (m: PortMap, show: boolean) => {
    const k = keyOf(m);
    setBusy(k);
    setFailed((f) => ({ ...f, [k]: '' }));
    const r = await ask<PortMap>(
      routes.openPort(m.device_id, m.port, pageOf(m)),
    );
    setBusy('');
    if (r.ok) {
      setClosed((x) => x.filter((y) => keyOf(y) !== k));
      if (show)
        Linking.openURL(portAddress(r.data)).catch(() => toast('没能打开链接'));
    } else setFailed((f) => ({ ...f, [k]: r.error }));
    await got.reload();
  };
  const close = async (list: PortMap[]): Promise<string | null> => {
    setError('');
    const gone: PortMap[] = [];
    let why = '';
    for (const m of list) {
      const r = await ask(routes.closePort(m.id));
      if (r.ok) gone.push(m);
      else why = r.error;
    }
    setClosed((x) => [
      ...x.filter((y) => !gone.some((m) => keyOf(m) === keyOf(y))),
      ...gone,
    ]);
    await got.reload();
    return why ? `没能关掉：${why}` : null;
  };
  const added = async (m: PortMap) => {
    // One a page was opened with, or that stood in the list, was here before.
    const old = !m.manual || maps.some((x) => x.id === m.id);
    setFresh({ key: keyOf(m), old });
    setClosed((x) => x.filter((y) => keyOf(y) !== keyOf(m)));
    setFailed((f) => ({ ...f, [keyOf(m)]: '' }));
    setAdding(false);
    await got.reload();
  };
  const say = (done: Promise<string | null>) =>
    void done.then((e) => setError(e ?? ''));
  const closeAll = () => {
    const question = closeAllAsk(maps, titleOf, HERE);
    if (question) setAsking(question);
    else say(close(maps));
  };

  const text = (t: string, style: object, color: string) => (
    <Text style={[style, { color }]}>{t}</Text>
  );
  const row = (m: PortMap, off: boolean, online: boolean) => {
    const k = keyOf(m);
    const title = off ? undefined : titleOf(m);
    const moved = off ? '' : movedText(m, HERE);
    const use = off ? '已关掉' : stateText(m, now);
    const why = failed[k] || (off ? '' : m.error);
    const hand = !off && byHand(m);
    const isNew = !off && fresh?.key === k;
    const again = isNew && fresh.old ? '已经在转发了，就是这一条' : '';
    // Its address can be copied whatever the device is doing.
    const dead = off || (!hand && (!online || busy === k));
    const show = () => {
      if (online && busy !== k) void reach(m, true);
    };
    const put = () => void copy(copyText(m), '已复制地址');
    const words = [
      `端口 ${m.port}，localhost:${m.local_port}`,
      title && `任务：${title}`,
      hand && '手动加的',
      again,
      moved,
      why && `没连上：${why}`,
      use,
    ];
    return (
      <View
        key={k}
        style={[
          styles.row,
          { borderBottomColor: c.separator },
          isNew && [styles.fresh, { backgroundColor: c.fill }],
        ]}
      >
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={words.filter(Boolean).join('，')}
          accessibilityHint={
            off ? undefined : hand ? '长按用浏览器打开' : '长按复制地址'
          }
          accessibilityState={{ disabled: dead }}
          onPress={() => {
            if (!dead) (hand ? put : show)();
          }}
          onLongPress={off ? undefined : hand ? show : put}
          style={({ pressed }) => [
            styles.words,
            { opacity: pressed && !dead ? 0.5 : 1 },
          ]}
        >
          <View style={[styles.line, styles.where]}>
            {text(`端口 ${m.port}`, styles.port, off ? c.textTertiary : c.text)}
            <Icon name="forward" size={14} color={c.textTertiary} />
            {text(
              `localhost:${m.local_port}`,
              styles.address,
              off ? c.textTertiary : c.text,
            )}
          </View>
          {!!title && (
            <Text
              numberOfLines={1}
              style={[styles.task, { color: c.textSecondary }]}
            >
              任务：{title}
            </Text>
          )}
          {hand &&
            text(
              '手动加的，点一下复制地址，长按用浏览器打开',
              styles.small,
              c.textSecondary,
            )}
          {!!again && text(again, styles.small, c.textSecondary)}
          {!!moved && text(moved, styles.small, c.textTertiary)}
          {!!why && text(`没连上：${why}`, styles.small, c.textError)}
          {!!use && (
            <View style={styles.line}>
              {!off && (
                <View
                  style={[
                    styles.dot,
                    {
                      backgroundColor: m.connected
                        ? colors.status.done
                        : c.borderStrong,
                    },
                  ]}
                />
              )}
              {text(
                busy === k ? '正在连接…' : use,
                styles.small,
                c.textTertiary,
              )}
            </View>
          )}
        </Pressable>
        {off ? (
          <TextButton
            label="重新打开"
            disabled={!online || busy === k}
            onPress={() => void reach(m, false)}
          />
        ) : (
          <TextButton label="关掉" quiet onPress={() => say(close([m]))} />
        )}
      </View>
    );
  };

  const groups = portGroups(maps, closed, devices ?? []);
  const can = mayConnect();
  return (
    <SettingPage
      title="端口转发"
      below
      right={
        <>
          {maps.length > 0 && (
            <TextButton label="全部关掉" quiet onPress={closeAll} />
          )}
          {can && (
            <IconButton
              icon="plus"
              label="新加"
              disabled={maps.length >= MAX_PORTS}
              onPress={() => {
                setFresh(null);
                setAdding(true);
              }}
            />
          )}
        </>
      }
    >
      {can && groups.length > 0 && (
        <Note>
          只列这台手机上的。点一下用浏览器打开，长按复制地址。30
          分钟没人用就自动关。
        </Note>
      )}
      {maps.length >= MAX_PORTS && (
        <Text style={[styles.full, { color: c.textAttention }]}>
          {maps.length} 个，已经满了。关掉几个才能打开新的。
        </Text>
      )}
      <Problem>{error || got.error}</Problem>
      {!can ? (
        <View style={styles.none}>
          {text('这台设备不用端口转发', styles.noneTitle, c.text)}
          {text(
            '点开 localhost 网址时，由你的服务端转发网页，服务端能看到网页内容。',
            styles.p,
            c.textSecondary,
          )}
          {text(
            '30 分钟没人看就失效，最长 8 小时，不用自己关。',
            styles.p,
            c.textSecondary,
          )}
          {text(
            '这里不能手动新加，系统不让 App 在后台一直连着。请用电脑或安卓手机加。',
            styles.p,
            c.textSecondary,
          )}
        </View>
      ) : (
        got.data &&
        groups.length === 0 && (
          <View style={styles.none}>
            {text('现在没有转发', styles.noneTitle, c.text)}
            {text(
              viaServer()
                ? '你在“通用”里选了经服务端打开网页，所以网页不会列在这里。点右上角的加号，可以自己选设备和端口。'
                : '点开别的设备上的 localhost 网址时，会自动接到这台手机上，列在这里。也可以点右上角的加号，自己选设备和端口。',
              styles.p,
              c.textSecondary,
            )}
          </View>
        )
      )}
      {groups.map((g) => (
        <View key={g.device} accessibilityLabel={g.name}>
          <View style={styles.device}>
            <Icon
              name={g.kind === 'server' ? 'server' : 'monitor'}
              size={17}
              color={c.textSecondary}
            />
            <Text
              accessibilityRole="header"
              numberOfLines={1}
              style={[styles.deviceName, { color: c.textSecondary }]}
            >
              {g.name}
            </Text>
            {!g.online && (
              <Text
                style={[
                  styles.off,
                  { color: c.textSecondary, backgroundColor: c.fill },
                ]}
              >
                离线
              </Text>
            )}
          </View>
          {g.rows.map((r) => row(r.map, r.closed, g.online))}
        </View>
      ))}
      <OpenedToOthers opened={opened} now={now} onLoad={reload} />
      {adding && (
        <AddPort
          devices={devices ?? []}
          maps={maps}
          onAdded={added}
          onClose={() => setAdding(false)}
        />
      )}
      {asking && (
        <Confirm
          title={asking.title}
          body={asking.body}
          action="全部关掉"
          danger={false}
          onYes={() => close(maps)}
          onClose={() => setAsking(null)}
        >
          {asking.idle.length > 0 && (
            <Button
              label={`只关没连着的 ${asking.idle.length} 个`}
              onPress={() => {
                setAsking(null);
                say(close(asking.idle));
              }}
            />
          )}
        </Confirm>
      )}
    </SettingPage>
  );
}

// AddPort asks for a port of another device by its number. What is there is often no page, and may have no password.
function AddPort(props: {
  devices: Device[];
  maps: PortMap[];
  onAdded(m: PortMap): Promise<void>;
  onClose(): void;
}) {
  const c = usePalette();
  const ask = useAsk();
  const list = addable(props.devices);
  const [past] = useState(() => loadAdded(local));
  const [picked, setPicked] = useState('');
  const [port, setPort] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const device = picked || addFirst(past, list);
  const again = addAgain(past, list, props.maps);
  const add = async () => {
    const bad = portError(port);
    if (bad) return setError(bad);
    setBusy(true);
    setError('');
    const r = await ask<PortMap>(
      routes.openPort(device, port, { manual: true }),
    );
    setBusy(false);
    if (!r.ok) return setError(r.error);
    saveAdded(local, { device, port: Number(port) });
    await props.onAdded(r.data);
  };
  const p = [styles.small, { color: c.textTertiary }];
  return (
    <Sheet label="新加一个转发" title="新加一个转发" onClose={props.onClose}>
      {list.length === 0 ? (
        <Text style={p}>
          还没有电脑或服务器。装好 Rift 并登录后，就能转发它的端口。
        </Text>
      ) : (
        <>
          <Text style={[styles.which, { color: c.textSecondary }]}>设备</Text>
          {list.map((d) => (
            <Choice
              key={d.id}
              label={d.name}
              sub={d.online ? undefined : '离线'}
              on={d.id === device}
              disabled={!d.online}
              onPress={() => {
                setPicked(d.id);
                setError('');
              }}
            />
          ))}
          <Field
            label="端口"
            value={port}
            keyboardType="number-pad"
            onChangeText={(t) => {
              setPort(t);
              setError('');
            }}
          />
          <Problem>{error}</Problem>
          {error === PORTS_OFF && (
            <TextButton
              label="去它的设置"
              onPress={() => {
                props.onClose();
                router.push(deviceHref(device));
              }}
            />
          )}
          {again && (
            <TextButton
              label={`最近加过：${again.name} ${again.port}`}
              quiet
              onPress={() => {
                setPicked(again.device);
                setPort(String(again.port));
                setError('');
              }}
            />
          )}
          <Text style={[p, styles.warn]}>
            手机上的其他 App 也能连上它。没设密码的，用完记得关。
          </Text>
          <Button
            label="转发"
            primary
            busy={busy}
            disabled={!device || !port}
            onPress={() => void add()}
          />
        </>
      )}
    </Sheet>
  );
}

// OpenedToOthers is what people the user's devices are shared with may open (decision 0169), on every device at once.
function OpenedToOthers(props: {
  opened: ReturnType<typeof useOpened>['opened'];
  now: Date;
  onLoad(): Promise<void>;
}) {
  const c = usePalette();
  const ask = useAsk();
  const { opened } = props;
  const [error, setError] = useState('');
  const some = opened.some((o) => o.grants.length > 0);
  const notes = opened.flatMap((o) => o.why ?? []);
  const why = notes.map((n) => (
    <Text key={n} style={[styles.small, { color: c.textTertiary }]}>
      {n}
    </Text>
  ));
  if (!some)
    return (
      <View style={[styles.nobody, { borderTopColor: c.separator }]}>
        <Icon name="users" size={17} color={c.textTertiary} />
        <View style={styles.why}>
          <Text style={[styles.small, { color: c.textTertiary }]}>
            {openedNone(opened)}
          </Text>
          {why}
        </View>
      </View>
    );
  return (
    <View
      accessibilityLabel="别人能看到的"
      style={[styles.others, { borderColor: c.textAttention }]}
    >
      <View style={styles.line}>
        <Icon name="users" size={17} color={c.textAttention} />
        <Text
          accessibilityRole="header"
          style={[styles.othersTitle, { color: c.textAttention }]}
        >
          别人能看到的
        </Text>
      </View>
      {opened.flatMap((o) =>
        o.grants.map((g) => (
          <View key={`${o.device} ${g.port} ${g.user_id}`} style={styles.grant}>
            <View style={styles.words}>
              <Text style={[styles.port, { color: c.text }]}>
                {o.name}的 {g.port}
              </Text>
              <Text style={[styles.small, { color: c.textTertiary }]}>
                {g.user_name}能打开，{untilText(g.expires_at, props.now)}
              </Text>
            </View>
            <TextButton
              label="收回"
              danger
              onPress={() =>
                void ask(
                  routes.removePortGrant(o.device, g.port, g.user_id),
                ).then((r) => {
                  setError(r.ok ? '' : `没能收回：${r.error}`);
                  return props.onLoad();
                })
              }
            />
          </View>
        )),
      )}
      <Problem>{error}</Problem>
      {why}
    </View>
  );
}

const styles = StyleSheet.create({
  entry: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 52,
    marginBottom: space.md,
    paddingHorizontal: space.lg,
    borderRadius: radius.container,
  },
  entryText: { flex: 1, fontSize: 16, lineHeight: 23, fontWeight: '600' },
  who: { flexDirection: 'row', alignItems: 'center', gap: space.xs },
  count: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  // Its color goes a little beyond the text, which stays where it was.
  fresh: {
    marginHorizontal: -space.md,
    paddingHorizontal: space.md,
    borderRadius: radius.control,
  },
  words: { flex: 1, minWidth: 0, paddingVertical: 10 },
  line: { flexDirection: 'row', alignItems: 'center', gap: 6 },
  // With large text the address goes below as a whole: broken in the middle, a port reads as another one.
  where: { flexWrap: 'wrap', rowGap: 0 },
  port: { fontSize: 16, lineHeight: 22, fontWeight: '500' },
  address: {
    flexShrink: 1,
    fontSize: 15,
    lineHeight: 22,
    fontFamily: 'monospace',
  },
  task: { fontSize: 14, lineHeight: 20 },
  small: { flexShrink: 1, fontSize: 13, lineHeight: 19 },
  dot: { width: 6, height: 6, borderRadius: radius.pill },
  which: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  warn: { paddingVertical: space.md },
  full: { fontSize: 15, lineHeight: 21, paddingVertical: space.sm },
  none: { paddingTop: space.lg, paddingBottom: space.xl, gap: 6 },
  noneTitle: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  p: { fontSize: 15, lineHeight: 22 },
  device: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    paddingTop: 18,
  },
  deviceName: {
    flexShrink: 1,
    fontSize: 14,
    lineHeight: 20,
    fontWeight: '600',
  },
  off: {
    overflow: 'hidden',
    paddingHorizontal: space.sm,
    borderRadius: radius.micro,
    fontSize: 13,
    lineHeight: 20,
  },
  nobody: {
    flexDirection: 'row',
    alignItems: 'flex-start',
    gap: space.sm,
    marginTop: space.lg,
    paddingTop: space.md,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  why: { flex: 1, minWidth: 0 },
  others: {
    marginTop: space.xl,
    paddingHorizontal: space.md,
    paddingVertical: space.md,
    borderWidth: 1,
    borderRadius: radius.container,
  },
  othersTitle: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  grant: { flexDirection: 'row', alignItems: 'center' },
});
