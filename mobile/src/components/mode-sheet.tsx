import { modeDesc } from '@shared/defaultmode';
import { modeName } from '@shared/format';
import type { IconName } from '@shared/icons';
import type { PermissionMode } from '@shared/types';

import { Choice, Sheet, SheetError, SheetSwitch } from '@/components/sheet';
import { Icon } from '@/components/icon';
import { usePalette } from '@/theme/use-palette';

export const modeIcon: Record<PermissionMode, IconName> = {
  ask: 'shield-ask',
  auto: 'shield-check',
  all: 'shield-open',
};
const modes = Object.keys(modeName) as PermissionMode[];

// ModeSheet says when the agent asks first, and whether it plans before it does anything.
export function ModeSheet(props: {
  mode: PermissionMode;
  plan: boolean;
  busy?: boolean;
  error?: string;
  onMode(m: PermissionMode): void;
  onPlan(on: boolean): void;
  onClose(): void;
}) {
  const c = usePalette();
  return (
    <Sheet label="权限" title="什么时候先问你" onClose={props.onClose}>
      {modes.map((m) => (
        <Choice
          key={m}
          label={modeName[m]}
          sub={modeDesc[m]}
          mark={<Icon name={modeIcon[m]} color={c.text} />}
          on={m === props.mode}
          disabled={props.busy}
          onPress={() => props.onMode(m)}
        />
      ))}
      <SheetSwitch
        label="先出计划"
        icon="plan"
        note="先写计划，你确认后再动手"
        on={props.plan}
        disabled={props.busy}
        onChange={props.onPlan}
      />
      <SheetError>{props.error ?? ''}</SheetError>
    </Sheet>
  );
}
