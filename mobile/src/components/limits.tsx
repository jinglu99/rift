import { agentHosts } from '@shared/agentchoice';
import { others } from '@shared/agentswitch';
import { routes } from '@shared/routes';
import { GO_ON, halted, limitsOn } from '@shared/sources';
import type { DeviceTask } from '@shared/state';
import type { Category } from '@shared/types';
import { router } from 'expo-router';
import { useState } from 'react';
import { StyleSheet, Text, useWindowDimensions, View } from 'react-native';

import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { settingsHref } from '@/components/settings/at';
import { useTaskStore } from '@/rift/tasks';
import { useProviders } from '@/rift/use-providers';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// toLimit leads to the limit of a boss on models, by its category (decision 0268).
export const toLimit = (boss: string) =>
  router.push(settingsHref({ cat: 'bosses', boss }));

function LimitCard(props: {
  title: string;
  text: string;
  category: string;
  warn?: boolean;
  docked?: boolean;
  next?: { label: string; disabled: boolean; go(): Promise<unknown> };
}) {
  const c = usePalette();
  const [busy, setBusy] = useState(false);
  const { next } = props;
  // Lying on its side a phone has no room for them one above the other and what is typed.
  const beside = useWindowDimensions().height < 480;
  return (
    <View
      accessibilityLabel={props.title}
      style={[
        styles.card,
        props.docked && styles.docked,
        { backgroundColor: c.surface, boxShadow: shadow.card },
      ]}
    >
      <View style={styles.head}>
        <Icon
          name="alert"
          size={18}
          color={props.warn ? c.textAttention : c.textError}
        />
        <Text style={[styles.title, { color: c.text }]}>{props.title}</Text>
      </View>
      {props.text !== '' && (
        <Text style={[styles.text, { color: c.textSecondary }]}>
          {props.text}
        </Text>
      )}
      <View style={beside ? styles.beside : styles.stacked}>
        {next && (
          <Button
            label={next.label}
            primary
            busy={busy}
            disabled={next.disabled}
            onPress={() => {
              setBusy(true);
              void next.go().finally(() => setBusy(false));
            }}
            style={beside && styles.more}
          />
        )}
        <Button
          label="去改名单"
          onPress={() => toLimit(props.category)}
          style={beside && styles.less}
        />
      </View>
    </View>
  );
}

// NotGiven is where a boss was kept from giving something away; text says what, and after a comma what came of it.
export function NotGiven(props: { text: string; category: string }) {
  const [title, ...rest] = props.text.split('，');
  return (
    <LimitCard title={title} text={rest.join('，')} category={props.category} />
  );
}

// HaltedDock is a task whose model its boss may not use any more.
export function HaltedDock(props: {
  task: DeviceTask;
  disabled: boolean;
  onFail(why: string): void;
}) {
  const { categories } = useTaskStore();
  const limits = limitsOn(props.task, categories[props.task.device]);
  // Most tasks have none, and nothing has to be asked for then.
  return limits.length ? <Halting {...props} limits={limits} /> : null;
}

function Halting(
  props: Parameters<typeof HaltedDock>[0] & { limits: Category[] },
) {
  const { task } = props;
  const { act, send, deviceName, devices } = useTaskStore();
  const { view } = useProviders(task.device);
  const place = {
    execName: deviceName(task.device),
    hosts: agentHosts(task.device, null, devices ?? []),
    providers: view,
    web: false,
  };
  const h = halted(
    task,
    props.limits,
    place,
    others(task, place, props.limits),
  );
  if (!h) return null;
  const { next } = h;
  return (
    <LimitCard
      title={h.title}
      text={h.text}
      category={h.category}
      warn
      docked
      next={
        next && {
          label: `换成${/^[!-~]/.test(h.nextName!) ? ' ' : ''}${h.nextName} 接着做`,
          disabled: props.disabled,
          go: async () => {
            const why =
              (await act(
                routes.setProvider(
                  task.device,
                  task.id,
                  next.provider_id,
                  next.model,
                ),
              )) ?? (await send(task.device, task.id, GO_ON));
            props.onFail(why ?? '');
          },
        }
      }
    />
  );
}

const styles = StyleSheet.create({
  card: {
    gap: space.sm,
    borderRadius: radius.card,
    paddingHorizontal: space.lg,
    paddingVertical: 14,
  },
  docked: {
    marginTop: space.xs,
    marginHorizontal: space.lg,
    marginBottom: space.sm,
  },
  head: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  title: { flex: 1, fontSize: 16, lineHeight: 23, fontWeight: '600' },
  text: { fontSize: 15, lineHeight: 22 },
  stacked: { gap: space.sm },
  beside: { flexDirection: 'row-reverse', gap: space.sm },
  more: { flex: 2 },
  less: { flex: 1 },
});
