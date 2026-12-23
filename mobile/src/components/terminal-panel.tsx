import { routes } from '@shared/routes';
import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { IconButton } from '@/components/icon-button';
import { PanelPage } from '@/components/panel-page';
import { Sheet, SheetError } from '@/components/sheet';
import { forgetTerminal, Terminal } from '@/components/terminal-view';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// TerminalPanel is a shell in the folder of a task, which goes on when the panel is closed (decision 0058).
export function TerminalPanel(props: {
  device: string;
  id: string;
  onClose(): void;
}) {
  const c = usePalette();
  const { device, id } = props;
  const { deviceName, deviceOnline, act } = useTaskStore();
  const [ending, setEnding] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const path = routes.terminal(device, id);
  const end = async () => {
    setBusy(true);
    const why = await act(routes.closeTerminal(device, id));
    setBusy(false);
    if (why) return setError(why);
    forgetTerminal(path);
    props.onClose();
  };
  return (
    <PanelPage
      title="终端"
      sub={`在 ${deviceName(device)} 上`}
      onClose={props.onClose}
      right={
        <IconButton
          icon="trash"
          label="结束终端"
          onPress={() => setEnding(true)}
        />
      }
    >
      {deviceOnline(device) ? (
        <Terminal path={path} />
      ) : (
        <Text style={[styles.p, { color: c.textTertiary }]}>
          设备离线，等它上线后才能打开终端。
        </Text>
      )}
      {ending && (
        <Sheet
          label="结束终端"
          title="结束这个终端？"
          onClose={() => setEnding(false)}
        >
          <Text style={[styles.body, { color: c.textSecondary }]}>
            里面正在运行的命令会一起结束。只是关掉这一页的话，终端会继续运行。
          </Text>
          <SheetError>{error}</SheetError>
          <View style={styles.pair}>
            <Button
              label="取消"
              onPress={() => setEnding(false)}
              style={styles.half}
            />
            <Button
              label="结束"
              danger
              busy={busy}
              onPress={() => void end()}
              style={styles.half}
            />
          </View>
        </Sheet>
      )}
    </PanelPage>
  );
}

const styles = StyleSheet.create({
  p: { fontSize: 15, lineHeight: 22, paddingHorizontal: 20 },
  body: { fontSize: 15, lineHeight: 21, paddingBottom: space.md },
  pair: { flexDirection: 'row', gap: space.sm },
  half: { flex: 1 },
});
