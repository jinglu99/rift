import {
  type Availability,
  effortLabel,
  efforts,
  menuGroups,
  type ModelPick,
  pickLabel,
  type PickPlace,
  takesEffort,
} from '@shared/agentpick';
import { agentName } from '@shared/format';
import type { Barred } from '@shared/sources';
import type { AgentKind, AgentPrefs, Effort } from '@shared/types';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import {
  Choice,
  Segments,
  Sheet,
  SheetError,
  SheetHeading,
} from '@/components/sheet';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const agents = (['claude-code', 'agy'] as const).map(
  (a) => [a, agentName[a]] as const,
);
const levels = efforts.map((e) => [e, effortLabel[e]] as const);

const APART = '要新开任务';

const same = (a: ModelPick | null, b: ModelPick) =>
  a?.agent === b.agent &&
  a.host === b.host &&
  a.provider_id === b.provider_id &&
  a.model === b.model;

// ModelSheet picks the agent, whose quota it takes and the model, by the rules of every client (decision 0123).
export function ModelSheet(props: {
  place: PickPlace;
  prefs: AgentPrefs[];
  current: ModelPick | null;
  // Refuses what a task that has begun cannot be switched to.
  check?(p: ModelPick): Availability & Partial<Barred>;
  // Leads to the limit of a boss that keeps the task from a model.
  onLimit?(category: string): void;
  error?: string;
  busy?: boolean;
  onPick(p: ModelPick): void;
  onEffort(e: Effort | ''): void;
  // For what was refused.
  onNewTask?(p: ModelPick): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { place, current } = props;
  const [agent, setAgent] = useState<AgentKind>(
    current?.agent ?? 'claude-code',
  );
  const [folds, setFolds] = useState<Record<string, boolean>>({});
  const [refused, setRefused] = useState<ModelPick | null>(null);
  const groups = menuGroups(
    agent,
    place,
    props.prefs.find((p) => p.agent === agent),
    current,
  );
  return (
    <Sheet label="模型" title="用什么来做" onClose={props.onClose}>
      <Segments
        label="Agent"
        options={agents}
        value={agent}
        onPick={(a) => {
          setAgent(a);
          setRefused(null);
        }}
      />
      {groups.map((g) => {
        const open = folds[g.key] ?? !g.collapsed;
        // Said before anything is tapped, as most of the list may be so.
        const said = g.models.map((m) =>
          props.check?.({
            agent,
            host: g.host,
            provider_id: g.provider_id,
            model: m.id,
            effort: '',
          }),
        );
        const apart =
          said.every((x) => x?.ok === false) && (said[0]?.short ?? APART);
        return (
          <View key={g.key} accessibilityLabel={g.title}>
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={[g.title, g.usable.note, apart]
                .filter(Boolean)
                .join('，')}
              accessibilityState={{ expanded: open }}
              onPress={() => setFolds((f) => ({ ...f, [g.key]: !open }))}
              style={styles.head}
            >
              <Text style={[styles.title, { color: c.textTertiary }]}>
                {g.title}
              </Text>
              {apart && (
                <Text style={[styles.note, { color: c.textTertiary }]}>
                  {apart}
                </Text>
              )}
              <Icon
                name={open ? 'chevron-down' : 'chevron'}
                size={16}
                color={c.textTertiary}
              />
            </Pressable>
            {!g.usable.ok && (
              <Text style={[styles.note, { color: c.textAttention }]}>
                {g.usable.note}
              </Text>
            )}
            {open &&
              g.models.map((m) => {
                const p: ModelPick = {
                  agent,
                  host: g.host,
                  provider_id: g.provider_id,
                  model: m.id,
                  effort: current && takesEffort(agent) ? current.effort : '',
                };
                const no = props.check?.(p);
                return (
                  <View key={m.id}>
                    <Choice
                      label={m.label}
                      on={same(current, p)}
                      disabled={!g.usable.ok || props.busy}
                      onPress={() =>
                        no && !no.ok ? setRefused(p) : props.onPick(p)
                      }
                    />
                    {no && !no.ok && same(refused, p) && (
                      <View style={styles.refused}>
                        <Text style={[styles.note, { color: c.textSecondary }]}>
                          {no.note}
                        </Text>
                        {!!no.category && props.onLimit && (
                          <Button
                            label="去改名单"
                            onPress={() => props.onLimit!(no.category!)}
                          />
                        )}
                        {props.onNewTask && (
                          <Button
                            label={`用「${pickLabel(p, place)}」新开任务`}
                            onPress={() => props.onNewTask!(p)}
                          />
                        )}
                      </View>
                    )}
                  </View>
                );
              })}
          </View>
        );
      })}
      {current && takesEffort(current.agent) && agent === current.agent && (
        <>
          <SheetHeading>推理强度</SheetHeading>
          <Segments
            label="推理强度"
            options={levels}
            value={current.effort}
            disabled={props.busy}
            onPick={props.onEffort}
          />
        </>
      )}
      <SheetError>{props.error ?? ''}</SheetError>
      <Button label="好了" onPress={props.onClose} style={styles.done} />
    </Sheet>
  );
}

const styles = StyleSheet.create({
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 40,
  },
  title: { flex: 1, fontSize: 13, lineHeight: 18, fontWeight: '600' },
  note: { fontSize: 13, lineHeight: 18 },
  refused: { gap: space.sm, paddingBottom: space.sm },
  done: { marginTop: space.md },
});
