import { clockTime, relativeTime } from '@shared/format';
import { routes } from '@shared/routes';
import type { DeviceTask } from '@shared/state';
import { checkTitle } from '@shared/title';
import type {
  ArchiveWorkResponse,
  Work,
  WorkDecided,
  WorkHow,
  WorkNote,
  WorkPlace,
} from '@shared/types';
import {
  archiveText,
  bossOfWork,
  callsIn,
  type CardAct,
  decidedOf,
  type FateRow,
  fateRow,
  foldFates,
  foldPieces,
  foldPlaces,
  heldText,
  type HereWork,
  howNote,
  howOf,
  keepsOthers,
  keepsText,
  LET_OTHERS,
  markOfWork,
  moreWorks,
  noteLine,
  orderText,
  type PieceLook,
  type PieceRow,
  pieceRows,
  type PlaceRow,
  placeRows,
  settleText,
  shortOf,
  sideWorks,
  stepsIn,
  talkAway,
  WORK_FIRST,
  workActs,
  type WorkBoss,
  workCard,
  workNote,
  WORKS_FIRST,
  worksNotes,
  worksOn,
  workSum,
} from '@shared/workview';
import { router } from 'expo-router';
import { type ReactNode, useCallback, useEffect, useState } from 'react';
import {
  Pressable,
  StyleSheet,
  Text,
  useWindowDimensions,
  View,
} from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { LookMark } from '@/components/boss-panel';
import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { RightClick } from '@/components/input-view';
import { Heading, Line } from '@/components/list-parts';
import { ProjectIcon } from '@/components/project-icon';
import { Sheet, SheetError, SheetItem } from '@/components/sheet';
import { Spinner } from '@/components/spinner';
import { TextButton } from '@/components/text-button';
import { TextPrompt } from '@/components/text-prompt';
import { copy } from '@/components/toast';
import { UnreadCount } from '@/components/unread-count';
import type { TaskListing } from '@/components/use-task-list';
import { useWaited } from '@/components/waits';
import { usePanes } from '@/layout/panes';
import { Markdown } from '@/markdown/markdown';
import { keep } from '@/rift/kept';
import { taskHref, thingHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useNow } from '@/rift/use-now';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// The phone shows two projects of a work before the rest is behind a line (decision 0296).
const PLACES = 2;
// Wide enough for the three characters that stand before what is recorded.
const NAMES = 50;
// From this text size on two buttons go below each other.
const LARGE = 1.3;

// The conversation the user is to write in as soon as it opens, by its key.
export const WRITE = 'work.write';

export function useWorkBoss(): (w: HereWork) => WorkBoss {
  const { categories } = useTaskStore();
  return useCallback((w) => bossOfWork(w, categories), [categories]);
}

// useOpenWork leads to the conversation of a work; write has the user write there at once. Where that is out of reach, sheet
// has what there is to see of the work all the same.
function useOpenWork(w: HereWork) {
  const { deviceName, deviceOnline } = useTaskStore();
  const [shown, setShown] = useState(false);
  const close = () => setShown(false);
  return {
    open: (write = false) => (w.talkTask ? openWork(w, write) : setShown(true)),
    sheet: shown && (
      <WorkSheet
        w={w}
        note={talkAway(w, { deviceName, online: deviceOnline })}
        onClose={close}
      />
    ),
  };
}

// useEndWork says that all of a work is right; it resolves with why that was not taken, or null.
function useEndWork(): (w: HereWork) => Promise<string | null> {
  const ask = useAsk();
  const { works } = useTaskStore();
  return async (w) => {
    const r = await ask<Work>(routes.endWork(w.device, w.id, w.version));
    if (r.ok) works.put(w.device, r.data);
    // It is not how it was when it was read.
    else works.again(w.device);
    return r.ok ? null : r.error;
  };
}

function PieceMark({ look }: { look: PieceLook }) {
  const c = usePalette();
  return (
    <View style={styles.mark}>
      {look === 'lined' ? (
        <View style={[styles.dash, { borderColor: c.borderStrong }]} />
      ) : (
        <LookMark look={look} />
      )}
    </View>
  );
}

