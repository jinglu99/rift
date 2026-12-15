import { planOf } from '../../shared/ask';
import type { Step } from '../../shared/state';
import { Markdown } from './Markdown';
import './cards.css';

// PlanCard asks the user to approve the plan Claude wrote; the composer text is the revision request.
export function PlanCard(props: {
  input: Record<string, unknown>;
  more: number;
  disabled: boolean;
  onApprove: () => void;
  onRevise: () => void;
}) {
  return (
    <div className="dock-perm dock-card" role="region" aria-label="计划审批">
      <span className="ic" style={{ height: 20 }}>
        <i className="aw" />
      </span>
      <div style={{ minWidth: 0 }}>
        <div className="h">
          计划已写好，等你确认
          <small>
            批准后开始动手
            {props.more > 0 ? `（还有 ${props.more} 个）` : ''}
          </small>
        </div>
        <div className="card-body plan md" aria-label="计划">
          <Markdown text={planOf(props.input) || '（计划是空的）'} />
        </div>
        <div className="acts">
          <button
            className="btn primary"
            onClick={props.onApprove}
            disabled={props.disabled}
          >
            批准并开始<span className="kbd">⌘↵</span>
          </button>
          <span style={{ flex: 1 }} />
          <button
            className="btn ghost"
            title="把下面输入框里的话作为修改意见交给 Claude"
            onClick={props.onRevise}
            disabled={props.disabled}
          >
            继续完善
          </button>
        </div>
      </div>
    </div>
  );
}

// PlanStepBody is the expanded 计划 step: the whole plan and what became of it.
export function PlanStepBody({ step }: { step: Step }) {
  return (
    <div className="step-plan">
      <div className="say md">
        <Markdown text={planOf(step.input)} />
      </div>
      {step.note && <div className="note">修改意见：{step.note}</div>}
    </div>
  );
}
