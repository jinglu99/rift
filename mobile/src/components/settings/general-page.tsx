import {
  loadDefaultMode,
  modeDesc,
  saveDefaultMode,
} from '@shared/defaultmode';
import { modeName } from '@shared/format';
import { recentChoices, recentDesc, recentLabel } from '@shared/sessionlist';
import { categoryDesc } from '@shared/settingsnav';
import type { PermissionMode } from '@shared/types';
import { useEffect, useState } from 'react';

import { Icon } from '@/components/icon';
import { modeIcon } from '@/components/mode-sheet';
import { Pick } from '@/components/settings/pick';
import { Entry, Group, Note, SettingPage } from '@/components/setting-page';
import { Choice, SheetSwitch } from '@/components/sheet';
import { local } from '@/rift/local';
import { mayConnect, setViaServer, viaServer } from '@/rift/pages';
import { setNotifyPrefs, useActive, useNotifyPrefs } from '@/rift/notify';
import { useSession } from '@/rift/session';
import { useTaskStore } from '@/rift/tasks';
import { usePalette } from '@/theme/use-palette';

const modes = Object.keys(modeName) as PermissionMode[];

export function GeneralPage() {
  const c = usePalette();
  const [mode, setMode] = useState(() => loadDefaultMode(local));
  return (
    <SettingPage title="通用">
      <Note>{categoryDesc('general', 'phone')}</Note>
      <Notifications />
      <Pages />
      <Group
        title="新任务的默认权限"
        note="新建任务时还能单独改。已经在做的任务不受影响。"
      >
        {modes.map((m) => (
          <Choice
            key={m}
            label={modeName[m]}
            sub={modeDesc[m]}
            mark={<Icon name={modeIcon[m]} color={c.text} />}
            on={m === mode}
            onPress={() => {
              saveDefaultMode(local, m);
              setMode(m);
            }}
          />
        ))}
      </Group>
      <Recent />
    </SettingPage>
  );
}

function Recent() {
  const { recentHours, setRecentHours } = useTaskStore();
  return (
    <Group title="任务列表" note={recentDesc}>
      <Pick
        label={recentLabel}
        value={String(recentHours)}
        options={recentChoices.map(([h, label]) => ({
          value: String(h),
          label,
        }))}
        onPick={(h) => setRecentHours(Number(h))}
      />
    </Group>
  );
}

// Pages is how a page a task serves reaches the phone's browser; only Android has the choice (decision 0167).
function Pages() {
  const [on, setOn] = useState(viaServer);
  if (!mayConnect()) return null;
  return (
    <Group title="任务起的网页">
      <SheetSwitch
        label="经服务端打开"
        note={
          on
            ? '由服务端转发，切到浏览器后不会断，但服务端能看到网页内容'
            : '直接连那台设备，服务端看不到内容。切到浏览器后总是断开时再打开'
        }
        on={on}
        onChange={(v) => {
          setViaServer(v);
          setOn(v);
        }}
      />
    </Group>
  );
}

function Notifications() {
  const { notifier } = useSession();
  const { enabled, background } = useNotifyPrefs();
  const active = useActive();
  const [allowed, setAllowed] = useState({ notify: true, free: true });
  // The user may have changed either in the settings of the phone.
  useEffect(() => {
    if (!notifier || !active) return;
    let live = true;
    notifier.mayNotify().then(
      (notify) => live && setAllowed({ notify, free: notifier.mayRunFreely() }),
      () => {},
    );
    return () => {
      live = false;
    };
  }, [notifier, active, enabled, background]);
  if (!notifier) return null;
  const turn = async (on: boolean) => {
    setNotifyPrefs({ enabled: on });
    if (!on || (await notifier.mayNotify())) return;
    await notifier.askToNotify();
    const notify = await notifier.mayNotify();
    setAllowed((a) => ({ ...a, notify }));
  };
  return (
    <Group
      title="通知"
      note="任务等你处理、做完一轮或出错时提醒。不想收某个项目的，在任务列表里长按它，选“消息免打扰”。"
    >
      <SheetSwitch
        label="任务通知"
        on={enabled}
        onChange={(on) => void turn(on)}
      />
      {enabled && !allowed.notify && (
        <Entry
          label="系统没有允许 Rift 发通知"
          note="点这里到系统设置里打开，才能收到"
          warn
          onPress={notifier.openSettings}
        />
      )}
      {notifier.background ? (
        <SheetSwitch
          label="后台保持连接"
          note={
            background
              ? '锁屏或用别的应用时也能收到。通知栏会一直有一条提示，也会多用一些电'
              : '没打开：只有 Rift 开着时才能收到'
          }
          on={background}
          disabled={!enabled}
          onChange={(on) => setNotifyPrefs({ background: on })}
        />
      ) : (
        <Note>
          只有 Rift 开着时才能收到：iPad 和 iPhone 不让它在后台保持连接。
        </Note>
      )}
      {enabled && background && !allowed.free && (
        <Entry
          label="允许在后台不受限制地运行"
          note="不允许的话，手机休眠后可能收不到，或很晚才收到"
          warn
          onPress={notifier.askToRunFreely}
        />
      )}
    </Group>
  );
}
