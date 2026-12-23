import {
  loadDefaultMode,
  modeDesc,
  saveDefaultMode,
} from '@shared/defaultmode';
import { modeName } from '@shared/format';
import { categoryDesc } from '@shared/settingsnav';
import type { PermissionMode } from '@shared/types';
import { useState } from 'react';

import { Icon } from '@/components/icon';
import { modeIcon } from '@/components/mode-sheet';
import { Group, Note, SettingPage } from '@/components/setting-page';
import { Choice } from '@/components/sheet';
import { local } from '@/rift/local';
import { usePalette } from '@/theme/use-palette';

const modes = Object.keys(modeName) as PermissionMode[];

export function GeneralPage() {
  const c = usePalette();
  const [mode, setMode] = useState(() => loadDefaultMode(local));
  return (
    <SettingPage title="通用">
      <Note>{categoryDesc('general', 'phone')}</Note>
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
    </SettingPage>
  );
}