// WorkRows are the works below the bosses on the first screen, or those in the archive. What is done in one is on its own
// page.
export function WorkRows(props: { listing: TaskListing; archived?: boolean }) {
  const c = usePalette();
  const { listing, archived } = props;
  const { categories, deviceName, deviceOnline, devices, works } =
    useTaskStore();
  const { split, task: shown } = usePanes();
  const bossOf = useWorkBoss();
  const now = useNow();
  const [all, setAll] = useState(false);
  const [menu, setMenu] = useState<HereWork | null>(null);
  // The one looked at without its conversation, by its key.
  const [peek, setPeek] = useState('');
  const { loadArchived } = works;
  useEffect(() => {
    if (archived) loadArchived();
  }, [archived, loadArchived]);
  const list = worksOn(archived ? works.archived : works.list, listing.only);
  const peeked = list.find((w) => w.key === peek);
  const notes = archived
    ? []
    : worksNotes({
        seen: works.seen,
        works: works.list,
        devices: devices ?? [],
        deviceName,
      });
  if (list.length + notes.length === 0) return null;
  const side = sideWorks(list, { on: split ? shown : undefined, all });
  const several =
    new Set(
      Object.values(categories).flatMap((l) =>
        (l ?? []).filter((x) => !x.off).map((x) => x.id),
      ),
    ).size > 1;
  return (
    <View accessibilityLabel="工作" style={styles.part}>
      <Heading>工作</Heading>
      {side.rows.map(({ work: w }, i) => {
        const mark = markOfWork(w);
        const talk = w.talkTask;
        const on = split && !!talk && talk.key === shown;
        const note = workNote(w, {
          several,
          boss: bossOf(w),
          online: deviceOnline,
        });
        const unread = talk ? listing.rowProps(asRow(talk)).unread : 0;
        return (
          <View key={w.key}>
            {i > 0 && <Line />}
            <RightClick onMenu={() => setMenu(w)}>
              <Pressable
                accessibilityRole="button"
                accessibilityLabel={[
                  w.title,
                  mark === 'you' && '有等你的',
                  note,
                  unread > 0 && `${unread} 条没看过`,
                ]
                  .filter(Boolean)
                  .join('，')}
                accessibilityState={{ selected: on }}
                onPress={() => (talk ? listing.openTask(talk) : setPeek(w.key))}
                onLongPress={() => setMenu(w)}
                style={({ pressed }) => [
                  styles.row,
                  (pressed || on) && { backgroundColor: c.selected },
                ]}
              >
                <View style={styles.flag}>
                  <Icon
                    name="flag"
                    size={19}
                    color={w.away ? c.textTertiary : c.textSecondary}
                  />
                </View>
                <View style={styles.grow}>
                  <Text
                    numberOfLines={2}
                    style={[
                      styles.name,
                      { color: w.away ? c.textTertiary : c.text },
                    ]}
                  >
                    {w.title}
                  </Text>
                  <Text
                    numberOfLines={2}
                    style={[styles.small, { color: c.textTertiary }]}
                  >
                    {note}
                  </Text>
                </View>
                <UnreadCount n={unread} />
                {archived ? (
                  <Text style={[styles.small, { color: c.textTertiary }]}>
                    {relativeTime(w.archived_at ?? w.active_at, now)}
                  </Text>
                ) : mark === 'you' ? (
                  <AwaitingDot />
                ) : (
                  mark === 'goes' && <Spinner />
                )}
              </Pressable>
            </RightClick>
          </View>
        );
      })}
      {(side.more > 0 || (all && list.length > WORKS_FIRST)) && (
        <Fold
          mark={side.yours ? <AwaitingDot /> : undefined}
          label={side.more > 0 ? moreWorks(side.more) : '收起'}
          open={all}
          onPress={() => setAll(!all)}
        />
      )}
      {notes.map((n) => (
        <Text
          key={n}
          style={[styles.small, styles.said, { color: c.textTertiary }]}
        >
          {n}
        </Text>
      ))}
      {menu && <WorkMenu w={menu} onClose={() => setMenu(null)} />}
      {peeked && (
        <WorkSheet
          w={peeked}
          note={talkAway(peeked, { deviceName, online: deviceOnline })}
          onClose={() => setPeek('')}
        />
      )}
    </View>
  );
}

const asRow = (task: DeviceTask) => ({
  task,
  offline: false,
  time: task.updated_at,
});

// WorkMenu is what can be done with a work, from a list and from its page.
export function WorkMenu(props: {
  w: HereWork;
  // The boss's own conversation, where the menu is to lead there.
  onBoss?(): void;
  onClose(): void;
}) {
  const { onClose, onBoss } = props;
  const ask = useAsk();
  const { works } = useTaskStore();
  // As it is now: a change names the version it was made on.
  const w =
    [...works.list, ...works.archived].find((x) => x.key === props.w.key) ??
    props.w;
  const boss = useWorkBoss()(w);
  const [at, setAt] = useState<'rename' | 'archive'>();
  const why = w.away ? '设备离线' : undefined;
  if (at === 'archive') return <ArchiveWork w={w} onClose={onClose} />;
  if (at === 'rename')
    return (
      <TextPrompt
        title="重命名工作"
        label="工作名称"
        initial={w.title}
        onSave={async (raw) => {
          const t = checkTitle(raw);
          if ('error' in t) return t.error;
          const r = await ask<Work>(
            routes.changeWork(w.device, w.id, {
              version: w.version,
              title: t.title,
            }),
          );
          if (r.ok) works.put(w.device, r.data);
          else works.again(w.device);
          return r.ok ? null : r.error;
        }}
        onClose={onClose}
      />
    );
  return (
    <Sheet label={`${w.title} 的操作`} onClose={onClose}>
      {onBoss && (
        <SheetItem
          label={`回${boss.name}的主对话`}
          icon="message"
          onPress={() => {
            onClose();
            onBoss();
          }}
        />
      )}
      {!w.archived_at && (
        <>
          <SheetItem
            label="重命名"
            icon="pen"
            why={why}
            disabled={w.away}
            onPress={() => setAt('rename')}
          />
          <SheetItem
            label="归档"
            icon="archive"
            note="先查一遍有没有没合的改动"
            why={why}
            disabled={w.away}
            leads
            onPress={() => setAt('archive')}
          />
        </>
      )}
      <SheetItem
        label="复制文件夹路径"
        icon="copy"
        onPress={() => {
          onClose();
          void copy(w.root);
        }}
      />
    </Sheet>
  );
}

