import { Icon } from './Icon';

// Tick is a checkbox drawn in ink: it belongs inside the label that names it. some: only part of what it covers is on.
export function Tick(props: {
  label?: string;
  checked: boolean;
  some?: boolean;
  disabled?: boolean;
  onChange: (on: boolean) => void;
}) {
  const some = !!props.some && !props.checked;
  return (
    <>
      <input
        type="checkbox"
        className="pv-cbin"
        aria-label={props.label}
        ref={(el) => {
          if (el) el.indeterminate = some;
        }}
        disabled={props.disabled}
        checked={props.checked}
        onChange={(e) => props.onChange(e.target.checked)}
      />
      <span className={`pv-cb${props.checked || some ? ' on' : ''}`}>
        {props.checked && <Icon name="check" size={11} />}
        {some && <i className="pv-cb-some" />}
      </span>
    </>
  );
}
