import {
  actsOf,
  ALL,
  awayToEnd,
  cardText,
  type BoardAct,
  columnNote,
  columns,
  columnsOf,
  counted,
  doneDay,
  endActOf,
  endActs,
  type EndFilter,
  endOf,
  ends,
  endsAs,
  headline,
  kindOf,
  movingText,
  noteOf,
  openColumns,
  originOf,
  placeOf,
  tabsOf,
  type Thing,
  things,
  autosOf,
  waitOf,
} from '@shared/board';
import {
  awayHead,
  awayNotes,
  type LongAway,
  longAway,
  offPlace,
  offRow,
  reachable,
  seenAt,
  wasText,
  whereOf,
} from '@shared/boardaway';
import { noneThere, ownMachines } from '@shared/devices';
import { endedSince, inPlace } from '@shared/ended';
import { relativeTime } from '@shared/format';
import { columnHead, handsIn, lineSum, offBoard } from '@shared/line';
import { projectLabels } from '@shared/projects';
import { readLong } from '@shared/settled';
import { routes } from '@shared/routes';
import type { Category, TaskWait, Todo, TodoList } from '@shared/types';
import { boardNotes } from '@shared/outofsight';
import { asWorks } from '@shared/workview';
import { type ReactNode, useEffect, useMemo, useState } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  useWindowDimensions,
  View,
} from 'react-native';

import { Mark, useBoardActs, useEnding } from '@/components/board-parts';
import { Button } from '@/components/button';
import { Small } from '@/components/cut-off';
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import {
  ExtraCard,
  type Line,
  LinedCard,
  StopCards,
  useOpenHand,
  useSays,
} from '@/components/line';
import { Field } from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { settingsHref } from '@/components/settings/at';
import { Pick } from '@/components/settings/pick';
import { SheetSwitch } from '@/components/sheet';
import { Spinner } from '@/components/spinner';
import { useWaited, WaitLine, WaitMark, useWaits } from '@/components/waits';
import { TextButton } from '@/components/text-button';
import { LongRead } from '@/components/took';
import { WorkCard, WorkRow } from '@/components/works';
import { goBack } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { thingHref } from '@/rift/routes';
import { local } from '@/rift/local';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useNow } from '@/rift/use-now';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';
import { router, useLocalSearchParams } from 'expo-router';

const VIEW = 'rift.board.view';
const TAB = 'rift.board.tab';

const openThing = (t: Thing) => router.push(thingHref(t.device, t.id));