// WorkButton leads to the tasks and projects of a work, and says that something there waits for the user.
export function WorkButton(props: {
  w: HereWork;
  // The user says what is still wrong, in the conversation.
  onWrite(): void;
}) {
  const c = usePalette();
  const { w } = props;
  const { deviceOnline } = useTaskStore();
  const [open, setOpen] = useState(false);
  const calls = callsIn(w);
  return (
    <>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={
          calls ? `工作区，${shortOf(w, pieceRows(w, deviceOnline))}` : '工作区'
        }
        hitSlop={4}
        onPress={() => setOpen(true)}
        style={({ pressed }) => [
          styles.call,
          { backgroundColor: c.fill, opacity: pressed ? 0.6 : 1 },
        ]}
      >
        {calls && <AwaitingDot />}
        <Text style={[styles.callText, { color: c.text }]}>工作区</Text>
      </Pressable>
      {open && (
        <WorkSheet
          w={w}
          onWrite={() => {
            setOpen(false);
            props.onWrite();
          }}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  );
}

// WorkSheet is how a work stands, its tasks, its projects and what was settled.
function WorkSheet(props: {
  w: HereWork;
  // Why there is no way to its conversation.
  note?: string;
  // The user says what is still wrong, in the conversation where there is one.
  onWrite?(): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { w, onClose } = props;
  const { deviceName, deviceOnline } = useTaskStore();
  const boss = useWorkBoss()(w);
  const end = useEndWork();
  const ask = useAsk();
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [archiving, setArchiving] = useState(false);
  const flip = (k: string) =>
    setUnfolded((s) => {
      const next = new Set(s);
      if (!next.delete(k)) next.add(k);
      return next;
    });
  const rows = pieceRows(w, deviceOnline);
  const sum = workSum(w, rows, { boss, deviceName });
  const tasks = foldPieces(rows);
  const folders = foldPlaces(placeRows(w, rows), PLACES);
  const steps = stepsIn(sum.ready);
  const quiet = { color: c.textTertiary };
  const go = (r: PieceRow) => {
    const { task, thing } = r.piece;
    onClose();
    if (thing && r.opens === 'thing')
      router.push(thingHref(thing.device, thing.id));
    else if (task) router.push(taskHref(task.device, task.id, 'asked'));
  };
  const piece = (r: PieceRow) => {
    const { task, thing } = r.piece;
    return (
      <Piece
        key={r.key}
        r={r}
        onPress={() => go(r)}
        onSettle={
          r.settles === 'archive' && task
            ? async () => {
                const got = await ask(
                  routes.setArchived(task.device, task.id, true),
                );
                setError(got.ok ? '' : `没能归档：${got.error}`);
              }
            : r.settles === 'board' && thing
              ? () => {
                  onClose();
                  router.push(thingHref(thing.device, thing.id));
                }
              : undefined
        }
      />
    );
  };
  const place = (r: PlaceRow) => (
    <Folder
      key={r.place.id}
      r={r}
      w={w}
      open={unfolded.has(r.place.id)}
      onFlip={() => flip(r.place.id)}
      onClose={onClose}
    />
  );
  if (archiving) return <ArchiveWork w={w} onClose={onClose} />;
  return (
    <Sheet
      label="工作区"
      onClose={onClose}
      foot={
        // Why something was not done stays, also when that can no longer be done.
        (sum.acts.length > 0 || error !== '') && (
          <View style={styles.acts}>
            <SheetError>{error}</SheetError>
            <View style={styles.pair}>
              {sum.acts.map((a) => (
                <Button
                  key={a}
                  label={workActs[a]}
                  primary={a === 'fine'}
                  busy={busy && a === 'fine'}
                  disabled={busy}
                  style={styles.grow}
                  onPress={() => {
                    if (a === 'back') return props.onWrite?.();
                    if (a === 'archive') return setArchiving(true);
                    setBusy(true);
                    setError('');
                    void end(w).then((why) => {
                      setBusy(false);
                      setError(why ?? '');
                    });
                  }}
                />
              ))}
            </View>
          </View>
        )
      }
    >
      <Text
        accessibilityRole="header"
        style={[styles.title, { color: c.text }]}
      >
        {sum.title}
      </Text>
      {!!props.note && <Text style={[styles.sub, quiet]}>{props.note}</Text>}
      {(!!sum.sub || steps.length > 0) && (
        <Text style={[styles.sub, quiet]}>
          {sum.sub ?? `一共 ${steps.length} 步`}
        </Text>
      )}
      {steps.length > 0
        ? steps.map((s, i) => (
            <View key={s} style={styles.step}>
              <Text style={[styles.text, quiet]}>{i + 1}.</Text>
              <Text style={[styles.text, styles.grow, { color: c.text }]}>
                {s}
              </Text>
            </View>
          ))
        : !!sum.ready && <Markdown text={sum.ready} />}
      {rows.length > 0 && (
        <View accessibilityLabel="任务">
          <Head
            right={
              tasks.folds.length > 0 && rows.length > WORK_FIRST
                ? `${rows.length} 个`
                : undefined
            }
          >
            任务
          </Head>
          {tasks.shown.map(piece)}
          {tasks.folds.map((f) => {
            if (f.rows.length === 1) return piece(f.rows[0]);
            const key = `t:${f.look}`;
            return (
              <View key={key}>
                <Fold
                  mark={f.look && <PieceMark look={f.look} />}
                  label={f.text}
                  open={unfolded.has(key)}
                  onPress={() => flip(key)}
                />
                {unfolded.has(key) && f.rows.map(piece)}
              </View>
            );
          })}
        </View>
      )}
      {!w.archived_at && w.places.length > 0 && (
        <View accessibilityLabel="项目">
          <Head right={deviceName(w.device)}>项目</Head>
          {folders.shown.map(place)}
          {folders.folds.map((f) => (
            <View key="rest">
              <Fold
                label={f.text}
                open={unfolded.has('places')}
                onPress={() => flip('places')}
              />
              {unfolded.has('places') && f.rows.map(place)}
            </View>
          ))}
        </View>
      )}
      {!!w.archived_at && !!w.left?.length && (
        <View accessibilityLabel="留下的文件夹">
          <Head right={deviceName(w.device)}>留下的文件夹</Head>
          {w.left.map((f) => (
            <View key={f.place_id} style={styles.left}>
              <View style={styles.mark}>
                <LookMark look="bad" />
              </View>
              <View style={styles.grow}>
                <Text style={[styles.text, { color: c.text }]}>{f.name}</Text>
                <Text style={[styles.small, { color: c.textError }]}>
                  {f.why}
                </Text>
                {!!f.dir && <FolderPath dir={f.dir} />}
              </View>
            </View>
          ))}
        </View>
      )}
      <Recorded w={w} />
    </Sheet>
  );
}

function Head(props: { right?: string; children: string }) {
  const c = usePalette();
  return (
    <View style={styles.head}>
      <Text
        accessibilityRole="header"
        style={[styles.small, styles.grow, { color: c.textTertiary }]}
      >
        {props.children}
      </Text>
      {!!props.right && (
        <Text style={[styles.small, { color: c.textTertiary }]}>
          {props.right}
        </Text>
      )}
    </View>
  );
}

function Fold(props: {
  mark?: ReactNode;
  label: string;
  open: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ expanded: props.open }}
      onPress={props.onPress}
      style={({ pressed }) => [styles.line, { opacity: pressed ? 0.5 : 1 }]}
    >
      <View style={styles.mark}>{props.mark}</View>
      <Text style={[styles.text, styles.grow, { color: c.textSecondary }]}>
        {props.label}
      </Text>
      <View style={props.open && styles.over}>
        <Icon name="chevron-down" size={16} color={c.textTertiary} />
      </View>
    </Pressable>
  );
}

function Piece(props: {
  r: PieceRow;
  onPress(): void;
  // Leads to where it can also be said that it is not to be done.
  onSettle?(): unknown;
}) {
  const { r, onPress, onSettle } = props;
  const c = usePalette();
  const waits = useWaited(r.wait);
  const note = r.note || waits;
  const row = (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={[
        r.name,
        looks[r.look],
        note,
        r.hint ?? r.aside,
        r.place && `改 ${r.place.name}`,
      ]
        .filter(Boolean)
        .join('，')}
      disabled={!r.piece.task && !r.piece.thing}
      onPress={onPress}
      style={({ pressed }) => [styles.line, { opacity: pressed ? 0.5 : 1 }]}
    >
      <PieceMark look={r.look} />
      <View style={styles.grow}>
        <Text style={[styles.text, { color: c.text }]}>{r.name}</Text>
        {!!note && (
          <Text
            numberOfLines={2}
            style={[
              styles.small,
              { color: r.look === 'bad' ? c.textError : c.textTertiary },
            ]}
          >
            {note}
          </Text>
        )}
      </View>
      {!!r.aside && (
        <Text style={[styles.small, { color: c.textTertiary }]}>{r.aside}</Text>
      )}
      {r.place && <ProjectIcon name={r.place.name} size={18} />}
    </Pressable>
  );
  return onSettle ? (
    <View>
      {row}
      <View style={styles.settle}>
        <TextButton
          label={settleText[r.settles ?? 'board'].label}
          quiet
          onPress={() => void onSettle()}
        />
      </View>
    </View>
  ) : (
    row
  );
}

const looks: Partial<Record<PieceLook, string>> = {
  goes: '在做',
  waits: '在做',
  done: '做好了',
  lined: '还没开始',
  away: '设备离线',
};

function HowTag({ how }: { how: WorkHow }) {
  const c = usePalette();
  const { name, tag } = howOf({ how });
  return (
    <Text style={[styles.small, { color: c.textSecondary }]}>
      {name} <Text style={[styles.tag, { color: c.textTertiary }]}>{tag}</Text>
    </Text>
  );
}

const PlaceIcon = ({ p, size }: { p: WorkPlace; size: number }) => {
  const c = usePalette();
  return (
    <View style={styles.mark}>
      {p.how === 'look' ? (
        <Icon name="eye" size={18} color={c.textTertiary} />
      ) : (
        <ProjectIcon name={p.name} size={size} />
      )}
    </View>
  );
};

function Folder(props: {
  r: PlaceRow;
  w: HereWork;
  open: boolean;
  onFlip(): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { split, task: shown } = usePanes();
  const { r, w, open } = props;
  const { place, last } = r;
  const look = place.how === 'look';
  const review = () => {
    if (!last) return;
    props.onClose();
    const to = taskHref(last.device, last.id);
    const href = { ...to, params: { ...to.params, panel: 'review' } };
    if (split && shown !== undefined) router.replace(href);
    else router.push(href);
  };
  const said = [styles.small, { color: c.textSecondary }];
  return (
    <>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`${place.name}，${r.note}`}
        accessibilityState={{ expanded: open }}
        onPress={props.onFlip}
        style={({ pressed }) => [styles.line, { opacity: pressed ? 0.5 : 1 }]}
      >
        <PlaceIcon p={place} size={20} />
        <Text
          style={[
            styles.text,
            styles.grow,
            !look && styles.strong,
            { color: look ? c.textSecondary : c.text },
          ]}
        >
          {place.name}
        </Text>
        <Text
          style={[
            styles.small,
            { color: r.bad ? c.textError : c.textTertiary },
          ]}
        >
          {r.note}
        </Text>
      </Pressable>
      {open && (
        <View style={styles.inside}>
          <HowTag how={place.how} />
          {!!place.branch && <Text style={said}>分支 {place.branch}</Text>}
          {r.bad && !!r.why && (
            <Text style={[styles.small, { color: c.textError }]}>{r.why}</Text>
          )}
          {!r.bad && !look && !!howNote(place) && (
            <Text style={said}>{howNote(place)}</Text>
          )}
          <FolderPath
            dir={place.dir}
            onReview={!look && last && !w.away ? review : undefined}
          />
        </View>
      )}
    </>
  );
}

function FolderPath(props: { dir: string; onReview?(): void }) {
  const c = usePalette();
  return (
    <>
      <Text selectable style={[styles.path, { color: c.textTertiary }]}>
        {props.dir}
      </Text>
      <View style={styles.links}>
        <TextButton label="复制路径" onPress={() => void copy(props.dir)} />
        {props.onReview && (
          <TextButton label="看改动" onPress={props.onReview} />
        )}
      </View>
    </>
  );
}

// Recorded is what the work is to come to, what the user settled and in which order it is to be merged.
function Recorded({ w }: { w: HereWork }) {
  const c = usePalette();
  const { fontScale } = useWindowDimensions();
  const [all, setAll] = useState(false);
  const { goal } = w.record;
  const { last, before } = decidedOf(w);
  const order = orderText(w);
  if (!goal && !order && last.length === 0) return null;
  const part = (name: string, said: ReactNode) => (
    <View style={styles.rec}>
      <Text
        style={[
          styles.recName,
          { width: NAMES * Math.max(1, fontScale), color: c.textTertiary },
        ]}
      >
        {name}
      </Text>
      <View style={styles.grow}>{said}</View>
    </View>
  );
  const text = (s: string) => (
    <Text style={[styles.recText, { color: c.text }]}>{s}</Text>
  );
  return (
    <View accessibilityLabel="记录">
      <Head>记录</Head>
      {!!goal && part('要做成', text(goal))}
      {last.length > 0 &&
        part(
          '你定过',
          (all ? [...before, ...last] : last).map((d) => (
            <Settled key={d.at + d.text} d={d} />
          )),
        )}
      {!!order && part('先后', text(order))}
      {before.length > 0 && (
        <Fold
          label={all ? '收起更早定过的' : `更早定过的 ${before.length} 条`}
          open={all}
          onPress={() => setAll(!all)}
        />
      )}
    </View>
  );
}

// Settled is one such thing in two lines at most; a tap has all of it, with the user's own words.
function Settled({ d }: { d: WorkDecided }) {
  const c = usePalette();
  const now = useNow();
  const [open, setOpen] = useState(false);
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ expanded: open }}
      onPress={() => setOpen(!open)}
      style={styles.dec}
    >
      <Text
        numberOfLines={open ? undefined : 2}
        style={[styles.recText, { color: c.text }]}
      >
        {d.text}
      </Text>
      {open && (
        <Text style={[styles.small, { color: c.textTertiary }]}>
          {d.said ? `你说“${d.said}”` : '由总管记下'}，{clockTime(d.at, now)}
        </Text>
      )}
    </Pressable>
  );
}

