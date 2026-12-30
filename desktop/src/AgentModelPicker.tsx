import { useEffect, useRef, useState } from 'react';
import { engines } from '../../shared/agentchoice';
import { outside, type Way } from '../../shared/agentswitch';
import {
  type ModelPick,
  type PickPlace,
  effortLabel,
  efforts,
  menuGroups,
  pickLabel,
  takesEffort,
} from '../../shared/agentpick';
import { agentName } from '../../shared/format';
import type { AgentKind, AgentPrefs, Effort } from '../../shared/types';
import { Icon } from './Icon';
import { usePopover } from './PickMenu';
import { AskSwitch } from './switched';

const agents: AgentKind[] = ['claude-code', 'agy'];

type BodyProps = {
  place: PickPlace;
  prefs: AgentPrefs[];
  current: ModelPick | null;
  // way is what choosing a model comes to for the task there is; null takes any the quota allows.
  way: ((p: ModelPick) => Way) | null;
  // only is the one agent there is to choose from, and why.
  only?: { agent: AgentKind; note: string };
  onPick: (p: ModelPick) => void;
  onEffort: (e: Effort | '') => void;
  onManage: (agent: AgentKind) => void;
  // onLimit leads to the limit of a boss that keeps the task from a model, by its category.
  onLimit?: (category: string) => void;
  // onNewTask is offered beside what is not simply taken.
  onNewTask?: (p: ModelPick) => void;
  // onAct leads to what keeps the task from being switched.
  onAct?: (
    act: NonNullable<Extract<Way, { go: 'no' }>['act']>,
    agent: AgentKind,
  ) => void;
};

type BodyState = {
  agent: AgentKind;
  // open overrides a group's folding by its key.
  open: Record<string, boolean>;
  // pending is a model the user clicked that is not simply taken.
  pending: ModelPick | null;
};

// ModelMenuBody is the menu's two columns, kept apart from the popover so it renders without a window.
export function ModelMenuBody(
  props: BodyProps & {
    state: BodyState;
    setState: (s: BodyState) => void;
  },
) {
  const { state, setState, place, current } = props;
  const prefs = props.prefs.find((p) => p.agent === state.agent);
  const groups = menuGroups(state.agent, place, prefs, current);
  const exec = place.hosts[0];
  const pending = state.pending &&
    props.way && { pick: state.pending, way: props.way(state.pending) };
  const engineNotes = new Map(
    (exec ? engines(exec) : []).map((e) => [e.kind, e]),
  );
  // outOf says why nothing of an agent can be had, when it is all for the same reason.
  const outOf = (agent: AgentKind) => {
    const said = menuGroups(
      agent,
      place,
      props.prefs.find((p) => p.agent === agent),
      current,
    ).map((g) =>
      outside(
        props.way?.({
          agent,
          host: g.host,
          provider_id: g.provider_id,
          model: g.models[0]?.id ?? '',
          effort: '',
        }),
      ),
    );
    return said.every((x) => x && x === said[0]) ? said[0] : undefined;
  };
  return (
    <div className="am-cols">
      <div className="am-agents" role="group" aria-label="Agent">
        {(props.only ? [props.only.agent] : agents).map((a) => {
          const e = engineNotes.get(a);
          return (
            <button
              key={a}
              type="button"
              role="menuitemradio"
              aria-checked={a === state.agent}
              className={a === state.agent ? 'on' : ''}
              onClick={() => setState({ ...state, agent: a, pending: null })}
            >
              <span className="mi-label">
                {agentName[a]}
                {e && !e.enabled ? (
                  <span className="mi-hint">{e.note}</span>
                ) : (
                  outOf(a) && <span className="mi-hint">{outOf(a)}</span>
                )}
              </span>
              {current?.agent === a && <Icon name="check" size={14} />}
            </button>
          );
        })}
      </div>
      <div className="am-models">
        {groups.map((g) => {
          const open = state.open[g.key] ?? !g.collapsed;
          const off =
            g.models[0] &&
            outside(
              props.way?.({
                agent: state.agent,
                host: g.host,
                provider_id: g.provider_id,
                model: g.models[0].id,
                effort: '',
              }),
            );
          return (
            <div
              key={g.key}
              className="am-group"
              role="group"
              aria-label={g.title}
            >
              <button
                type="button"
                className="am-gh"
                aria-expanded={open}
                onClick={() =>
                  setState({
                    ...state,
                    open: { ...state.open, [g.key]: !open },
                  })
                }
              >
                <Icon name={open ? 'chevron-down' : 'chevron'} size={11} />
                <span className="mi-label">
                  {g.title}
                  {(!g.usable.ok || off) && (
                    <span className="mi-hint">{off ?? g.usable.note}</span>
                  )}
                </span>
              </button>
              {open &&
                g.models.map((m) => {
                  const p: ModelPick = {
                    agent: state.agent,
                    host: g.host,
                    provider_id: g.provider_id,
                    model: m.id,
                    effort:
                      current && takesEffort(state.agent) ? current.effort : '',
                  };
                  const checked =
                    current?.agent === p.agent &&
                    current.host === p.host &&
                    current.provider_id === p.provider_id &&
                    current.model === p.model;
                  const way = props.way?.(p);
                  const blocked = way?.go === 'no';
                  const asked =
                    state.pending?.provider_id === p.provider_id &&
                    state.pending.host === p.host &&
                    state.pending.model === p.model;
                  return (
                    <button
                      key={m.id}
                      type="button"
                      role="menuitemradio"
                      aria-checked={checked}
                      aria-disabled={blocked || undefined}
                      className={`am-model${blocked ? ' off' : ''}${asked ? ' on' : ''}`}
                      disabled={!g.usable.ok}
                      title={blocked ? way.title || way.note : undefined}
                      onClick={() =>
                        way && way.go !== 'now' && (!checked || outside(way))
                          ? setState({ ...state, pending: p })
                          : props.onPick(p)
                      }
                    >
                      <span className="mi-label">{m.label}</span>
                      <span className="pm-check">
                        {checked && <Icon name="check" size={14} />}
                      </span>
                    </button>
                  );
                })}
            </div>
          );
        })}
      </div>
      {pending && pending.way.go !== 'now' ? (
        <AskSwitch
          way={pending.way}
          onGo={() => props.onPick(pending.pick)}
          onNewTask={props.onNewTask && (() => props.onNewTask!(pending.pick))}
          onAct={props.onAct && ((act) => props.onAct!(act, state.agent))}
          onLimit={props.onLimit}
        />
      ) : (
        <div className="am-foot">
          {props.only && <div className="mi-note">{props.only.note}</div>}
          {current && takesEffort(current.agent) && (
            <div className="am-effort" role="group" aria-label="推理强度">
              <span className="mi-hint">推理强度</span>
              {efforts.map((e) => (
                <button
                  key={e}
                  type="button"
                  role="menuitemradio"
                  aria-checked={e === current.effort}
                  className={e === current.effort ? 'on' : ''}
                  onClick={() => props.onEffort(e)}
                >
                  {effortLabel[e]}
                </button>
              ))}
            </div>
          )}
          <button
            type="button"
            role="menuitem"
            className="am-manage"
            onClick={() => props.onManage(state.agent)}
          >
            <Icon name="settings" size={14} />
            <span className="mi-label">管理 Agent 配置…</span>
          </button>
        </div>
      )}
    </div>
  );
}