// BoardPage is all there is to do: what waits for the user first (decision 0206).
export function BoardPage() {
  const c = usePalette();
  const {
    boards,
    boardsFailed,
    categories,
    deviceName,
    deviceOnline,
    devices,
    ended: justEnded,
    putCategories,
    works,
  } = useTaskStore();
  const ask = useAsk();
  const now = useNow();
  const single = useMemo(() => things(boards), [boards]);
  const all = useMemo(() => asWorks(single, works.list), [single, works.list]);
  const tabs = tabsOf(all, categories);
  const [tab, setTab] = useState(() => local.getItem(TAB) ?? ALL);
  const at = tabs.some((t) => t.name === tab) ? tab : ALL;
  const [view, setView] = useState(() =>
    local.getItem(VIEW) === 'cards' ? 'cards' : 'list',
  );
  // Led here for what is over.
  const { ended } = useLocalSearchParams<{ ended?: string }>();
  const [history, setHistory] = useState(!!ended);
  const [adding, setAdding] = useState(false);
  const { act, dialog, error: notDone } = useBoardActs();
  // Why something was not done with a work as a whole.
  const [failed, setFailed] = useState('');
  const error = failed || notDone;
  const keep = (t: Thing) => at === ALL || kindOf(t, categories) === at;
  // What was ended before the user came here is where it belongs; the rest stays in its place until they leave.
  const [before, setBefore] = useState(justEnded);
  const shown = all.filter(keep);
  const cols = columnsOf(inPlace(shown, endedSince(justEnded, before)));
  const notes = boardNotes({
    devices: devices ?? [],
    boards,
    failed: boardsFailed,
    unlisted: false,
  });
  const hands = handsIn({ boards, categories, online: deviceOnline, tab: at });
  // What takes a place and is no thing on the board.
  const extra = offBoard(hands, boards, deviceName);
  const waits = useWaits();
  // Each waits for a place of its own, also those of one work.
  const line: Line = {
    lined: counted(columnsOf(single.filter(keep)).lined),
    hands,
  };
  const lineSays = useSays(hands);
  const openHand = useOpenHand();
  const machines = ownMachines(devices ?? []);
  // Until any is known, also with no network at the start, what is kept is all there is.
  const known = machines.length > 0;
  const allAway = known ? noneThere(machines) : Object.keys(boards).length > 0;
  const greys = allAway
    ? []
    : awayNotes({ boards, shown, name: deviceName, now });
  const head = allAway
    ? awayHead({ boards, shown, known })
    : headline(
        columnsOf(shown),
        at,
        now,
        notes.length + greys.length > 0,
        lineSum(hands),
      );
  const longs = longAway(shown, deviceName, now);
  // The phone is none of the computers, so each is named once there are two.
  const whereIs = (t: Thing) =>
    whereOf(t.device, {
      self: false,
      computers: machines.length,
      name: deviceName,
    });
  const says = (t: Thing, note: string) =>
    [whereIs(t) && `在「${whereIs(t)}」上`, note].filter(Boolean).join('，');
  const autos = autosOf(
    categories,
    Object.keys(boards).filter(deviceOnline),
    at,
  );
  const pause = async () => {
    for (const { device, category } of autos.on) {
      await ask<Category>(
        routes.updateCategory(device, category.id, {
          auto: { on: false, per_day: category.auto?.per_day ?? 5 },
        }),
      );
      const list = await ask<Category[]>(routes.categories(device));
      if (list.ok) putCategories(device, list.data);
    }
  };
  if (history)
    return <History keep={keep} now={now} onBack={() => setHistory(false)} />;
  const long = readLong(cols.you, deviceOnline);
  const show = (t: Thing) => {
    if (t.whole) {
      const where = whereIs({ ...t, device: t.whole.device });
      return view === 'cards' ? (
        <WorkCard
          key={t.key}
          w={t.whole}
          where={where}
          now={now}
          onGoOn={({ piece }) => piece.thing && act(piece.thing, 'resume')}
          onError={setFailed}
        />
      ) : (
        <WorkRow key={t.key} w={t.whole} where={where} />
      );
    }
    const col = placeOf(t);
    const cards = view === 'cards' && col !== 'later';
    if (t.off && !t.ended)
      return cards ? (
        <OffCard key={t.key} t={t} now={now} />
      ) : (
        <Row key={t.key} t={t} note={offRow(t, deviceName)} />
      );
    if (col === 'lined')
      return cards ? (
        <LinedCard key={t.key} t={t} line={line} />
      ) : (
        <Row
          key={t.key}
          t={t}
          note={says(t, lineSays(t).text)}
          bad={lineSays(t).bad}
        />
      );
    return cards ? (
      <Card
        key={t.key}
        t={t}
        kind={at === ALL ? kindOf(t, categories) : ''}
        where={whereIs(t)}
        now={now}
        onAct={(a) => act(t, a)}
      />
    ) : (
      <Row
        key={t.key}
        t={t}
        note={says(t, noteOf(t, now))}
        before={whereIs(t) && `在「${whereIs(t)}」上，`}
        // That it is stuck goes before what it waits for.
        wait={t.card?.blocked ? undefined : waits.of(t)}
      />
    );
  };
  return (
    <Page>
      <PageHead
        title="任务板"
        back={{ go: goBack }}
        right={
          <>
            <IconButton
              icon={view === 'list' ? 'cards' : 'list'}
              label={view === 'list' ? '换成卡片' : '换成列表'}
              onPress={() => {
                const to = view === 'list' ? 'cards' : 'list';
                setView(to);
                local.setItem(VIEW, to);
              }}
            />
            <IconButton
              icon="plus"
              label="加一件事"
              onPress={() => setAdding(true)}
            />
          </>
        }
      />
      <ScrollView contentContainerStyle={styles.body}>
        {tabs.length > 0 && (
          <ScrollView
            horizontal
            accessibilityRole="tablist"
            showsHorizontalScrollIndicator={false}
            style={styles.strip}
            contentContainerStyle={styles.tabs}
          >
            {tabs.map((t) => (
              <Pressable
                key={t.name}
                accessibilityRole="tab"
                accessibilityState={{ selected: t.name === at }}
                accessibilityLabel={
                  t.waiting ? `${t.label}，${t.waiting} 件等你` : t.label
                }
                onPress={() => {
                  setTab(t.name);
                  local.setItem(TAB, t.name);
                }}
                style={[
                  styles.tab,
                  {
                    backgroundColor: t.name === at ? c.cta : c.fill,
                  },
                ]}
              >
                <Text
                  style={[
                    styles.tabText,
                    { color: t.name === at ? c.ctaText : c.text },
                  ]}
                >
                  {t.label}
                  {t.waiting > 0 && ` ${t.waiting}`}
                </Text>
              </Pressable>
            ))}
          </ScrollView>
        )}
        <Text
          accessibilityRole="header"
          style={[styles.title, { color: c.text }]}
        >
          {head.title}
        </Text>
        {!!head.sub && (
          <Text style={[styles.sub, { color: c.textTertiary }]}>
            {head.sub}
          </Text>
        )}
        {greys.map((n) => (
          <View key={n} style={styles.grey}>
            <Hollow line={20} />
            <Text style={[styles.sub, styles.grow, { color: c.textSecondary }]}>
              {n}
            </Text>
          </View>
        ))}
        {notes.map((n) => (
          <Text key={n} style={[styles.sub, { color: c.textTertiary }]}>
            {n}
          </Text>
        ))}
        <StopCards line={line} onLook={openHand} />
        {(autos.on.length > 0 ||
          (autos.able && counted(cols.next).length > 0)) && (
          <View style={styles.auto}>
            <Text style={[styles.note, styles.grow, { color: c.textTertiary }]}>
              {autos.text || '可以让设备空闲时自己做“接下来”里普通的事'}
            </Text>
            {autos.on.length > 0 ? (
              <TextButton label="暂停" onPress={() => void pause()} />
            ) : (
              <TextButton
                label="去打开"
                onPress={() => router.push(settingsHref({ cat: 'bosses' }))}
              />
            )}
          </View>
        )}
        {error !== '' && (
          <Text
            accessibilityRole="alert"
            style={[styles.sub, { color: c.textError }]}
          >
            {error}
          </Text>
        )}
        {all.length === 0 && !allAway && (
          <Text style={[styles.empty, { color: c.textTertiary }]}>
            想到什么要做的，点右上角的加号记下来。Agent
            发现该做的事，也会加到这里。
          </Text>
        )}
        {openColumns.map((col) => {
          const { count, note = columnNote[col] } = columnHead(
            col,
            cols,
            hands,
            autos.on.length > 0,
          );
          const more = col === 'now' ? extra : [];
          return (
            cols[col].length + more.length > 0 && (
              <View key={col} accessibilityLabel={columns[col]}>
                {(col !== 'you' || view === 'cards') && (
                  <Text
                    accessibilityRole="header"
                    style={[styles.heading, { color: c.textSecondary }]}
                  >
                    {[columns[col], count].filter(Boolean).join(' ')}
                    {note && (
                      <Text style={[styles.aside, { color: c.textTertiary }]}>
                        {'  '}
                        {note}
                      </Text>
                    )}
                  </Text>
                )}
                {cols[col].filter((t) => !long.includes(t)).map(show)}
                {col === 'you' && (
                  <LongRead list={long}>{long.map(show)}</LongRead>
                )}
                {more.map((x) =>
                  view === 'cards' ? (
                    <ExtraCard key={x.task_id} x={x} />
                  ) : (
                    <Row
                      key={x.task_id}
                      title={x.title}
                      note={x.note}
                      before={x.where && `${x.where}，`}
                      wait={waits.hand(x)}
                      onOpen={() => openHand(x, x.device)}
                    />
                  ),
                )}
              </View>
            )
          );
        })}
        {longs.map((l) => (
          <LongRow key={l.device} l={l} />
        ))}
        {cols.done.length > 0 && (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel={`${columns.done}，最近：${cols.done[0].title}`}
            onPress={() => {
              setBefore(justEnded);
              setHistory(true);
            }}
            style={({ pressed }) => [
              styles.done,
              { borderTopColor: c.separator, opacity: pressed ? 0.6 : 1 },
            ]}
          >
            <Icon name="check" size={18} color={c.textDone} />
            <Text style={[styles.rowTitle, { color: c.text }]}>
              {columns.done}
            </Text>
            <Text
              numberOfLines={1}
              style={[styles.note, styles.grow, { color: c.textTertiary }]}
            >
              {cols.done[0].title}
            </Text>
            <Icon name="chevron" size={17} color={c.textTertiary} />
          </Pressable>
        )}
      </ScrollView>
      {dialog}
      {adding && <AddThing onClose={() => setAdding(false)} />}
    </Page>
  );
}