// WorkMade is what the conversation of the boss says of a work: a card with the way there while it goes on.
export function WorkMade(props: {
  n: WorkNote;
  device: string;
  // The conversation it stands in, which needs no way to itself.
  here?: string;
}) {
  const { n, device } = props;
  const c = usePalette();
  const { devices, deviceName, deviceOnline, state, works } = useTaskStore();
  const [peek, setPeek] = useState(false);
  const [more, setMore] = useState<ReadonlySet<string>>(new Set());
  const w = works.list.find((x) => x.id === n.id);
  const quiet = { color: c.textTertiary };
  if (n.did !== 'made' || !w) {
    const talk =
      n.talk_id === props.here
        ? undefined
        : Object.values(state.tasks).find((t) => t.id === n.talk_id);
    const at = devices?.find(
      (d) => d.info.device_id === (n.device_id ?? device),
    );
    const old = !w && n.did === 'made' && !!at && !at.info.keeps_works;
    return (
      <View style={styles.made1}>
        <Text style={[styles.small, styles.mid, quiet]}>
          {noteLine(n)}
          {old && `。「${at.info.name}」上的 Rift 要更新，才能看这个工作`}
        </Text>
        {talk && (
          <TextButton
            label="看对话"
            quiet
            onPress={() => router.push(taskHref(talk.device, talk.id))}
          />
        )}
      </View>
    );
  }
  const changes = w.places.filter((p) => p.how !== 'look');
  const only = w.places.filter((p) => p.how === 'look');
  const few = w.places.length <= WORK_FIRST;
  const edge = { borderTopColor: c.separator };
  const row = (p: WorkPlace) => (
    <View key={p.id} style={[styles.madeRow, edge]}>
      <PlaceIcon p={p} size={18} />
      <Text style={[styles.text, styles.grow, { color: c.text }]}>
        {p.name}
      </Text>
      <HowTag how={p.how} />
    </View>
  );
  const fold = (key: string, label: string, rows: WorkPlace[]) =>
    rows.length === 1 ? (
      row(rows[0])
    ) : rows.length ? (
      <View key={key} style={[styles.madeFold, edge]}>
        <Fold
          label={label}
          open={more.has(key)}
          onPress={() =>
            setMore((s) => {
              const next = new Set(s);
              if (!next.delete(key)) next.add(key);
              return next;
            })
          }
        />
        {more.has(key) && rows.map(row)}
      </View>
    ) : null;
  const rest = few ? [] : changes.slice(WORK_FIRST);
  return (
    <View
      accessibilityLabel={`工作：${w.title}`}
      style={[
        styles.made,
        { backgroundColor: c.surface, borderColor: c.separator },
      ]}
    >
      <View style={styles.madeHead}>
        <Text style={[styles.name, { color: c.text }]}>{w.title}</Text>
        {!!w.record.goal && (
          <Text style={[styles.sub, { color: c.textSecondary }]}>
            {w.record.goal}
          </Text>
        )}
        <Text style={[styles.small, quiet]}>
          在「{deviceName(w.device)}」上
        </Text>
      </View>
      {(few ? w.places : changes.slice(0, WORK_FIRST)).map(row)}
      {fold('changes', `还有 ${rest.length} 个要改的`, rest)}
      {!few && fold('looks', `${only.length} 个只看的`, only)}
      <View style={[styles.madeFoot, edge]}>
        <Button
          label="打开这个工作"
          primary
          onPress={() => (w.talkTask ? openWork(w) : setPeek(true))}
        />
      </View>
      {peek && (
        <WorkSheet
          w={w}
          note={talkAway(w, { deviceName, online: deviceOnline })}
          onClose={() => setPeek(false)}
        />
      )}
    </View>
  );
}

