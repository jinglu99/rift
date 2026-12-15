import './cards.css';

// EnterPlanCard asks whether Claude may plan first; declining sends the composer text along.
export function EnterPlanCard(props: {
  more: number;
  disabled: boolean;
  onApprove: () => void;
  onDecline: () => void;
}) {
  return (
    <div
      className="dock-perm dock-card"
      role="region"
      aria-label="进入计划模式"
    >
      <span className="ic" style={{ height: 20 }}>
        <i className="aw" />
      </span>
      <div style={{ minWidth: 0 }}>
        <div className="h">
          Claude 想先出计划
          <small>
            计划写好后会交给你确认，确认前不改文件
            {props.more > 0 ? `（还有 ${props.more} 个）` : ''}
          </small>
        </div>
        <div className="acts">
          <button
            className="btn primary"
            onClick={props.onApprove}
            disabled={props.disabled}
          >
            好，先出计划<span className="kbd">⌘↵</span>
          </button>
          <span style={{ flex: 1 }} />
          <button
            className="btn ghost"
            title="不进计划模式，直接开始做；下面输入框里的话会一起交给 Claude"
            onClick={props.onDecline}
            disabled={props.disabled}
          >
            不用，直接做
          </button>
        </div>
      </div>
    </div>
  );
}