// Hollow is the mark of a device that is away, beside the first line of what is said about it.
function Hollow({ line }: { line?: number }) {
  const c = usePalette();
  const { fontScale } = useWindowDimensions();
  const top = line ? (line * fontScale - 8) / 2 : 0;
  return (
    <View
      style={[styles.hollow, { borderColor: c.borderStrong, marginTop: top }]}
    />
  );
}

// LongRow is a computer that was not there for a week, with its things behind it.
function LongRow({ l }: { l: LongAway }) {
  const c = usePalette();
  const [open, setOpen] = useState(false);
  return (
    <View style={[styles.long, { borderTopColor: c.separator }]}>
      <Pressable
        accessibilityRole="button"
        accessibilityState={{ expanded: open }}
        accessibilityLabel={`${l.title}，${l.note}`}
        onPress={() => setOpen(!open)}
        style={({ pressed }) => [
          styles.longHead,
          { opacity: pressed ? 0.6 : 1 },
        ]}
      >
        <Hollow />
        <View style={styles.grow}>
          <Text style={[styles.longTitle, { color: c.textSecondary }]}>
            {l.title}
          </Text>
          <Text style={[styles.note, { color: c.textTertiary }]}>{l.note}</Text>
        </View>
        <View style={open && styles.turned}>
          <Icon name="chevron" size={18} color={c.textTertiary} />
        </View>
      </Pressable>
      {open && l.things.map((t) => <Row key={t.key} t={t} note={wasText(t)} />)}
    </View>
  );
}