// HeldDock is above the message box while a task stands still half way with a folder others wait for.
export function HeldDock(props: {
  tasks: DeviceTask[];
  // The conversation is that of the task itself.
  own?: boolean;
  disabled: boolean;
}) {
  const c = usePalette();
  const large = useWindowDimensions().fontScale >= LARGE;
  const wide = large ? undefined : styles.grow;
  const ask = useAsk();
  const { works } = useTaskStore();
  const [busy, setBusy] = useState('');
  const [failed, setFailed] = useState<Record<string, string>>({});
  const name = (t: DeviceTask) =>
    works.list.flatMap((w) => w.pieces).find((p) => p.task_id === t.id)
      ?.title || t.title;
  return props.tasks
    .filter((t) => keepsOthers(t) > 0)
    .map((t) => (
      <View
        key={t.key}
        accessibilityLabel={`${name(t)}停在半路`}
        style={[
          styles.dock,
          { backgroundColor: c.surface, boxShadow: shadow.card },
        ]}
      >
        <View style={styles.dockHead}>
          <AwaitingDot />
          <Text style={[styles.name, styles.grow, { color: c.text }]}>
            {props.own ? '后面的在等它' : name(t)}
          </Text>
        </View>
        <Text
          accessibilityRole={failed[t.key] ? 'alert' : undefined}
          style={[
            styles.sub,
            { color: failed[t.key] ? c.textError : c.textTertiary },
          ]}
        >
          {failed[t.key] || keepsText(t)}
        </Text>
        <View testID="held-acts" style={[styles.pair, large && styles.stack]}>
          {!props.own && (
            <Button
              label="去看看"
              style={wide}
              onPress={() => router.push(taskHref(t.device, t.id, 'asked'))}
            />
          )}
          <Button
            label={LET_OTHERS}
            busy={busy === t.key}
            disabled={props.disabled}
            style={wide}
            onPress={() => {
              setBusy(t.key);
              void ask(routes.letOthers(t.device, t.id)).then((r) => {
                setFailed((f) => ({ ...f, [t.key]: r.ok ? '' : r.error }));
                setBusy('');
              });
            }}
          />
        </View>
      </View>
    ));
}

