import { Icon } from '../Icon';
import { catalog } from './catalog';
import type { PanelKind } from './state';

// AddPanel is the page listing the panels a task can open on the right.
export function AddPanel({ onPick }: { onPick: (kind: PanelKind) => void }) {
  return (
    <div className="addp" role="region" aria-label="添加面板">
      <div className="addp-eyebrow">右侧栏</div>
      <h2 className="addp-title">添加面板</h2>
      <p className="addp-desc">
        在右侧追问、查看文件或使用工具，与主任务并行工作。
      </p>
      <div className="addp-list">
        {catalog.map((c) => (
          <button
            key={c.name}
            className="addp-row"
            disabled={!c.kind}
            onClick={() => c.kind && onPick(c.kind)}
          >
            <span className="addp-ic">
              <Icon name={c.icon} size={16} />
            </span>
            <span className="addp-text">
              <span className="addp-name">{c.name}</span>
              <span className="addp-sub">{c.kind ? c.desc : '即将推出'}</span>
            </span>
            {c.kind && c.shortcut && <span className="kbd">{c.shortcut}</span>}
            {c.kind && <Icon name="chevron" />}
          </button>
        ))}
      </div>
      <div className="addp-foot">也可通过顶部 + 按钮选择面板</div>
    </div>
  );
}
