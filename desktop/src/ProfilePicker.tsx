import { Icon } from './Icon';
import { PickMenu, type PickItem } from './PickMenu';
import type { ProfilesState } from './profilestore';
import {
  type Availability,
  effortLabel,
  efforts,
  profileLabel,
} from '../../shared/profiles';
import type { AgentProfile, Effort } from '../../shared/types';

// ProfilePicker is the composer's one agent choice: a saved profile, plus this conversation's reasoning effort (decision 0090).
export function ProfilePicker(props: {
  state: ProfilesState | null;
  current: AgentProfile | null;
  // Shown when no profile matches, e.g. a task whose profile was edited since.
  fallback: string;
  title: string;
  availability: (p: AgentProfile) => Availability;
  onPick: (p: AgentProfile) => void;
  // Null hides the effort group (agy has none).
  effort: Effort | '' | null;
  onEffort: (e: Effort | '') => void;
  onManage: () => void;
  // A new task cannot start without one; a running task keeps showing what it uses.
  addWhenEmpty?: boolean;
  disabled?: boolean;
  className?: string;
}) {
  const { state } = props;
  if (props.addWhenEmpty && state?.ok && state.profiles.length === 0)
    return (
      <button
        type="button"
        className={`pick ${props.className ?? ''}`}
        aria-label="Agent 配置"
        title="还没有 Agent 配置，去设置里添加一条"
        onClick={props.onManage}
      >
        <Icon name="plus" size={13} />
        <span className="ell">添加 Agent 配置</span>
      </button>
    );
  const items: PickItem[] = [{ kind: 'heading', label: 'Agent 配置' }];
  if (!state)
    items.push({
      kind: 'radio',
      label: '正在读取配置…',
      checked: false,
      disabled: true,
      onPick: () => {},
    });
  else if (!state.ok)
    items.push({
      kind: 'radio',
      label: '读不到配置',
      hint: state.error,
      checked: false,
      disabled: true,
      onPick: () => {},
    });
  else
    for (const p of state.profiles) {
      const a = props.availability(p);
      items.push({
        kind: 'radio',
        label: profileLabel(p),
        hint: a.note || undefined,
        checked: p.id === props.current?.id,
        disabled: !a.ok,
        onPick: () => props.onPick(p),
      });
    }
  if (props.effort !== null) {
    items.push({ kind: 'divider' }, { kind: 'heading', label: '推理强度' });
    for (const e of efforts)
      items.push({
        kind: 'radio',
        label: effortLabel[e],
        checked: e === props.effort,
        onPick: () => props.onEffort(e),
      });
  }
  items.push(
    { kind: 'divider' },
    {
      kind: 'action',
      label: '管理 Agent 配置…',
      icon: 'settings',
      onPick: props.onManage,
    },
  );
  const text = props.current ? profileLabel(props.current) : props.fallback;
  const effortTag =
    props.effort && props.effort !== (props.current?.effort ?? '')
      ? ` · ${effortLabel[props.effort]}`
      : '';
  return (
    <PickMenu
      label="Agent 配置"
      className={`shrink ${props.className ?? ''}`}
      title={props.title}
      disabled={props.disabled}
      items={items}
    >
      <Icon name="bot" size={13} />
      <span className="ell">
        {text}
        {effortTag}
      </span>
      <span className="hide-tiny">
        <Icon name="down" size={11} />
      </span>
    </PickMenu>
  );
}