// WaitsForFolder says above what is queued for a task why it is not sent yet, with the way to the one it waits for.
export function WaitsForFolder({ task }: { task: DeviceTask }) {
  const c = usePalette();
  const { state } = useTaskStore();
  const w = task.waits_for;
  if (!w) return null;
  const other = Object.values(state.tasks).find((t) => t.id === w.task_id);
  return (
    <View style={styles.waits}>
      <Text style={[styles.small, styles.grow, { color: c.textTertiary }]}>
        {heldText(w)}。
      </Text>
      {w.halfway && other && (
        <TextButton
          label="去看看"
          onPress={() => router.push(taskHref(other.device, other.id, 'asked'))}
        />
      )}
    </View>
  );
}

// WorkRow and WorkCard are a whole work among the things on the board; they lead to its conversation.
export function WorkRow({ w, where }: { w: HereWork; where: string }) {
  const c = usePalette();
  const { deviceOnline } = useTaskStore();
  const mark = markOfWork(w);
  const { open, sheet } = useOpenWork(w);
  const note = [
    where && `在「${where}」上`,
    `工作，${shortOf(w, pieceRows(w, deviceOnline))}`,
  ]
    .filter(Boolean)
    .join('，');
  const row = (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`${w.title}，${note}`}
      onPress={() => open()}
      style={({ pressed }) => [
        styles.boardRow,
        pressed && { backgroundColor: c.selected },
      ]}
    >
      <View style={styles.boardMark}>
        {mark === 'you' ? (
          <AwaitingDot />
        ) : mark === 'goes' ? (
          <Spinner size={16} />
        ) : (
          <Icon name="flag" size={16} color={c.textTertiary} />
        )}
      </View>
      <View style={styles.grow}>
        <Text
          style={[
            styles.boardTitle,
            { color: w.away ? c.textSecondary : c.text },
          ]}
        >
          {w.title}
        </Text>
        <Text
          numberOfLines={2}
          style={[styles.small, { color: c.textTertiary }]}
        >
          {note}
        </Text>
      </View>
    </Pressable>
  );
  return (
    <>
      {row}
      {sheet}
    </>
  );
}

// openWork leads to the conversation of a work; write has the user write there at once.
function openWork(w: HereWork, write = false) {
  const t = w.talkTask;
  if (!t) return;
  if (write) keep(WRITE, t.key);
  router.push(taskHref(t.device, t.id));
}

