import { routes } from '@shared/routes';
import type { UpdateStatus } from '@shared/types';
import {
  actionLabel,
  updateAction,
  type UpdateAction,
  updateText,
} from '@shared/update';
import { useEffect, useState } from 'react';
import { AppState, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { Entry, Fact, Problem } from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { appVersion } from '@/components/settings-list';
import { nodeErrorMessage } from '@/rift/node';
import { useSession } from '@/rift/session';
import { useAsk, useRead } from '@/rift/use-ask';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// useAppUpdate is a newer version of this app, looked for every so many ms; the node finds and downloads it.
function useAppUpdate(every: number) {
  const { updater } = useSession();
  const ask = useAsk();
  const status = useRead<UpdateStatus>(
    updater ? routes.update('') : null,
    every,
  );
  const [allowing, setAllowing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  // The system does not always say what came of an install it asks the user about. Back in the app, it can be tried again.
  useEffect(() => {
    const sub = AppState.addEventListener('change', (s) => {
      if (s === 'active') setBusy(false);
    });
    return () => sub.remove();
  }, []);

  const act = async (a: UpdateAction) => {
    setError('');
    if (a !== 'install') {
      const r = await ask<UpdateStatus>(
        routes.checkUpdate('', a === 'download'),
      );
      if (r.ok) status.set(r.data);
      else setError(r.error);
      return;
    }
    if (!updater) return;
    if (!updater.mayInstall()) return setAllowing(true);
    setBusy(true);
    await updater.install().catch((e) => setError(nodeErrorMessage(e)));
    setBusy(false);
  };

  return {
    status: status.data?.state === 'off' ? undefined : status.data,
    act: (a: UpdateAction) => void act(a),
    busy,
    error,
    asking: allowing && (
      <Confirm
        title="先允许 Rift 安装应用"
        body="安卓要你允许一次，Rift 才能更新自己。在接下来的页面打开“允许来自此来源的应用”，再回来点“安装”。"
        action="去设置"
        danger={false}
        onYes={async () => {
          updater?.askToInstall();
          return null;
        }}
        onClose={() => setAllowing(false)}
      />
    ),
  };
}

const label = (a: UpdateAction) => (a === 'install' ? '安装' : actionLabel[a]);

// UpdateBanner tells of a new version once it only has to be installed.
export function UpdateBanner() {
  const c = usePalette();
  const { status, act, busy, error, asking } = useAppUpdate(30_000);
  if (status?.state !== 'ready') return null;
  return (
    <View style={[styles.box, { backgroundColor: c.fill }]}>
      <Icon name="refresh" size={19} color={c.textSecondary} />
      <View style={styles.words}>
        <Text style={[styles.text, { color: c.text }]}>
          新版本 {status.latest} 已准备好
        </Text>
        {!!error && (
          <Text
            accessibilityRole="alert"
            style={[styles.text, { color: c.textError }]}
          >
            {error}
          </Text>
        )}
      </View>
      <Button
        label={label('install')}
        primary
        busy={busy}
        onPress={() => act('install')}
      />
      {asking}
    </View>
  );
}

// AppVersion is the version of this app and what can be done about it.
export function AppVersion() {
  const { status, act, busy, error, asking } = useAppUpdate(3_000);
  const action = status && updateAction(status);
  return (
    <>
      <Fact
        name="手机端版本"
        value={
          status
            ? updateText(appVersion || (status.version ?? ''), status).replace(
                ' · ',
                '，',
              )
            : appVersion
        }
      />
      {action && (
        <Entry
          label={label(action)}
          end={null}
          disabled={busy}
          onPress={() => act(action)}
        />
      )}
      <Problem>{error}</Problem>
      {asking}
    </>
  );
}

const styles = StyleSheet.create({
  box: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 48,
    marginBottom: space.md,
    paddingVertical: space.sm,
    paddingHorizontal: 14,
    borderRadius: radius.container,
  },
  words: { flex: 1 },
  text: { fontSize: 14, lineHeight: 20 },
});
