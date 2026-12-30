import { outside, type Way } from '@shared/agentswitch';
import {
  effortLabel,
  efforts,
  menuGroups,
  type ModelPick,
  type PickPlace,
  takesEffort,
} from '@shared/agentpick';
import { agentName } from '@shared/format';
import type { AgentKind, AgentPrefs, Effort } from '@shared/types';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { AskSwitch, type SwitchAct } from '@/components/switched';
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
  // What choosing a model comes to for the task there is; without it any is taken.
  way?(p: ModelPick): Way;
  // The agent to show first, when it is not the one there is.
  first?: AgentKind;
  // The one agent there is to choose from, and why.
  only?: { agent: AgentKind; note: string };
  // Leads to the limit of a boss that keeps the task from a model.
  onLimit?(category: string): void;
  error?: string;
  busy?: boolean;
  onPick(p: ModelPick): void;
  onEffort(e: Effort | ''): void;
  // Beside what is not simply taken.
  onNewTask?(p: ModelPick): void;
  // Leads to what keeps the task from being switched.
  onAct?(act: SwitchAct, agent: AgentKind): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { place, current } = props;
  const [agent, setAgent] = useState<AgentKind>(
    props.first ?? current?.agent ?? 'claude-code',
  );
  const [folds, setFolds] = useState<Record<string, boolean>>({});
  // chosen is what is not simply taken and waits for the user's word.
  const [chosen, setChosen] = useState<ModelPick | null>(null);
  const asks = (w: Way | undefined, p: ModelPick) =>
    !!w && w.go !== 'now' && (!same(current, p) || !!outside(w));
  const chose = chosen ? props.way?.(chosen) : undefined;
  const way = chosen && asks(chose, chosen) ? chose : undefined;
  const groups = menuGroups(
    agent,
    place,
    props.prefs.find((p) => p.agent === agent),
    current,
  );
  return (
    <Sheet
      label="模型"
      title="用什么来做"
      onClose={props.onClose}
      foot={
        way &&
        way.go !== 'now' && (
          <AskSwitch
            way={way}
            busy={props.busy}
            onGo={() => props.onPick(chosen!)}
            onNewTask={props.onNewTask && (() => props.onNewTask!(chosen!))}
            onAct={props.onAct && ((act) => props.onAct!(act, agent))}
            onLimit={props.onLimit}
          />
        )
      }
    >
      {!props.only && (
        <Segments
          label="Agent"
          options={agents}
          value={agent}
          onPick={(a) => {
            setAgent(a);
            setChosen(null);
          }}
        />
      )}
      {groups.map((g) => {
        const open = folds[g.key] ?? !g.collapsed;
        // Said before anything is tapped, as most of the list may be so.
        const said = g.models.map((m) =>
          props.way?.({
            agent,
            host: g.host,
            provider_id: g.provider_id,
            model: m.id,
            effort: '',
          }),
        );
        const apart =
          said.every((w) => w?.go === 'no' && (!w.act || w.category)) &&
          (outside(said[0]) ?? APART);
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
                const w = props.way?.(p);
                return (
                  <Choice
                    key={m.id}
                    label={m.label}
                    on={chosen ? same(chosen, p) : same(current, p)}
                    disabled={!g.usable.ok || props.busy}
                    onPress={() =>
                      asks(w, p)
                        ? setChosen(p)
                        : (setChosen(null), props.onPick(p))
                    }
                  />
                );
              })}
          </View>
        );
      })}
      {current &&
        takesEffort(current.agent) &&
        agent === current.agent &&
        !way && (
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
      {props.only && (
        <Text style={[styles.note, { color: c.textSecondary }]}>
          {props.only.note}
        </Text>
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
  done: { marginTop: space.md },
});
