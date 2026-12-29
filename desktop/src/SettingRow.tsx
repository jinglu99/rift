import type { ReactNode } from 'react';

// SettingRow is one setting: its name, a line about it, and its control on the right.
export function SettingRow(props: {
  label: string;
  desc?: string;
  // It is not as it usually is.
  changed?: boolean;
  children: ReactNode;
}) {
  return (
    <div className="gr">
      <div className="gr-l">
        {props.changed && (
          <i className="gr-changed" role="img" aria-label="改过" title="改过" />
        )}
        {props.label}
        {props.desc && <div className="gr-d">{props.desc}</div>}
      </div>
      <span className="grow" />
      {props.children}
    </div>
  );
}

export function Segmented<T extends string>(props: {
  label: string;
  value: T;
  options: readonly (readonly [T, string])[];
  disabled?: boolean;
  onPick: (v: T) => void;
}) {
  return (
    <div className="pv-seg" role="radiogroup" aria-label={props.label}>
      {props.options.map(([v, text]) => (
        <button
          key={v}
          type="button"
          role="radio"
          aria-checked={v === props.value}
          className={v === props.value ? 'on' : ''}
          disabled={props.disabled}
          onClick={() => props.onPick(v)}
        >
          {text}
        </button>
      ))}
    </div>
  );
}

export function Stepper(props: {
  label: string;
  value: number;
  unit?: string;
  range: { min: number; max: number; step: number };
  onPick: (v: number) => void;
}) {
  const { value, range } = props;
  return (
    <div className="stepper" role="group" aria-label={props.label}>
      <button
        type="button"
        aria-label={`减小${props.label}`}
        disabled={value <= range.min}
        onClick={() => props.onPick(Math.max(range.min, value - range.step))}
      >
        −
      </button>
      <output className="tnum">
        {value}
        {props.unit}
      </output>
      <button
        type="button"
        aria-label={`增大${props.label}`}
        disabled={value >= range.max}
        onClick={() => props.onPick(Math.min(range.max, value + range.step))}
      >
        +
      </button>
    </div>
  );
}
