import { router, useLocalSearchParams } from 'expo-router';
import { useCallback, useEffect, useRef } from 'react';
import { BackHandler, StyleSheet, View } from 'react-native';

import type { Kind, PathRef } from '@shared/pathlinks';
import { AgentDetail } from '@/components/agent-detail';
import { AsidePanel } from '@/components/aside-panel';
import { BackgroundPanel } from '@/components/background-panel';
import { FilesPanel } from '@/components/files-panel';
import { TaskMedia } from '@/components/media';
import {
  noPanel,
  type OpenPanel,
  type PanelParams,
  PanelsContext,
} from '@/components/panels';
import { ReviewPanel } from '@/components/review-panel';
import { TaskDetail } from '@/components/task-detail';
import { TerminalPanel } from '@/components/terminal-panel';
import { ThoughtDetail } from '@/components/thought-detail';
import { usePanes } from '@/layout/panes';
import { usePalette } from '@/theme/use-palette';

// A task, with a panel to its right, or over it where there is no room. The panel is part of the page rather than one of
// its own: a conversation is slow to draw again, and folding the device must not start it over.
export default function TaskScreen() {
  const c = usePalette();
  const {
    device,
    id,
    agent,
    think,
    panel,
    dir,
    file,
    line,
    at,
    back: from,
  } = useLocalSearchParams<
    {
      device: string;
      id: string;
      // The message to show, by its event: where a search found something; or 'asked' (taskHref).
      at?: string;
      // The conversation a quote led here from.
      back?: string;
    } & PanelParams
  >();
  const { size, split, list } = usePanes();
  const path = (agent ?? '').split(',').filter(Boolean);
  const open = useCallback<OpenPanel>(
    (to, over) => router.setParams(over ? to : { ...noPanel, ...to }),
    [],
  );
  const close = () => open({});
  const openPath = useCallback(
    (to: PathRef & { kind: Kind }) =>
      open({
        panel: 'files',
        ...(to.kind === 'dir'
          ? { dir: to.rel }
          : {
              file: to.rel,
              dir: to.rel.includes('/')
                ? to.rel.slice(0, to.rel.lastIndexOf('/'))
                : undefined,
              line: to.line ? String(to.line) : undefined,
            }),
      }),
    [open],
  );
  // What a step back shows, or undefined when no panel is open.
  const back: PanelParams | undefined = think
    ? { think: undefined }
    : path.length
      ? { agent: path.slice(0, -1).join(',') || undefined }
      : panel === 'files' && file
        ? { file: undefined, line: undefined }
        : panel === 'files' && dir
          ? {
              dir: dir.includes('/')
                ? dir.slice(0, dir.lastIndexOf('/'))
                : undefined,
            }
          : panel
            ? noPanel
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
    [think, path.length > 0, panel === 'files' && (file || dir), panel].filter(
      Boolean,
    ).length > 1 ||
    (!think && path.length > 1)
      ? () => latest.current && router.setParams(latest.current)
      : undefined;
  const beside = { device, id, onBack: under, onClose: close };

  return (
    <PanelsContext.Provider value={open}>
      <TaskMedia device={device} id={id} onOpenPath={openPath}>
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
              // Another conversation starts where the user left that one.
              key={`${device}/${id}`}
              device={device}
              id={id}
              at={at}
              back={from}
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
                <ThoughtDetail key={think} {...beside} thought={think} />
              ) : path.length ? (
                <AgentDetail
                  key={agent}
                  {...beside}
                  path={path}
                  onOpen={(k) => open({ agent: [...path, k].join(',') }, true)}
                  onOpenThought={(think) => open({ think }, true)}
                />
              ) : (
                <Panel
                  {...beside}
                  panel={panel}
                  dir={dir}
                  file={file}
                  line={line}
                />
              )}
            </View>
          )}
        </View>
      </TaskMedia>
    </PanelsContext.Provider>
  );
}

function Panel(
  props: PanelParams & {
    device: string;
    id: string;
    onBack?(): void;
    onClose(): void;
  },
) {
  const { panel, dir, file, line, ...at } = props;
  switch (panel) {
    case 'review':
      return <ReviewPanel key={file} {...at} file={file} />;
    case 'files':
      return (
        <FilesPanel
          {...at}
          dir={dir ?? ''}
          file={file}
          line={line ? Number(line) : undefined}
        />
      );
    case 'terminal':
      return <TerminalPanel {...at} />;
    case 'aside':
      return <AsidePanel {...at} />;
    default:
      return <BackgroundPanel {...at} />;
  }
}

const styles = StyleSheet.create({
  row: { flex: 1, flexDirection: 'row' },
  task: { flex: 1, minWidth: 0 },
  panel: { borderLeftWidth: StyleSheet.hairlineWidth },
  cover: { ...StyleSheet.absoluteFill },
});