export function WorkCard(props: {
  w: HereWork;
  where: string;
  now: Date;
  // Has what stopped go on.
  onGoOn(a: Extract<CardAct, { act: 'goOn' }>): void;
  // Says on the page why something was not done: read again, the card may stand in another place.
  onError(why: string): void;
}) {
  const c = usePalette();
  const { w, onError } = props;
  const { deviceOnline } = useTaskStore();
  const boss = useWorkBoss()(w);
  const end = useEndWork();
  const { open, sheet } = useOpenWork(w);
  const [busy, setBusy] = useState(false);
  const card = workCard(w, { online: deviceOnline });
  const run = (a: CardAct) => {
    onError('');
    switch (a.act) {
      case 'fine':
        setBusy(true);
        return void end(w).then((why) => {
          setBusy(false);
          onError(why ?? '');
        });
      case 'back':
        return open(true);
      case 'open':
        return open();
      case 'thing':
        return (
          a.piece.thing &&
          router.push(thingHref(a.piece.thing.device, a.piece.thing.id))
        );
      case 'goOn':
        return props.onGoOn(a);
      case 'see':
        return (
          a.piece.task &&
          router.push(taskHref(a.piece.task.device, a.piece.task.id, 'asked'))
        );
    }
  };
  const quiet = { color: c.textTertiary };
  return (
    <View
      style={[
        styles.card,
        w.away
          ? { borderColor: c.separator, borderWidth: 1 }
          : { backgroundColor: c.surface, boxShadow: shadow.token },
      ]}
    >
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={[w.title, card.text].filter(Boolean).join('，')}
        onPress={() => open()}
      >
        <Text style={[styles.name, { color: c.text }]}>{w.title}</Text>
        {!!card.text && (
          <Text
            numberOfLines={3}
            style={[styles.sub, { color: c.textSecondary }]}
          >
            {card.text}
          </Text>
        )}
      </Pressable>
      <View>
        {card.rows.map((r) => (
          <View
            key={r.key}
            accessible
            accessibilityLabel={`${r.name}，${r.note}`}
            style={[styles.cardRow, { borderTopColor: c.separator }]}
          >
            <PieceMark look={r.look} />
            <Text
              numberOfLines={1}
              style={[styles.text, styles.cardName, { color: c.text }]}
            >
              {r.name}
            </Text>
            <Text
              numberOfLines={1}
              style={[
                styles.small,
                styles.cardNote,
                { color: r.bad ? c.textError : c.textTertiary },
              ]}
            >
              {r.note}
            </Text>
          </View>
        ))}
        {card.more && (
          <View style={styles.cardMore}>
            {card.more.yours && <AwaitingDot />}
            <Text style={[styles.small, styles.grow, quiet]}>
              {card.more.text}
              {!!card.more.bad && (
                <Text style={{ color: c.textError }}>{card.more.bad}</Text>
              )}
              {!!card.more.bad && !!card.more.rest && '，'}
              {card.more.rest}
            </Text>
          </View>
        )}
      </View>
      {sheet}
      {card.acts.length > 0 && !boss.off && (
        <View style={styles.cardActs}>
          {card.acts.map((a, i) => (
            <Button
              key={a.act}
              label={a.label}
              primary={i === 0}
              disabled={busy}
              style={styles.cardAct}
              onPress={() => run(a)}
            />
          ))}
        </View>
      )}
      <Text style={[styles.small, quiet]}>
        {[
          card.foot,
          props.where,
          w.away && '离线',
          relativeTime(w.active_at, props.now),
        ]
          .filter(Boolean)
          .join(' · ')}
      </Text>
    </View>
  );
}