// OffCard is how something was when its computer was last there (decision 0279).
function OffCard({ t, now }: { t: Thing; now: Date }) {
  const c = usePalette();
  const { deviceName } = useTaskStore();
  const was = wasText(t);
  const place = [
    offPlace(t, deviceName),
    t.off && `${seenAt(t.off, now)} 看到的`,
  ]
    .filter(Boolean)
    .join(' · ');
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={[t.title, was, place].join('，')}
      onPress={() => openThing(t)}
      style={[styles.card, styles.off, { borderColor: c.separator }]}
    >
      <View>
        <Text style={[styles.rowTitle, { color: c.textSecondary }]}>
          {t.title}
        </Text>
        <Text
          numberOfLines={3}
          style={[styles.says, { color: c.textTertiary }]}
        >
          {was}
        </Text>
      </View>
      <View style={styles.offFoot}>
        <Hollow line={19} />
        <Text style={[styles.note, styles.grow, { color: c.textTertiary }]}>
          {place}
        </Text>
      </View>
    </Pressable>
  );
}

function Row(
  props: (
    | { t: Thing }
    // A task that is at work with nothing on the board.
    | { t?: undefined; title: string; onOpen(): void }
  ) & {
    note: string;
    // What its task waits for, said in place of that, and where it is, which goes in front.
    wait?: TaskWait;
    before?: string;
    // Why it could not begin, which may name each device.
    bad?: boolean;
    // It was not done.
    quiet?: boolean;
    // It was taken away for the user.
    tag?: string;
  },
) {
  const { quiet, wait, before = '' } = props;
  const waits = useWaited(wait);
  const note = waits ? before + waits : props.note;
  const c = usePalette();
  const title = props.t?.title ?? ('title' in props ? props.title : '');
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={[title, note, props.tag].filter(Boolean).join('，')}
      onPress={() => (props.t ? openThing(props.t) : props.onOpen())}
      style={({ pressed }) => [
        styles.row,
        pressed && { backgroundColor: c.selected },
      ]}
    >
      {props.t ? (
        <Mark t={props.t} />
      ) : (
        <View style={styles.rowMark}>
          {wait ? <WaitMark /> : <Spinner size={16} />}
        </View>
      )}
      <View style={styles.grow}>
        <Text
          style={[
            styles.rowTitle,
            (quiet || props.t?.off) && styles.plain,
            { color: quiet || props.t?.off ? c.textSecondary : c.text },
          ]}
        >
          {title}
        </Text>
        {note !== '' && (
          <Text
            numberOfLines={props.t && placeOf(props.t) === 'lined' ? 0 : 2}
            style={[
              styles.note,
              { color: props.bad ? c.textError : c.textTertiary },
            ]}
          >
            {note}
          </Text>
        )}
      </View>
      {!!props.tag && (
        <Text style={[styles.note, styles.tag, { color: c.textTertiary }]}>
          {props.tag}
        </Text>
      )}
    </Pressable>
  );
}

