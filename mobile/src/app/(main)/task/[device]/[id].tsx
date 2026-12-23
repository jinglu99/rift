import { router, useLocalSearchParams } from 'expo-router';
import { useCallback, useEffect, useRef } from 'react';
import { BackHandler, StyleSheet, View } from 'react-native';

import { AgentDetail } from '@/components/agent-detail';
import { BackgroundPanel } from '@/components/background-panel';
import { TaskMedia } from '@/components/media';
import {
  type OpenPanel,
  type PanelParams,
  PanelsContext,
} from '@/components/panels';
import { TaskDetail } from '@/components/task-detail';
import { ThoughtDetail } from '@/components/thought-detail';
import { usePanes } from '@/layout/panes';
import { usePalette } from '@/theme/use-palette';

// A task, with a panel to its right, or over it where there is no room. The panel is part of the page rather than one of
// its own: a conversation is slow to draw again, and folding the device must not start it over.
export default function TaskScreen() {
  const c = usePalette();
  const { device, id, agent, think, panel, file } = useLocalSearchParams<
    { device: string; id: string } & PanelParams
  >();
  const { size, split, list } = usePanes();
  const path = (agent ?? '').split(',').filter(Boolean);
  const open = useCallback<OpenPanel>(
    (to, over) => router.setParams(over ? to : { ...none, ...to }),
    [],
  );
  const close = () => open({});
  // What a step back shows, or undefined when no panel is open.
  const back: PanelParams | undefined = think
    ? { think: undefined }
    : path.length
      ? { agent: path.slice(0, -1).join(',') || undefined }
      : panel && file
        ? { file: undefined, line: undefined }
        : panel
          ? none
          : undefined;
  const latest = useRef(back);
  latest.current = back;
  const covered = !!back;
  useEffect(() => {
    if (!covered) return;
    const sub = BackHandler.addEventListener('hardwareBackPress', () => {
      if (latest.current) router.setParams(latest.current);
      return true;
    });
    return () => sub.remove();
  }, [covered]);
  // The way back to what lies under the one on top, if anything does.
  const under =
    [think, path.length > 0, panel].filter(Boolean).length > 1 ||
    (!think && path.length > 1)
      ? () => latest.current && router.setParams(latest.current)
      : undefined;
  const at = { device, id, onBack: under, onClose: close };

  return (
    <PanelsContext.Provider value={open}>
      <TaskMedia device={device} id={id}>
        <View style={styles.row}>
          <View
            style={styles.task}
            // Under a panel that covers it, it is out of reach.
            accessibilityElementsHidden={covered && !split}
            importantForAccessibility={
              covered && !split ? 'no-hide-descendants' : 'auto'
            }
          >
            <TaskDetail
              device={device}
              id={id}
              beside={covered && split}
              agent={path[0]}
              onOpenAgent={(k) => open({ agent: k })}
              onOpenThought={(think) => open({ think })}
            />
          </View>
          {covered && (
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
                <ThoughtDetail key={think} {...at} thought={think} />
              ) : path.length ? (
                <AgentDetail
                  key={agent}
                  {...at}
                  path={path}
                  onOpen={(k) => open({ agent: [...path, k].join(',') }, true)}
                  onOpenThought={(think) => open({ think }, true)}
                />
              ) : (
                <BackgroundPanel {...at} />
              )}
            </View>
          )}
        </View>
      </TaskMedia>
    </PanelsContext.Provider>
  );
}

const none: PanelParams = {
  panel: undefined,
  file: undefined,
  line: undefined,
  agent: undefined,
  think: undefined,
};

const styles = StyleSheet.create({
  row: { flex: 1, flexDirection: 'row' },
  task: { flex: 1, minWidth: 0 },
  panel: { borderLeftWidth: StyleSheet.hairlineWidth },
  cover: { ...StyleSheet.absoluteFill },
});
