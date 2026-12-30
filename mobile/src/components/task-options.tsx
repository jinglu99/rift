import { agentHosts } from '@shared/agentchoice';
import {
  type ModelPick,
  pickBrief,
  type PickPlace,
  switchTo,
  taskPick,
  takesEffort,
} from '@shared/agentpick';
import { bossy } from '@shared/bosses';
import { CHAT } from '@shared/chat';
import { modeName } from '@shared/format';
import { routes } from '@shared/routes';
import { taskDir } from '@shared/sameproject';
import { barred, limitsOn } from '@shared/sources';
import type { DeviceTask } from '@shared/state';
import { router } from 'expo-router';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { after, AttachItems } from '@/components/draft-strip';
import { Icon } from '@/components/icon';
import { toLimit } from '@/components/limits';
import { ModeSheet, modeIcon } from '@/components/mode-sheet';
import { ModelSheet } from '@/components/model-sheet';
import { blank, FORM, type Form } from '@/components/new-task';
import { Sheet, SheetItem } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { RiftError } from '@/rift/client';
import { useRiftClient } from '@/rift/context';
import { keep } from '@/rift/kept';
import { useTaskStore } from '@/rift/tasks';
import type { Attachments } from '@/rift/use-attachments';
import { usePrefs } from '@/rift/use-prefs';
import { useProviders } from '@/rift/use-providers';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const oldProvider = '这台设备上的 Rift 版本太旧，更新后才能在对话中换供应商。';

// TaskOptions are the buttons under the message box: what goes with a message, and how the task goes on.
export function TaskOptions(props: {
  task: DeviceTask;
  files: Attachments;
  disabled: boolean;
  // Gives away what is written, for a new task to begin with.
  takeDraft(): { text: string; pastes: string[] };
  // Opens what there is to quote.
  onQuote(): void;
}) {
  const c = usePalette();
  const [at, setAt] = useState<'' | 'more' | 'model' | 'mode'>('');
  const close = () => setAt('');
  const { devices, deviceName } = useTaskStore();
  const { task } = props;
  const model = pickBrief(taskPick(task), {
    execName: deviceName(task.device),
    hosts: agentHosts(task.device, null, devices ?? []),
    providers: null,
    web: false,
  });
  return (
    <>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel="附件和设置"
        disabled={props.disabled}
        onPress={() => setAt('more')}
        style={({ pressed }) => [
          styles.add,
          { opacity: pressed || props.disabled ? 0.5 : 1 },
        ]}
      >
        <Icon name="plus" color={c.textSecondary} />
      </Pressable>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`模型：${model}`}
        disabled={props.disabled}
        onPress={() => setAt('model')}
        style={({ pressed }) => [
          styles.model,
          { opacity: pressed || props.disabled ? 0.5 : 1 },
        ]}
      >
        <Text
          numberOfLines={1}
          style={[styles.modelText, { color: c.textSecondary }]}
        >
          {model}
        </Text>
        <Icon name="chevron-down" size={14} color={c.textTertiary} />
      </Pressable>
      {at !== '' && <Options {...props} at={at} show={setAt} onClose={close} />}
    </>
  );
}