// FinishedCard is what has yet to be checked, or was until the user ended it. Nothing is asked of them about it, so it
// takes less room.
function FinishedCard({ t, now }: { t: Thing; now: Date }) {
  const c = usePalette();
  const online = reachable(t, useTaskStore().deviceOnline);
  const { busy, error, run } = useEnding(t);
  const act = endActOf(t);
  const says =
    error ||
    (online
      ? [noteOf(t, now), !t.ended && relativeTime(t.updated_at, now)]
          .filter(Boolean)
          .join(' · ')
      : awayToEnd(act));
  return (
    <View
      style={[
        styles.slim,
        {
          backgroundColor: t.ended ? undefined : c.code,
          borderColor: c.separator,
        },
      ]}
    >
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`${t.title}，${says}`}
        onPress={() => openThing(t)}
        style={styles.slimOpen}
      >
        <Text
          style={[
            styles.rowTitle,
            t.ended && styles.plain,
            { color: t.ended ? c.textTertiary : c.text },
          ]}
        >
          {t.title}
        </Text>
        <View style={styles.slimNote}>
          <View style={styles.slimMark}>
            <Icon
              name={t.ended ? 'check' : 'check-ring'}
              size={14}
              color={c.textTertiary}
            />
          </View>
          <Text
            accessibilityRole={error ? 'alert' : undefined}
            style={[
              styles.note,
              styles.grow,
              { color: error ? c.textError : c.textTertiary },
            ]}
          >
            {says}
          </Text>
        </View>
      </Pressable>
      {online && (
        <Small
          label={endActs[act].label}
          hint={t.title}
          undo={t.ended}
          deep
          disabled={busy}
          onPress={() => void run(act)}
        />
      )}
    </View>
  );
}

