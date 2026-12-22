import { useEffect, useRef, useState } from 'react';

export type FilterDevice = {
  id: string;
  name: string;
  online: boolean;
  // Tasks on it that need the user.
  waiting: number;
};

// A row of devices above the list: picking one shows only its tasks (decision 0130).
export function DeviceFilter(props: {
  devices: FilterDevice[];
  only: string | undefined;
  onOnly: (device: string | undefined) => void;
}) {
  const { only, onOnly } = props;
  const ref = useRef<HTMLDivElement>(null);
  const [cut, setCut] = useState(false);
  const measure = () => {
    const el = ref.current;
    if (el) setCut(el.scrollLeft + el.clientWidth < el.scrollWidth - 1);
  };
  const names = props.devices.map((d) => d.name).join('\n');
  // After the numbers that come up beside the other devices have moved everything.
  useEffect(() => {
    ref.current
      ?.querySelector('[aria-pressed=true]')
      ?.scrollIntoView({ block: 'nearest', inline: 'center' });
  }, [only]);
  useEffect(measure, [names, only]);
  return (
    <div
      ref={ref}
      className={`fchips${cut ? ' cut' : ''}`}
      role="group"
      aria-label="只看一台设备"
      onScroll={measure}
      onWheel={(e) => {
        // A mouse wheel only goes up and down.
        if (e.deltaX === 0) e.currentTarget.scrollLeft += e.deltaY;
      }}
    >
      <button
        className={`fchip${only === undefined ? ' on' : ''}`}
        aria-pressed={only === undefined}
        onClick={() => onOnly(undefined)}
      >
        全部
      </button>
      {props.devices.map((d) => (
        <button
          key={d.id}
          className={`fchip${only === d.id ? ' on' : ''}${d.online ? '' : ' off'}`}
          aria-pressed={only === d.id}
          title={d.online ? d.name : `${d.name}（离线）`}
          onClick={() => onOnly(only === d.id ? undefined : d.id)}
        >
          <i className={`nd${d.online ? '' : ' hollow'}`} />
          <b>{d.name}</b>
          {only !== undefined && only !== d.id && d.waiting > 0 && (
            <span className="wait tnum" aria-label={`${d.waiting} 个等你处理`}>
              {d.waiting}
            </span>
          )}
        </button>
      ))}
    </div>
  );
}