// ArchiveWork says what would become of each folder before a work is put away.
function ArchiveWork({ w, onClose }: { w: HereWork; onClose(): void }) {
  const c = usePalette();
  const ask = useAsk();
  const { works } = useTaskStore();
  const [told, setTold] = useState<ArchiveWorkResponse | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set());
  const { device, id, version } = w;
  useEffect(() => {
    let live = true;
    void ask<ArchiveWorkResponse>(routes.archiveWork(device, id, version)).then(
      (r) => {
        if (!live) return;
        setTold(r.ok ? r.data : null);
        setError(r.ok ? '' : r.error);
      },
    );
    return () => {
      live = false;
    };
  }, [ask, device, id, version]);
  const text = archiveText(w, told?.fates ?? []);
  const { shown, folds } = foldFates(
    (told?.fates ?? []).map((f) =>
      fateRow(f, (t) => w.pieces.find((p) => p.task_id === t)?.title),
    ),
  );
  const mark = (kind: FateRow['kind']) => (
    <View style={styles.mark}>
      {kind === 'link' ? (
        <Icon name="eye" size={18} color={c.textTertiary} />
      ) : (
        <LookMark look={kind === 'stays' ? 'bad' : 'done'} />
      )}
    </View>
  );
  const row = (r: FateRow) => (
    <View key={r.key} accessible style={styles.fate}>
      {mark(r.kind)}
      <View style={styles.grow}>
        <Text style={[styles.text, { color: c.text }]}>{r.name}</Text>
        <Text
          style={[
            styles.small,
            { color: r.kind === 'stays' ? c.textError : c.textTertiary },
          ]}
        >
          {r.note}
        </Text>
      </View>
    </View>
  );
  const can = !!told && !told.busy;
  const confirm = async () => {
    if (!told) return;
    setBusy(true);
    // What was looked at is what is agreed to: when it changed since, riftd refuses.
    const r = await ask<ArchiveWorkResponse>(
      routes.archiveWork(device, id, told.work.version, true),
    );
    setBusy(false);
    if (!r.ok || r.data.busy)
      return setError(r.ok ? (r.data.busy ?? '') : r.error);
    works.put(device, r.data.work);
    works.loadArchived();
    onClose();
  };
  return (
    <Sheet
      label={text.title}
      title={text.title}
      onClose={onClose}
      foot={
        <View style={styles.acts}>
          <SheetError>{error}</SheetError>
          {can && (
            <Button
              label={text.confirm}
              primary
              busy={busy}
              onPress={() => void confirm()}
            />
          )}
          <Button
            label={can || (!told && !error) ? text.cancel : '知道了'}
            onPress={onClose}
          />
        </View>
      }
    >
      {!told && !error ? (
        <View style={styles.checking}>
          <Spinner />
          <Text style={[styles.text, { color: c.textSecondary }]}>
            正在查每个文件夹里有没有没合的改动…
          </Text>
        </View>
      ) : (
        <Text style={[styles.text, { color: c.textSecondary }]}>
          {told
            ? told.busy || text.body
            : '没能查清里面有没有没合的改动，先不归档。'}
        </Text>
      )}
      {can && shown.length + folds.length > 0 && (
        <View style={[styles.fates, { backgroundColor: c.fill }]}>
          {shown.map(row)}
          {folds.map((f) => (
            <View key={f.kind}>
              <Fold
                mark={mark(f.kind)}
                label={f.text}
                open={unfolded.has(f.kind)}
                onPress={() =>
                  setUnfolded((s) => {
                    const next = new Set(s);
                    if (!next.delete(f.kind)) next.add(f.kind);
                    return next;
                  })
                }
              />
              {unfolded.has(f.kind) && f.rows.map(row)}
            </View>
          ))}
        </View>
      )}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  part: { marginTop: space.lg },
  grow: { flex: 1, minWidth: 0 },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 60,
    paddingVertical: 10,
  },
  flag: { alignSelf: 'flex-start', width: 22, paddingTop: 2 },
  name: { fontSize: 16, lineHeight: 23, fontWeight: '600' },
  small: { fontSize: 13, lineHeight: 18 },
  sub: { fontSize: 14, lineHeight: 20 },
  text: { fontSize: 15, lineHeight: 21 },
  strong: { fontWeight: '600' },
  said: { paddingVertical: space.sm },
  call: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    minHeight: 36,
    paddingHorizontal: space.md,
    borderRadius: radius.control,
  },
  callText: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  title: { fontSize: 19, lineHeight: 27, fontWeight: '700' },
  step: { flexDirection: 'row', gap: space.sm, paddingVertical: 3 },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    paddingTop: 14,
    paddingBottom: 2,
  },
  line: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 44,
    paddingVertical: 5,
  },
  mark: { width: 20, alignItems: 'center', justifyContent: 'center' },
  over: { transform: [{ rotate: '180deg' }] },
  dash: {
    width: 13,
    height: 13,
    borderWidth: 1.5,
    borderStyle: 'dashed',
    borderRadius: 7,
  },
  inside: { gap: 2, paddingLeft: 30, paddingBottom: space.sm },
  tag: { fontFamily: 'monospace', fontSize: 11 },
  path: { fontFamily: 'monospace', fontSize: 13, lineHeight: 19 },
  links: { flexDirection: 'row', marginLeft: -space.md },
  settle: { flexDirection: 'row', paddingLeft: 30 - space.md },
  left: { flexDirection: 'row', gap: 10, paddingVertical: space.xs },
  rec: { flexDirection: 'row', gap: space.md, paddingVertical: 4 },
  recName: { fontSize: 14, lineHeight: 21 },
  recText: { fontSize: 14, lineHeight: 21 },
  dec: { paddingBottom: 4 },
  acts: { gap: space.sm, paddingTop: space.md },
  pair: { flexDirection: 'row', gap: space.sm },
  stack: { flexDirection: 'column' },
  made: {
    marginVertical: space.xs,
    borderWidth: 1,
    borderRadius: 18,
    overflow: 'hidden',
  },
  made1: { alignItems: 'center' },
  mid: { textAlign: 'center' },
  madeHead: {
    gap: 2,
    paddingHorizontal: 15,
    paddingTop: 13,
    paddingBottom: 10,
  },
  madeRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 46,
    paddingHorizontal: 14,
    paddingVertical: space.sm,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  madeFold: { paddingHorizontal: 14, borderTopWidth: StyleSheet.hairlineWidth },
  madeFoot: {
    flexDirection: 'row',
    paddingHorizontal: 15,
    paddingVertical: 13,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  dock: {
    gap: space.sm,
    marginHorizontal: space.lg,
    marginTop: space.xs,
    marginBottom: space.sm,
    padding: space.lg,
    borderRadius: radius.card,
  },
  dockHead: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  waits: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    paddingHorizontal: 20,
    paddingVertical: space.xs,
  },
  boardRow: {
    flexDirection: 'row',
    gap: space.md,
    paddingVertical: 10,
    marginHorizontal: -space.sm,
    paddingHorizontal: space.sm,
    borderRadius: radius.control,
  },
  boardMark: {
    width: 20,
    height: 23,
    alignItems: 'center',
    justifyContent: 'center',
  },
  boardTitle: { fontSize: 16, lineHeight: 23, fontWeight: '500' },
  card: {
    gap: space.md,
    marginBottom: space.md,
    padding: space.lg,
    borderRadius: radius.card,
  },
  cardRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 40,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  cardName: { flexShrink: 1, maxWidth: '55%' },
  cardNote: { flex: 1, textAlign: 'right' },
  cardMore: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 32,
  },
  cardActs: { flexDirection: 'row', flexWrap: 'wrap', gap: space.sm },
  cardAct: { flexGrow: 1 },
  checking: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  fates: {
    marginTop: space.md,
    paddingHorizontal: 14,
    paddingVertical: space.xs,
    borderRadius: radius.container,
  },
  fate: {
    flexDirection: 'row',
    gap: 10,
    paddingVertical: space.sm,
  },
});