function Card(props: {
  t: Thing;
  kind: string;
  where: string;
  now: Date;
  onAct(a: BoardAct): void;
}) {
  const c = usePalette();
  const { t, now } = props;
  const place = placeOf(t);
  const wait = place === 'you' ? waitOf(t) : undefined;
  const says = cardText(t, now);
  const rests = useWaits().of(t);
  const bad = wait === 'stopped' && t.halt?.why === 'error';
  const moving = movingText(t);
  if (moving)
    return (
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`${t.title}，${moving.now}`}
        onPress={() => openThing(t)}
        style={[
          styles.slim,
          { backgroundColor: c.code, borderColor: c.separator },
        ]}
      >
        <View style={styles.slimOpen}>
          <Text style={[styles.rowTitle, { color: c.text }]}>{t.title}</Text>
          <View style={styles.slimNote}>
            <View style={styles.slimMark}>
              <View style={[styles.ring, { borderColor: c.borderStrong }]} />
            </View>
            <Text style={[styles.note, styles.grow, { color: c.textTertiary }]}>
              {moving.now}
            </Text>
          </View>
          {t.moving?.unsure && (
            <Text style={[styles.note, { color: c.textSecondary }]}>
              {moving.why}
            </Text>
          )}
        </View>
      </Pressable>
    );
  if (place === 'finished') return <FinishedCard t={t} now={now} />;
  return (
    <View
      style={[
        styles.card,
        { backgroundColor: c.surface, boxShadow: shadow.token },
      ]}
    >
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={t.title}
        onPress={() => openThing(t)}
      >
        <Text style={[styles.cardTitle, { color: c.text }]}>{t.title}</Text>
        {/* That it is being done is all there would be to say. */}
        {!(rests && !t.card?.doing && !t.card?.blocked) && (
          <Text
            numberOfLines={3}
            style={[
              styles.says,
              { color: bad ? c.textError : c.textSecondary },
            ]}
          >
            {says}
          </Text>
        )}
      </Pressable>
      {rests && <WaitLine wait={rests} />}
      {place !== 'now' && <Acts t={t} onAct={props.onAct} />}
      <Text style={[styles.note, { color: c.textTertiary }]}>
        {[props.where, props.kind, originOf(t), relativeTime(t.updated_at, now)]
          .filter(Boolean)
          .join(' · ')}
      </Text>
    </View>
  );
}

// Acts are the one or two things a thing waits for.
export function Acts(props: {
  t: Thing;
  onAct(a: BoardAct): void;
  children?: ReactNode;
}) {
  return (
    <View style={styles.acts}>
      {actsOf(props.t).main.map((a, i) => (
        <Button
          key={a.act}
          label={a.label}
          primary={i === 0}
          onPress={() => props.onAct(a.act)}
          style={styles.act}
        />
      ))}
      {props.children}
    </View>
  );
}

// AddThing puts something on the board of one of the devices.
function AddThing({ onClose }: { onClose(): void }) {
  const { boards, projects, deviceName, deviceOnline, putTodo } =
    useTaskStore();
  const ask = useAsk();
  const devices = Object.keys(boards).filter(deviceOnline);
  const [device, setDevice] = useState(devices[0] ?? '');
  const [project, setProject] = useState('');
  const [title, setTitle] = useState('');
  const [text, setText] = useState('');
  const [major, setMajor] = useState(false);
  const labels = projectLabels(projects[device] ?? []);
  return (
    <Confirm
      title="加一件事"
      body=""
      action="加上"
      danger={false}
      onYes={async () => {
        if (!title.trim()) return '写一句话说明是什么事';
        if (!device) return '没有设备在线，等其中一台上线后再加';
        const r = await ask<Todo>(
          routes.addTodo(device, {
            title: title.trim(),
            text: text.trim(),
            project,
            ...(major ? { major: '你标成了重大的' } : {}),
          }),
        );
        if (r.ok) putTodo(device, r.data);
        return r.ok ? null : r.error;
      }}
      onClose={onClose}
    >
      <Field
        label="什么事，一句话"
        autoFocus
        value={title}
        onChangeText={setTitle}
      />
      <Field
        label="说得细一点（可以不写）"
        multiline
        value={text}
        onChangeText={setText}
      />
      {devices.length > 1 && (
        <Pick
          label="在哪台设备上"
          value={device}
          options={devices.map((d) => ({ value: d, label: deviceName(d) }))}
          onPick={(d) => {
            setDevice(d);
            setProject('');
          }}
        />
      )}
      <Pick
        label="哪个项目"
        value={project}
        options={[
          { value: '', label: '不属于哪个项目' },
          ...[...labels].map(([value, label]) => ({ value, label })),
        ]}
        onPick={setProject}
      />
      <SheetSwitch label="开始前要我同意" on={major} onChange={setMajor} />
    </Confirm>
  );
}

