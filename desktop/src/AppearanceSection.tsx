import { type Appearance, defaults, SIZE, widths, ZOOM } from './appearance';
import { presets } from '../../shared/palette';
import { FontPicker } from './FontPicker';
import { Icon } from './Icon';
import { PageHead } from './PageHead';
import { clientKind, isWeb } from './platform';
import { Segmented, SettingRow, Stepper } from './SettingRow';
import { categoryDesc } from '../../shared/settingsnav';

const builtIn = { light: '#f9f9f6', dark: '#121212' };

function Backgrounds(props: {
  mode: 'light' | 'dark';
  label: string;
  value: string;
  onPick: (color: string) => void;
}) {
  const { mode, value } = props;
  const own = value !== '' && !presets[mode].some(([, c]) => c === value);
  return (
    <div
      className="swatches"
      role="radiogroup"
      aria-label={`${props.label}的背景颜色`}
    >
      {[['默认', ''], ...presets[mode]].map(([name, color]) => (
        <button
          key={name}
          type="button"
          role="radio"
          className={`swatch${value === color ? ' on' : ''}`}
          aria-checked={value === color}
          aria-label={name}
          title={name}
          style={{ background: color || builtIn[mode] }}
          onClick={() => props.onPick(color)}
        />
      ))}
      <label
        className={`swatch own${own ? ' on' : ''}`}
        title="自定义颜色"
        style={own ? { background: value } : undefined}
      >
        <input
          type="color"
          aria-label={`${props.label}的自定义颜色`}
          value={value || builtIn[mode]}
          onChange={(e) => props.onPick(e.target.value)}
        />
      </label>
    </div>
  );
}

// AppearanceSection is the 界面 page: every change shows at once, on the page itself and in its preview.
export function AppearanceSection(props: {
  value: Appearance;
  onChange: (a: Appearance) => void;
}) {
  const a = props.value;
  const set = (part: Partial<Appearance>) => props.onChange({ ...a, ...part });
  const same = (Object.keys(defaults) as (keyof Appearance)[]).every(
    (k) => a[k] === defaults[k],
  );
  return (
    <>
      <PageHead title="界面" desc={categoryDesc('appearance', clientKind())}>
        <button
          className="btn secondary sm"
          disabled={same}
          onClick={() => props.onChange(defaults)}
        >
          <Icon name="refresh" size={13} />
          恢复默认
        </button>
      </PageHead>
      <div className="look-demo" aria-label="预览">
        <div className="me">登录偶尔会失败，查一下原因</div>
        <div className="say md">
          <p>
            判断过期时用的是本机时钟，改成留出 <code>30s</code> 余量就好了。
          </p>
        </div>
      </div>
      <section aria-label="字体">
        <div className="gh">字体</div>
        <div className="grp">
          <SettingRow label="界面字体">
            <FontPicker
              label="界面字体"
              value={a.font}
              builtIn="系统默认"
              onPick={(font) => set({ font })}
            />
          </SettingRow>
          <SettingRow label="代码字体" desc="代码、命令、终端和文件改动">
            <FontPicker
              label="代码字体"
              value={a.mono}
              builtIn="系统默认"
              onPick={(mono) => set({ mono })}
            />
          </SettingRow>
          <SettingRow label="对话字号" desc="你和 Agent 的消息">
            <Stepper
              label="对话字号"
              value={a.size}
              range={SIZE}
              onPick={(size) => set({ size })}
            />
          </SettingRow>
          {!isWeb() && (
            <SettingRow label="界面缩放" desc="按钮、列表、对话一起变大变小">
              <Stepper
                label="界面缩放"
                value={a.zoom}
                unit="%"
                range={ZOOM}
                onPick={(zoom) => set({ zoom })}
              />
            </SettingRow>
          )}
        </div>
      </section>
      <section aria-label="背景颜色">
        <div className="gh">背景颜色</div>
        <div className="grp">
          {(
            [
              ['light', '浅色模式'],
              ['dark', '深色模式'],
            ] as const
          ).map(([mode, label]) => (
            <SettingRow key={mode} label={label}>
              <Backgrounds
                mode={mode}
                label={label}
                value={a[mode]}
                onPick={(c) => set({ [mode]: c })}
              />
            </SettingRow>
          ))}
        </div>
        <div className="gh-note">
          浅色还是深色跟随系统。颜色太深或太浅、文字会看不清时，会自动调整一点。
        </div>
      </section>
      <section aria-label="布局">
        <div className="gh">布局</div>
        <div className="grp">
          <SettingRow label="对话宽度" desc="窗口够宽时才看得出差别">
            <Segmented
              label="对话宽度"
              value={a.width}
              options={widths}
              onPick={(width) => set({ width })}
            />
          </SettingRow>
        </div>
      </section>
    </>
  );
}