function Options(
  props: Parameters<typeof TaskOptions>[0] & {
    at: 'more' | 'model' | 'mode';
    show(at: 'mode'): void;
    onClose(): void;
  },
) {
  const c = usePalette();
  const { task, at, onClose } = props;
  const { device, id } = task;
  const { devices, deviceName, act, categories } = useTaskStore();
  const client = useRiftClient();
  const { prefs } = usePrefs();
  const providers = useProviders(device);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const place: PickPlace = {
    execName: deviceName(device),
    hosts: agentHosts(device, null, devices ?? []),
    providers: providers.view,
    web: false,
  };
  const current = taskPick(task);
  const run = async (does: () => Promise<string | null>) => {
    setBusy(true);
    setError('');
    const why = await does();
    setBusy(false);
    setError(why ?? '');
    return !why;
  };
  const change = (p: ModelPick) =>
    run(async () => {
      if (p.provider_id === (task.provider_id ?? ''))
        return p.model === (task.model ?? '')
          ? null
          : act(routes.setModel(device, id, p.model));
      try {
        await client?.run(
          routes.setProvider(device, id, p.provider_id, p.model),
        );
        return null;
      } catch (e) {
        // Only a riftd from before decision 0137 lacks the route.
        return e instanceof RiftError && e.status === 404
          ? oldProvider
          : e instanceof Error
            ? e.message
            : String(e);
      }
    });
  const newTask = (pick: ModelPick) => {
    const draft = props.takeDraft();
    keep(FORM, {
      ...blank,
      prompt: draft.text,
      pastes: draft.pastes,
      device,
      workdir: task.chat ? CHAT : taskDir(task),
      touched: true,
      pick,
    } satisfies Form);
    // They are sent again to where the new task is made.
    keep(`files:${FORM}`, props.files.take());
    onClose();
    router.push('/new');
  };

  if (at === 'model')
    return (
      <ModelSheet
        place={place}
        prefs={prefs}
        current={current}
        check={(p) => {
          const off = barred(
            p,
            task,
            limitsOn(task, categories[device]),
            providers.view,
          );
          return off ? { ok: false, ...off } : switchTo(task, p);
        }}
        onLimit={(boss) => {
          onClose();
          after(() => toLimit(boss));
        }}
        busy={busy}
        error={error}
        onPick={(p) => void change(p)}
        onEffort={(e) =>
          takesEffort(task.agent) &&
          void run(() => act(routes.setEffort(device, id, e)))
        }
        onNewTask={newTask}
        onClose={onClose}
      />
    );
  if (at === 'mode')
    return (
      <ModeSheet
        mode={task.permission_mode}
        plan={!!task.plan_mode}
        busy={busy}
        error={error}
        onMode={(m) =>
          void run(() => act(routes.setPermissionMode(device, id, m)))
        }
        onPlan={(on) => void run(() => act(routes.setPlanMode(device, id, on)))}
        onClose={onClose}
      />
    );
  return (
    <Sheet label="附件和设置" onClose={onClose}>
      <AttachItems files={props.files} onClose={onClose} />
      <SheetItem
        label="引用"
        icon="quote"
        note="这段对话，或以前的对话"
        onPress={() => {
          onClose();
          after(props.onQuote);
        }}
      />
      {/* What the work a boss gives away may do is among its ways. */}
      {!bossy(task) && (
        <>
          <View style={[styles.line, { backgroundColor: c.separator }]} />
          <SheetItem
            label="权限"
            icon={modeIcon[task.permission_mode]}
            note={[
              modeName[task.permission_mode],
              task.plan_mode ? '先出计划' : '',
            ]
              .filter(Boolean)
              .join('，')}
            onPress={() => props.show('mode')}
          />
        </>
      )}
    </Sheet>
  );
}

// Planning says that nothing is changed yet, and ends that.
export function Planning(props: { task: DeviceTask; disabled: boolean }) {
  const c = usePalette();
  const { task } = props;
  const { act } = useTaskStore();
  const [error, setError] = useState('');
  if (!task.plan_mode) return null;
  return (
    <View style={styles.planning}>
      <Icon name="plan" size={17} color={c.textAwaiting} />
      <Text style={[styles.note, { color: c.textSecondary }]}>
        {error || '计划中：先写计划，你确认后再动手'}
      </Text>
      <TextButton
        label="不用计划"
        quiet
        disabled={props.disabled}
        onPress={() =>
          void act(routes.setPlanMode(task.device, task.id, false)).then((e) =>
            setError(e ?? ''),
          )
        }
      />
    </View>
  );
}

const styles = StyleSheet.create({
  add: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  model: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.xs,
    flexShrink: 1,
    minHeight: 44,
  },
  modelText: { flexShrink: 1, fontSize: 14, lineHeight: 20 },
  line: { height: StyleSheet.hairlineWidth, marginVertical: space.xs },
  planning: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    marginVertical: -space.sm,
  },
  note: { flex: 1, fontSize: 13, lineHeight: 18 },
});
