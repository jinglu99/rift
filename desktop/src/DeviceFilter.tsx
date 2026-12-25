import { useLayoutEffect, useRef, useState } from 'react';
import { fitting } from './fitchips';
import { Icon } from './Icon';
import { Menu } from './Menu';

export type FilterDevice = {
  id: string;
  name: string;
  online: boolean;
  // Tasks on it that need the user.
  waiting: number;
};

// As in app.css.
const GAP = 4;
const MORE = 28;

// A row of devices above the list: picking one shows only its tasks (decision 0130).
export function DeviceFilter(props: {
  devices: FilterDevice[];
  only: string | undefined;
  onOnly: (device: string | undefined) => void;
}) {
  const { devices, only, onOnly } = props;
  const ref = useRef<HTMLDivElement>(null);
  // How many pixels the row has, and each button in it needs.
  const [size, setSize] = useState<{ room: number; widths: number[] }>();
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);
  const measure = () => {
    const el = ref.current;
    if (!el) return;
    const next = {
      room: el.clientWidth,
      widths: [...el.querySelectorAll('[aria-pressed]')].map(
        (b) => b.getBoundingClientRect().width,
      ),
    };
    setSize((was) =>
      was?.room === next.room && was.widths.join() === next.widths.join()
        ? was
        : next,
    );
  };
  // Names and numbers change how wide they are, so after every render.
  useLayoutEffect(measure);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const picked = devices.findIndex((d) => d.id === only);
  const shown =
    size?.widths.length === devices.length + 1
      ? fitting({
          room: size.room,
          gap: GAP,
          all: size.widths[0],
          more: MORE,
          widths: size.widths.slice(1),
          picked,
        })
      : devices.map((_, i) => i);
  const rest = devices.filter((_, i) => !shown.includes(i));
  // As on the devices themselves, only while the list leaves their tasks out.
  const waits = (d: FilterDevice) =>
    only !== undefined && only !== d.id ? d.waiting : 0;
  const waiting = rest.reduce((sum, d) => sum + waits(d), 0);
  return (
    <>
      <div ref={ref} className="fchips" role="group" aria-label="只看一台设备">
        <button
          className={`fchip${only === undefined ? ' on' : ''}`}
          aria-pressed={only === undefined}
          onClick={() => onOnly(undefined)}
        >
          全部
        </button>
        {devices.map((d, i) => (
          <button
            key={d.id}
            className={`fchip${only === d.id ? ' on' : ''}${d.online ? '' : ' off'}${shown.includes(i) ? '' : ' fchip-rest'}`}
            aria-pressed={only === d.id}
            title={d.online ? d.name : `${d.name}（离线）`}
            onClick={() => onOnly(only === d.id ? undefined : d.id)}
          >
            <i className={`nd${d.online ? '' : ' hollow'}`} />
            <b>{d.name}</b>
            {waits(d) > 0 && (
              <span
                className="wait tnum"
                aria-label={`${d.waiting} 个等你处理`}
              >
                {d.waiting}
              </span>
            )}
          </button>
        ))}
        {rest.length > 0 && (
          <button
            className="fchip fchip-more"
            aria-label={`其他 ${rest.length} 台设备${waiting ? `，${waiting} 个等你处理` : ''}`}
            aria-haspopup="menu"
            aria-expanded={menu !== null}
            title="其他设备"
            onClick={(e) => {
              const r = e.currentTarget.getBoundingClientRect();
              setMenu(menu ? null : { x: r.left, y: r.bottom + 4 });
            }}
          >
            <Icon name="more" size={16} />
            {waiting > 0 && <i className="dot" />}
          </button>
        )}
      </div>
      {menu && rest.length > 0 && (
        <Menu
          x={menu.x}
          y={menu.y}
          label="其他设备"
          items={rest.map((d) => ({
            label: d.name,
            hint:
              [d.online ? '' : '离线', waits(d) ? `${waits(d)} 个等你处理` : '']
                .filter(Boolean)
                .join(' · ') || undefined,
            onPick: () => onOnly(d.id),
          }))}
          onClose={() => setMenu(null)}
        />
      )}
    </>
  );
}
