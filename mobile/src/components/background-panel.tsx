import { backgroundList, startTime } from '@shared/background';
import {
  conversation,
  isLive,
  runText,
  taskKey,
  withCarried,
} from '@shared/state';
import { useMemo } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';

import { runOf, useOpenEntry } from '@/components/background-bar';
import { Icon } from '@/components/icon';
import { PanelPage } from '@/components/panel-page';
import { TextButton } from '@/components/text-button';
import { useTaskStore } from '@/rift/tasks';
import { useStepAction } from '@/rift/use-step-action';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// BackgroundPanel is everything of the task that ran in the background.
export function BackgroundPanel(props: {
  device: string;
  id: string;
  onClose(): void;
}) {
  const c = usePalette();
  const { device, id } = props;
  const { state } = useTaskStore();
  const key = taskKey(device, id);
  const events = state.events[key];
  const carried = state.carried[key];
  const list = useMemo(
    () => backgroundList(conversation(withCarried(carried, events ?? []))),
    [carried, events],
  );
  const open = useOpenEntry();
  const step = useStepAction(device, id);
  return (
    <PanelPage title="后台任务" onClose={props.onClose}>
      <ScrollView contentContainerStyle={styles.body}>
        {step.notice !== '' && (
          <Text
            accessibilityRole="alert"
            style={[styles.note, { color: c.textAttention }]}
          >
            {step.notice}
          </Text>
        )}
        {list.length === 0 && (
          <Text style={[styles.note, { color: c.textTertiary }]}>
            这个任务还没有在后台运行的步骤。
          </Text>
        )}
        {list.map((e) => {
          const run = runOf(e);
          const at = startTime(run.startedAt);
          return (
            <View
              key={e.key}
              style={[styles.row, { borderBottomColor: c.separator }]}
            >
              <Pressable
                accessibilityRole="button"
                accessibilityLabel={`${e.label}，${runText(run.state)}`}
                onPress={() => open(e, true)}
                style={({ pressed }) => [
                  styles.main,
                  { opacity: pressed ? 0.5 : 1 },
                ]}
              >
                <Icon
                  name={e.kind === 'step' ? 'terminal' : 'bot'}
                  size={19}
                  color={c.textTertiary}
                />
                <View style={styles.words}>
                  <Text
                    numberOfLines={2}
                    style={[styles.label, { color: c.text }]}
                  >
                    {e.label}
                  </Text>
                  <Text style={[styles.sub, { color: c.textTertiary }]}>
                    {[runText(run.state), at && `${at} 开始`]
                      .filter(Boolean)
                      .join('，')}
                  </Text>
                </View>
              </Pressable>
              {isLive(run.state) && !!run.id && (
                <TextButton
                  label="终止"
                  quiet
                  onPress={() => step.run(run.id, 'stop')}
                />
              )}
            </View>
          );
        })}
      </ScrollView>
    </PanelPage>
  );
}

const styles = StyleSheet.create({
  body: { paddingHorizontal: 20, paddingBottom: space.xl },
  note: { fontSize: 15, lineHeight: 22, paddingVertical: space.sm },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  main: {
    flex: 1,
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 60,
    paddingVertical: space.sm,
  },
  words: { flex: 1, minWidth: 0 },
  label: { fontSize: 15, lineHeight: 21, fontWeight: '500' },
  sub: { fontSize: 13, lineHeight: 18 },
});