// AgentModelPicker is the composer's one "Agent · 模型" button (decision 0123).
export function AgentModelPicker(
  props: BodyProps & {
    // text is shown when there is no current pick.
    fallback: string;
    title: string;
    disabled?: boolean;
    className?: string;
    // summoned opens the menu at an agent, once for each new n.
    summoned?: { n: number; agent: AgentKind };
  },
) {
  const { at, setAt, trigger, menu, toggle } = usePopover(460);
  const [state, setState] = useState<BodyState>({
    agent: props.current?.agent ?? 'claude-code',
    open: {},
    pending: null,
  });
  const open = () => {
    if (!at)
      setState({
        agent: props.current?.agent ?? state.agent,
        open: {},
        pending: null,
      });
    toggle();
  };
  const close = () => setAt(null);
  const { summoned } = props;
  const came = useRef(summoned?.n);
  const call = useRef(() => {});
  call.current = () => {
    setState({ agent: summoned!.agent, open: {}, pending: null });
    if (!at) toggle();
  };
  useEffect(() => {
    if (!summoned || came.current === summoned.n) return;
    came.current = summoned.n;
    call.current();
  }, [summoned]);
  return (
    <>
      <button
        ref={trigger}
        type="button"
        className={`pick shrink ${props.className ?? ''}`}
        aria-label="Agent 和模型"
        aria-haspopup="menu"
        aria-expanded={!!at}
        title={props.title}
        disabled={props.disabled}
        onClick={open}
      >
        <Icon name="bot" size={13} />
        <span className="ell">
          {props.current
            ? pickLabel(props.current, props.place)
            : props.fallback}
        </span>
      </button>
      {at && (
        <div
          ref={menu}
          className="ctx-menu pick-menu am-menu"
          role="menu"
          aria-label="Agent 和模型"
          style={at}
        >
          <ModelMenuBody
            {...props}
            state={state}
            setState={setState}
            onPick={(p) => {
              close();
              props.onPick(p);
            }}
            onManage={(a) => {
              close();
              props.onManage(a);
            }}
            onAct={
              props.onAct &&
              ((act, agent) => {
                close();
                props.onAct!(act, agent);
              })
            }
            onLimit={
              props.onLimit &&
              ((category) => {
                close();
                props.onLimit!(category);
              })
            }
            onNewTask={
              props.onNewTask &&
              ((p) => {
                close();
                props.onNewTask!(p);
              })
            }
          />
        </div>
      )}
    </>
  );
}
