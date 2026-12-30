import {
  type BoardAct,
  awayToEnd,
  changeFor,
  type EndAct,
  endActs,
  endedText,
  endOf,
  GO_ON,
  needsSetup,
  notEnded,
  placeOf,
  startPrompt,
  type Thing,
} from '@shared/board';
import { wentAway } from '@shared/boardaway';
import { routes } from '@shared/routes';
import type { Todo } from '@shared/types';
import { router } from 'expo-router';
import { useCallback, useRef, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { Small } from '@/components/cut-off';
import { Icon } from '@/components/icon';
import { blank, FORM, type Form } from '@/components/new-task';
import { Field } from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { Pick } from '@/components/settings/pick';
import { Spinner } from '@/components/spinner';
import { useWaits, WaitMark } from '@/components/waits';
import { keep } from '@/rift/kept';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Mark says at a glance how a thing stands.
export function Mark({ t }: { t: Thing }) {
  const c = usePalette();
  const place = placeOf(t);
  const wait = useWaits().of(t);
  return (
    <View style={styles.mark}>
      {t.off && !t.ended ? (
        <View style={[styles.hollow, { borderColor: c.borderStrong }]} />
      ) : place === 'you' ? (
        <AwaitingDot />
      ) : wait ? (
        <WaitMark />
      ) : place === 'now' ? (
        <Spinner size={16} />
      ) : place === 'finished' ? (
        <Icon
          name={t.ended ? 'check' : 'check-ring'}
          size={17}
          color={t.ended ? c.textTertiary : c.textSecondary}
        />
      ) : place === 'next' || place === 'lined' ? (
        <View
          style={[
            styles.dash,
            t.moving && styles.ring,
            { borderColor: c.borderStrong },
          ]}
        />
      ) : place === 'later' ? (
        <View style={[styles.square, { backgroundColor: c.separator }]} />
      ) : (
        <Icon
          name={endIcons[endOf(t).how]}
          size={16}
          color={endOf(t).how === 'done' ? c.textDone : c.textTertiary}
        />
      )}
    </View>
  );
}

// useEnding ends what is finished without waiting for the check, or takes that back; error says why it could not
// (decision 0273).
export function useEnding(t: Thing | undefined) {
  const ask = useAsk();
  const { putTodo } = useTaskStore();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  // Two taps can come before the button is drawn as off.
  const at = useRef(false);
  const run = async (a: EndAct) => {
    const req = t && changeFor(t, a);
    if (!req || at.current) return;
    at.current = true;
    setBusy(true);
    const r = await ask<Todo>(routes.changeTodo(t.device, t.id, req));
    if (r.ok) putTodo(t.device, r.data, t);
    setError(r.ok ? '' : notEnded(a, r.error));
    setBusy(false);
    at.current = false;
  };
  return { busy, error, run };
}

// EndedNote stands on the page of a thing the user has just ended, with the way back.
export function EndedNote(props: {
  t: Thing;
  online: boolean;
  busy: boolean;
  onUndo(): void;
}) {
  const c = usePalette();
  return (
    <View style={[styles.over, { backgroundColor: c.fill }]}>
      <View style={styles.grow}>
        <Text style={[styles.overTitle, { color: c.text }]}>
          {endedText.title}
        </Text>
        <Text style={[styles.overNote, { color: c.textSecondary }]}>
          {props.online ? endedText.note : awayToEnd('next')}
        </Text>
      </View>
      {props.online && (
        <Small
          label={endActs.next.label}
          hint={props.t.title}
          undo
          disabled={props.busy}
          onPress={props.onUndo}
        />
      )}
    </View>
  );
}

const endIcons = {
  done: 'check',
  dropped: 'close',
  replaced: 'forward',
} as const;

const inDays = (days: number) => {
  const d = new Date();
  d.setDate(d.getDate() + days);
  const two = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
};

type Asking = { t: Thing; act: 'later' | 'drop' | 'back' | 'delete' };

// useBoardActs does what the user picks for a thing; dialog asks what is needed for it first, and error says why the
// last one did not work.
export function useBoardActs(onGone?: () => void) {
  const ask = useAsk();
  const [asking, setAsking] = useState<Asking | null>(null);
  const [text, setText] = useState('');
  const [day, setDay] = useState('');
  const [error, setError] = useState('');
  const { boards, deviceOnline, projects, putTodo } = useTaskStore();
  const run = useCallback(
    async (device: string, route: Parameters<typeof ask>[0]) => {
      const r = await ask<Todo | null>(route);
      setError(r.ok ? '' : r.error);
      // What was deleted comes with nothing.
      if (r.ok && r.data?.id) putTodo(device, r.data);
      return r.ok ? null : r.error;
    },
    [ask, putTodo],
  );
  // setup opens the new-task page to have a task do it as the user picks.
  const setup = (t: Thing) => {
    keep(FORM, {
      ...blank,
      prompt: startPrompt(t),
      device: t.device,
      workdir: t.project ?? '',
      touched: !!t.project,
      whom: '',
      todo: {
        id: t.id,
        device: t.device,
        about: t.place ?? projects[t.device]?.find((p) => p.path === t.project),
      },
    } satisfies Form);
    router.push('/new');
  };
  const starting = useRef(new Set<string>());
  const start = async (t: Thing) => {
    if (needsSetup(t)) return setup(t);
    if (starting.current.has(t.key)) return;
    starting.current.add(t.key);
    const r = await ask<Todo>(routes.startTodo(t.device, t.id, t.version));
    starting.current.delete(t.key);
    if (!r.ok && needsSetup(t, r.status)) return setup(t);
    setError(r.ok ? '' : r.error);
    if (r.ok) putTodo(t.device, r.data);
  };
  const act = (t: Thing, a: BoardAct) => {
    if (t.off) return;
    setError('');
    const req = changeFor(t, a);
    if (req) return void run(t.device, routes.changeTodo(t.device, t.id, req));
    switch (a) {
      case 'open':
        return t.task_id && router.push(taskHref(t.device, t.task_id, 'asked'));
      case 'start':
        return void start(t);
      case 'setup':
        return setup(t);
      case 'line':
        return void run(
          t.device,
          routes.moveTodo(t.device, t.id, { version: t.version, move: 'on' }),
        );
      case 'resume':
        return void run(t.device, routes.todoBack(t.device, t.id, GO_ON));
      case 'later':
      case 'drop':
      case 'back':
      case 'delete':
        setText(a === 'later' ? (t.note ?? '') : '');
        setDay(t.remind_at ?? '');
        return setAsking({ t, act: a });
    }
  };
  const says = asking && dialogs[asking.act];
  const dialog = asking && says && (
    <Confirm
      title={says.title}
      body={says.body}
      action={says.action}
      danger={asking.act === 'delete' || asking.act === 'drop'}
      onYes={async () => {
        const { t, act: a } = asking;
        const said = text.trim();
        if (a === 'back' && !said) return '写一句哪里不对';
        // It was asked while the device was there.
        if (!deviceOnline(t.device) || boards[t.device]?.off) return wentAway;
        const err = await run(
          t.device,
          a === 'back'
            ? routes.todoBack(t.device, t.id, said)
            : a === 'delete'
              ? routes.deleteTodo(t.device, t.id)
              : routes.changeTodo(t.device, t.id, {
                  version: t.version,
                  note: said,
                  ...(a === 'later'
                    ? { state: 'later', remind_at: day }
                    : { state: 'dropped' }),
                }),
        );
        if (!err && (a === 'delete' || a === 'drop')) onGone?.();
        return err;
      }}
      onClose={() => setAsking(null)}
    >
      {!!says.label && (
        <Field
          label={says.label}
          multiline
          autoFocus
          value={text}
          onChangeText={setText}
        />
      )}
      {asking.act === 'later' && (
        <Pick
          label="哪天再问我"
          value={day}
          shown={day}
          options={[
            { value: '', label: '不用问' },
            { value: inDays(1), label: '明天' },
            { value: inDays(7), label: '一周后' },
            { value: inDays(30), label: '一个月后' },
          ]}
          onPick={setDay}
        />
      )}
    </Confirm>
  );
  return { act, dialog, error };
}

const dialogs = {
  later: {
    title: '暂时不做',
    body: '先放着，Agent 不会去做。',
    label: '为什么先不做（可以不写）',
    action: '放下',
  },
  drop: {
    title: '不做了',
    body: '放进「已结束」，能拿回来。以后 Agent 再提同样的事会被拦下。',
    label: '为什么不做（可以不写）',
    action: '不做了',
  },
  back: {
    title: '还有问题',
    body: '你写的话会直接发给做这件事的 Agent。',
    label: '哪里不对',
    action: '退回去改',
  },
  delete: {
    title: '删除这件事？',
    body: '连同问过的话一起删掉，不能恢复。做它的会话不会删。',
    label: '',
    action: '删除',
  },
};

const styles = StyleSheet.create({
  grow: { flex: 1, minWidth: 0 },
  over: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    paddingVertical: space.md,
    paddingRight: space.md,
    paddingLeft: 14,
    borderRadius: radius.control,
  },
  overTitle: { fontSize: 15, lineHeight: 22 },
  overNote: { fontSize: 13, lineHeight: 19 },
  mark: {
    width: 20,
    height: 23,
    alignItems: 'center',
    justifyContent: 'center',
  },
  dash: {
    width: 13,
    height: 13,
    borderWidth: 1.5,
    borderStyle: 'dashed',
    borderRadius: 7,
  },
  hollow: { width: 13, height: 13, borderWidth: 1.5, borderRadius: 7 },
  ring: { borderStyle: 'solid' },
  square: { width: 11, height: 11, borderRadius: 3 },
});
