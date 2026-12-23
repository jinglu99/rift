import { router, useLocalSearchParams } from 'expo-router';
import { useEffect } from 'react';
import { BackHandler, StyleSheet, View } from 'react-native';

import { AgentDetail } from '@/components/agent-detail';
import { TaskMedia } from '@/components/media';
import { TaskDetail } from '@/components/task-detail';
import { ThoughtDetail } from '@/components/thought-detail';
import { usePanes } from '@/layout/panes';
import { usePalette } from '@/theme/use-palette';

// A task, with a panel to its right, or over it where there is no room. The panel is part of the page rather than one of
// its own: a conversation is slow to draw again, and folding the device must not start it over.
export default function TaskScreen() {
  const c = usePalette();
  const { device, id, agent, think } = useLocalSearchParams<{
    device: string;
    id: string;
    // The chain of sub-agent card keys from the task's conversation down to the one shown.
    agent?: string;
    // The key of the thought shown, over the sub-agent it may be of.
    think?: string;
  }>();
  const { size, split, list } = usePanes();
  const path = (agent ?? '').split(',').filter(Boolean);
  const show = (to: string[]) =>
    router.setParams({
      agent: to.length ? to.join(',') : undefined,
      think: undefined,
    });
  const showThought = (key: string) => router.setParams({ think: key });
  const back = path.length > 0 || !!think;
  useEffect(() => {
    if (!back) return;
    const sub = BackHandler.addEventListener('hardwareBackPress', () => {
      router.setParams(
        think
          ? { think: undefined }
          : { agent: agent?.split(',').slice(0, -1).join(',') || undefined },
      );
      return true;
    });
    return () => sub.remove();
  }, [back, agent, think]);

  return (
    <TaskMedia device={device} id={id}>
      <View style={styles.row}>
        <View
          style={styles.task}
          // Under a panel that covers it, it is out of reach.
          accessibilityElementsHidden={back && !split}
          importantForAccessibility={
            back && !split ? 'no-hide-descendants' : 'auto'
          }
        >
          <TaskDetail
            device={device}
            id={id}
            beside={back && split}
            agent={path[0]}
            onOpenAgent={(k) => show([k])}
            onOpenThought={showThought}
          />
        </View>
        {back && (
          <View
            style={
              split
                ? [
                    {
                      width: size === 'medium' ? '46%' : list ? 360 : 440,
                      borderLeftColor: c.separator,
                    },
                    styles.panel,
                  ]
                : styles.cover
            }
          >
            {think ? (
              <ThoughtDetail
                key={think}
                device={device}
                id={id}
                thought={think}
                onBack={
                  path.length
                    ? () => router.setParams({ think: undefined })
                    : undefined
                }
                onClose={() => show([])}
              />
            ) : (
              <AgentDetail
                key={agent}
                device={device}
                id={id}
                path={path}
                onOpen={(k) => show([...path, k])}
                onOpenThought={showThought}
                onBack={() => show(path.slice(0, -1))}
                onClose={() => show([])}
              />
            )}
          </View>
        )}
      </View>
    </TaskMedia>
  );
}

const styles = StyleSheet.create({
  row: { flex: 1, flexDirection: 'row' },
  task: { flex: 1, minWidth: 0 },
  panel: { borderLeftWidth: StyleSheet.hairlineWidth },
  cover: { ...StyleSheet.absoluteFill },
});