const PAGE = 50;

// History is all that is done, by day, and can be searched.
function History(props: {
  keep(t: Thing): boolean;
  now: Date;
  onBack(): void;
}) {
  const c = usePalette();
  const { boards, deviceOnline, devices: all } = useTaskStore();
  const ask = useAsk();
  const [failed, setFailed] = useState<Record<string, string>>({});
  // Nothing is kept of what was over on a device that is off.
  const notes = boardNotes({
    devices: all ?? [],
    boards: {},
    failed,
    unlisted: false,
  });
  const [words, setWords] = useState('');
  const [limit, setLimit] = useState(PAGE);
  const [list, setList] = useState<Thing[]>([]);
  const [more, setMore] = useState(false);
  const [which, setWhich] = useState<EndFilter>('all');
  const shown = list.filter((t) => props.keep(t) && endsAs(t, which));
  const devices = Object.keys(boards).filter(deviceOnline).join();
  useEffect(() => {
    let live = true;
    const ids = devices.split(',').filter(Boolean);
    const timer = setTimeout(async () => {
      const got = await Promise.all(
        ids.map((d) => ask<TodoList>(routes.todos(d, words.trim(), limit))),
      );
      if (!live) return;
      setFailed(
        Object.fromEntries(
          ids.flatMap((d, i) => {
            const r = got[i];
            return r.ok ? [] : [[d, r.error]];
          }),
        ),
      );
      setMore(got.some((r) => r.ok && !!r.data.more_done));
      setList(
        columnsOf(
          things(
            Object.fromEntries(
              ids.map((d, i) => {
                const r = got[i];
                return [d, r.ok ? r.data : undefined];
              }),
            ),
          ),
        ).done,
      );
    }, 200);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [ask, devices, words, limit]);
  let day = '';
  return (
    <Page>
      <PageHead title={columns.done} back={{ go: props.onBack }} />
      <ScrollView
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={styles.body}
      >
        <TextInput
          accessibilityLabel="搜索已结束的事"
          placeholder="搜索已结束的事"
          placeholderTextColor={c.textTertiary}
          value={words}
          onChangeText={setWords}
          style={[styles.search, { color: c.text, backgroundColor: c.fill }]}
        />
        <View accessibilityRole="radiogroup" style={styles.ends}>
          {ends.map(([v, label]) => (
            <Pressable
              key={v}
              accessibilityRole="radio"
              accessibilityState={{ checked: which === v }}
              onPress={() => setWhich(v)}
              style={[
                styles.tab,
                { backgroundColor: which === v ? c.cta : c.fill },
              ]}
            >
              <Text
                style={[
                  styles.tabText,
                  { color: which === v ? c.ctaText : c.text },
                ]}
              >
                {label}
              </Text>
            </Pressable>
          ))}
        </View>
        {shown.map((t) => {
          const end = endOf(t);
          const d = doneDay(t.done_at ?? '', props.now);
          const head = d !== day;
          day = d;
          return (
            <View key={t.key}>
              {head && (
                <Text
                  accessibilityRole="header"
                  style={[styles.heading, { color: c.textSecondary }]}
                >
                  {d}
                </Text>
              )}
              <Row
                t={t}
                quiet={end.how !== 'done'}
                tag={t.settled && end.tag}
                note={
                  [!t.settled && end.tag, end.text]
                    .filter(Boolean)
                    .join('：') || originOf(t)
                }
              />
            </View>
          );
        })}
        {shown.length === 0 && (
          <Text style={[styles.empty, { color: c.textTertiary }]}>
            {notes.length ? '看得到的设备上没有找到' : '没有找到'}
          </Text>
        )}
        {notes.map((n) => (
          <Text key={n} style={[styles.sub, { color: c.textTertiary }]}>
            {n}
          </Text>
        ))}
        {more && (
          <TextButton
            label="更早的"
            quiet
            onPress={() => setLimit(limit + PAGE)}
          />
        )}
      </ScrollView>
    </Page>
  );
}

const styles = StyleSheet.create({
  auto: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    paddingTop: space.sm,
  },
  body: {
    width: '100%',
    maxWidth: 680,
    alignSelf: 'center',
    paddingHorizontal: 20,
    paddingBottom: space.xl,
  },
  strip: { marginHorizontal: -20, flexGrow: 0 },
  tabs: { gap: space.sm, paddingHorizontal: 20, paddingVertical: space.sm },
  ends: { flexDirection: 'row', gap: space.sm, paddingTop: space.sm },
  tab: {
    minHeight: 40,
    justifyContent: 'center',
    paddingHorizontal: space.lg,
    borderRadius: radius.pill,
  },
  tabText: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  title: { fontSize: 24, lineHeight: 33, fontWeight: '700', marginTop: 10 },
  sub: { fontSize: 14, lineHeight: 20 },
  empty: { fontSize: 15, lineHeight: 23, paddingVertical: space.lg },
  heading: {
    fontSize: 14,
    lineHeight: 20,
    fontWeight: '600',
    paddingTop: space.lg,
    paddingBottom: space.xs,
  },
  row: {
    flexDirection: 'row',
    gap: space.md,
    minHeight: 56,
    marginHorizontal: -space.md,
    paddingHorizontal: space.md,
    paddingVertical: 10,
    borderRadius: 14,
  },
  grow: { flex: 1, minWidth: 0 },
  rowMark: {
    width: 20,
    height: 23,
    alignItems: 'center',
    justifyContent: 'center',
  },
  tag: { alignSelf: 'center' },
  rowTitle: { fontSize: 16, lineHeight: 23, fontWeight: '500' },
  note: { fontSize: 13, lineHeight: 19 },
  card: {
    gap: 10,
    marginBottom: space.md,
    padding: space.lg,
    borderRadius: 18,
  },
  slim: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    marginBottom: space.sm,
    paddingRight: space.md,
    paddingLeft: space.lg,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: 16,
  },
  slimOpen: { flex: 1, minWidth: 0, gap: 3, paddingVertical: space.md },
  slimNote: { flexDirection: 'row', gap: 6 },
  slimMark: { height: 19, justifyContent: 'center' },
  ring: { width: 12, height: 12, borderWidth: 1.5, borderRadius: 6 },
  aside: { fontSize: 13, fontWeight: '400' },
  plain: { fontWeight: '400' },
  cardTitle: { fontSize: 16, lineHeight: 23, fontWeight: '600' },
  says: { fontSize: 14, lineHeight: 21, marginTop: 2 },
  off: { borderWidth: StyleSheet.hairlineWidth },
  offFoot: { flexDirection: 'row', gap: 6 },
  grey: { flexDirection: 'row', gap: 6, marginTop: 4 },
  hollow: { width: 8, height: 8, borderWidth: 1, borderRadius: 4 },
  long: { marginTop: space.md, borderTopWidth: StyleSheet.hairlineWidth },
  longHead: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 60,
    paddingVertical: space.sm,
  },
  longTitle: { fontSize: 15, lineHeight: 21, fontWeight: '500' },
  turned: { transform: [{ rotate: '90deg' }] },
  acts: { flexDirection: 'row', flexWrap: 'wrap', gap: space.sm },
  act: { minHeight: 44, paddingHorizontal: space.lg },
  done: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 56,
    marginTop: space.lg,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  search: {
    minHeight: 48,
    paddingHorizontal: 14,
    borderRadius: radius.control,
    fontSize: 16,
  },
});
