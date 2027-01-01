import { type ReactNode, useEffect, useState } from 'react';
import { bossPanelName } from '../../../shared/bosspanel';
import type { ReviewFile } from '../../../shared/review';
import { Icon } from '../Icon';
import { AddPanel } from './AddPanel';
import type { AgentEntry } from './agents';
import { AgentsPanel } from './AgentsPanel';
import type { BackgroundEntry } from '../../../shared/background';
import { BackgroundPanel } from './BackgroundPanel';
import type { Reveal } from '../../../shared/files';
import { FilesPanel } from './FilesPanel';
import { BrowserPanel } from './BrowserPanel';
import { panelName } from './catalog';
import { ReviewPanel } from './ReviewPanel';
import { SideQuestionPanel } from './SideQuestionPanel';
import { forgetTerminal, TerminalPanel } from './TerminalPanel';
import {
  closePanel,
  type PanelKind,
  type Panels,
  showAdd,
  showPanel,
} from './state';
import './panels.css';

// SidePanels is the right-hand sidebar: tabs for the panels this task opened, a + for more, and the active one.
export function SidePanels(props: {
  panels: Panels;
  onChange: (f: (p: Panels) => Panels) => void;
  // The page of the boss whose conversation this is beside; it cannot be closed (decision 0228).
  boss?: ReactNode;
  // What that page is called.
  bossName?: string;
  files: ReviewFile[];
  // Set while the task's full history is still loading for the review panel.
  reviewLoading?: boolean;
  reviewError?: string;
  onRetryReview?: () => void;
  agents: AgentEntry[];
  agentDetail: ReactNode;
  onOpenAgent: (path: string[]) => void;
  background: BackgroundEntry[];
  backgroundKey: string;
  onBackgroundKey: (key: string) => void;
  onStop: (toolUseId: string) => void;
  onShowAgent: (path: string[]) => void;
  detail: ReactNode;
  // The detail tab is named after what it shows: 命令 or 思考过程.
  detailName: string;
  // A changed file to open in the review panel.
  reviewFocus?: string | null;
  onReviewFocused?: () => void;
  device: string;
  deviceName: string;
  taskId: string;
  // Beside the conversation, over it, over the whole window, or in a window of its own.
  place: 'side' | 'over' | 'full' | 'window';
  title: string;
  onFull: (full: boolean) => void;
  // Moves the panels to a window of their own; absent where there are none.
  onPopOut?: () => void;
  // Back beside the conversation, from a window of their own.
  onDock: () => void;
  width: number;
  handle: ReactNode;
  reveal?: Reveal | null;
  onRevealed?: () => void;
  visit?: string | null;
  onVisited?: () => void;
}) {
  const { panels, onChange, place } = props;
  const [openFiles, setOpenFiles] = useState<ReadonlySet<string>>(new Set());
  const toggleFile = (path: string) =>
    setOpenFiles((s) => {
      const next = new Set(s);
      if (!next.delete(path)) next.add(path);
      return next;
    });
  const { reviewFocus, onReviewFocused } = props;
  useEffect(() => {
    if (!reviewFocus) return;
    setOpenFiles((s) => new Set(s).add(reviewFocus));
    onReviewFocused?.();
  }, [reviewFocus, onReviewFocused]);
  const name = (t: PanelKind) =>
    t === 'detail'
      ? props.detailName
      : t === 'boss'
        ? (props.bossName ?? bossPanelName)
        : panelName(t);
  const counts: Record<PanelKind, number | null> = {
    boss: null,
    files: null,
    review: props.files.length,
    agents: props.agents.length,
    background: props.background.length,
    side: null,
    browser: null,
    terminal: null,
    detail: null,
  };
  const close = (t: PanelKind) => {
    if (t === 'terminal') {
      forgetTerminal(props.device, props.taskId);
      void window.rift.closeTerminal(props.device, props.taskId);
    }
    onChange((p) => closePanel(p, t));
  };

  return (
    <aside
      className={`insp${place === 'side' ? '' : ` ${place}`}`}
      aria-label="右侧栏"
      style={
        place === 'side' || place === 'over'
          ? { width: props.width }
          : undefined
      }
    >
      {place === 'side' && props.handle}
      <div className="itabs">
        <div className="ptabs" role="tablist" aria-label="面板">
          {panels.tabs.map((t) => (
            <div
              key={t}
              className={`ptab${panels.active === t ? ' on' : ''}${t === 'boss' ? ' pinned' : ''}`}
            >
              <button
                role="tab"
                aria-selected={panels.active === t}
                onClick={() => onChange((p) => showPanel(p, t))}
              >
                {name(t)}{' '}
                {counts[t] !== null && (
                  <span className="tnum">{counts[t]}</span>
                )}
              </button>
              {t !== 'boss' && (
                <button
                  className="x"
                  aria-label={`关闭${name(t)}`}
                  title="关闭"
                  onClick={() => close(t)}
                >
                  <Icon name="close" size={12} />
                </button>
              )}
            </div>
          ))}
        </div>
        <button
          className={`ibtn icon${panels.active === null ? ' on' : ''}`}
          aria-label="添加面板"
          title="添加面板"
          onClick={() => onChange(showAdd)}
        >
          <Icon name="plus" />
        </button>
        {place === 'window' ? (
          <button className="hbtn sm" onClick={props.onDock}>
            <Icon name="panel" size={13} />
            放回
          </button>
        ) : (
          <>
            {place === 'full' ? (
              <button
                className="hbtn sm"
                title="退出全屏（Esc）"
                onClick={() => props.onFull(false)}
              >
                <Icon name="minimize" size={13} />
                退出全屏
              </button>
            ) : (
              <button
                className="ibtn icon"
                aria-label="全屏"
                title="全屏"
                onClick={() => props.onFull(true)}
              >
                <Icon name="maximize" />
              </button>
            )}
            {props.onPopOut && (
              <button
                className="ibtn icon"
                aria-label="在独立窗口打开"
                title="在独立窗口打开"
                onClick={props.onPopOut}
              >
                <Icon name="popout" />
              </button>
            )}
          </>
        )}
      </div>
      {place === 'window' && <div className="insp-title">{props.title}</div>}
      {panels.active === null && (
        <AddPanel onPick={(k) => onChange((p) => showPanel(p, k))} />
      )}
      {panels.active === 'boss' && (
        <div className="ppanel" role="tabpanel" aria-label={name('boss')}>
          {props.boss}
        </div>
      )}
      {panels.active === 'files' && (
        <div className="ppanel" role="tabpanel" aria-label="文件浏览器">
          <FilesPanel
            key={`${props.device}/${props.taskId}`}
            device={props.device}
            taskId={props.taskId}
            reveal={props.reveal}
            onRevealed={props.onRevealed}
          />
        </div>
      )}
      {panels.active === 'review' && (
        <div className="ppanel" role="tabpanel" aria-label="审查">
          {props.reviewError ? (
            <div className="insp-empty" role="alert">
              <span className="grow">
                没能加载全部改动：{props.reviewError}
              </span>
              <button className="hbtn" onClick={props.onRetryReview}>
                重试
              </button>
            </div>
          ) : props.reviewLoading ? (
            <div className="insp-empty" role="status">
              <span className="spin" />
              <span>正在加载全部改动…</span>
            </div>
          ) : (
            <ReviewPanel
              files={props.files}
              open={openFiles}
              onToggle={toggleFile}
            />
          )}
        </div>
      )}
      {panels.active === 'agents' && (
        <div className="ppanel" role="tabpanel" aria-label="子 agent">
          <AgentsPanel
            agents={props.agents}
            detail={props.agentDetail}
            onOpen={props.onOpenAgent}
          />
        </div>
      )}
      {panels.active === 'background' && (
        <div className="ppanel" role="tabpanel" aria-label="后台任务">
          <BackgroundPanel
            device={props.device}
            taskId={props.taskId}
            entries={props.background}
            openKey={props.backgroundKey}
            onOpenKey={props.onBackgroundKey}
            onStop={props.onStop}
            onOpenAgent={props.onShowAgent}
          />
        </div>
      )}
      {panels.active === 'side' && (
        <div className="ppanel" role="tabpanel" aria-label="侧边追问">
          <SideQuestionPanel device={props.device} taskId={props.taskId} />
        </div>
      )}
      {panels.active === 'browser' && (
        <div className="ppanel" role="tabpanel" aria-label="浏览器">
          <BrowserPanel
            device={props.device}
            deviceName={props.deviceName}
            taskId={props.taskId}
            visit={props.visit}
            onVisited={props.onVisited}
          />
        </div>
      )}
      {panels.active === 'detail' && (
        <div className="ppanel" role="tabpanel" aria-label={props.detailName}>
          {props.detail}
        </div>
      )}
      {panels.active === 'terminal' && (
        <div className="ppanel" role="tabpanel" aria-label="终端">
          <TerminalPanel device={props.device} taskId={props.taskId} />
        </div>
      )}
    </aside>
  );
}
