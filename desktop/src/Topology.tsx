import { useState } from 'react';
import { topology, type TopoNode } from '../../shared/devices';
import { deviceIcon } from './Devices';
import { Icon } from './Icon';
import type { Device } from '../../shared/types';

// Canvas x positions, in the 820-wide coordinate system the svg scales from (artboard settings-redesign topo-graph).
const W = 820;
const cx = W / 2;
const ring = 56;
const offTile = 200;
const onTile = 640;
const tile = 40;

const short = (s: string, n: number) => {
  const cs = Array.from(s);
  return cs.length > n ? `${cs.slice(0, n - 1).join('')}…` : s;
};

const wayClass = (d: Device) =>
  d.path === 'direct'
    ? 'direct'
    : d.path === 'tailnet_relay'
      ? 'ts'
      : d.path === 'server_relay'
        ? 'srv'
        : 'unk';

function Node(props: {
  n: TopoNode;
  side: 'off' | 'on';
  onOpen: (device: string) => void;
}) {
  const { n, side } = props;
  const name = n.d.info.name || n.d.info.device_id;
  const x = side === 'on' ? onTile : offTile;
  const open = () => props.onOpen(n.d.info.device_id);
  return (
    <g
      className={`tn ${side}`}
      role="button"
      tabIndex={0}
      aria-label={`打开 ${name}`}
      onClick={open}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          open();
        }
      }}
    >
      <title>{name}</title>
      <rect
        className="tn-tile"
        x={x - tile / 2}
        y={n.y - tile / 2}
        width={tile}
        height={tile}
        rx={11}
      />
      <g transform={`translate(${x - 9} ${n.y - 9})`}>
        <Icon name={deviceIcon(n.d)} size={18} />
      </g>
      <text
        className="tn-n"
        x={side === 'on' ? x + tile / 2 + 12 : x - tile / 2 - 14}
        y={n.y - 3}
        textAnchor={side === 'on' ? 'start' : 'end'}
      >
        {short(name, side === 'on' ? 14 : 12)}
      </text>
      <text
        className="tn-s"
        x={side === 'on' ? x + tile / 2 + 12 : x - tile / 2 - 14}
        y={n.y + 13}
        textAnchor={side === 'on' ? 'start' : 'end'}
      >
        {n.sub}
      </text>
    </g>
  );
}

// How this computer reaches each of the other devices (DS-6): offline ones on the left, online ones on the right
// grouped by the way, each line saying the way and the latest round trip.
export function Topology(props: {
  devices: Device[];
  now: Date;
  onOpen: (device: string) => void;
}) {
  const [showOff, setShowOff] = useState(true);
  const t = topology(props.devices, props.now, showOff);
  const me = props.devices.find((d) => d.local);
  const off = t.offline?.nodes.length ?? 0;
  const empty = !t.groups.length && !off && !t.hiddenOffline;
  return (
    <section className="topo" aria-label="设备连接拓扑">
      {empty ? (
        <p className="topo-empty">
          还没有其他设备。在其他电脑上登录同一个账号后，这里会画出它们怎么连到这台电脑。
        </p>
      ) : (
        <svg
          viewBox={`0 0 ${W} ${t.height}`}
          width="100%"
          aria-label="本机到其他设备的连接"
        >
          {t.offline?.nodes.map((n) => (
            <path
              key={`e-${n.d.info.device_id}`}
              className="te gone"
              d={`M${offTile + tile / 2 + 2},${n.y} C${offTile + 90},${n.y} ${offTile + 90},${t.cy} ${cx - ring - 2},${t.cy}`}
            />
          ))}
          {t.groups.flatMap((g) =>
            g.nodes.map((n) => (
              <path
                key={`e-${n.d.info.device_id}`}
                className={`te ${wayClass(n.d)}`}
                d={`M${cx + ring + 2},${t.cy} C${cx + 140},${t.cy} ${cx + 120},${n.y} ${onTile - tile / 2 - 2},${n.y}`}
              />
            )),
          )}
          {t.offline && (
            <text
              className="tg"
              x={offTile + tile / 2}
              y={t.offline.y + 14}
              textAnchor="end"
            >
              {t.offline.title}
            </text>
          )}
          {t.offline?.nodes.map((n) => (
            <Node
              key={n.d.info.device_id}
              n={n}
              side="off"
              onOpen={props.onOpen}
            />
          ))}
          {t.groups.map((g) => (
            <text
              key={g.title}
              className="tg"
              x={onTile + tile / 2 + 12}
              y={g.y + 14}
            >
              {g.title}
            </text>
          ))}
          {t.groups.flatMap((g) =>
            g.nodes.map((n) =>
              n.label ? (
                <text
                  key={`l-${n.d.info.device_id}`}
                  className={`tl ${wayClass(n.d)}`}
                  x={onTile - tile / 2 - 10}
                  y={n.y > t.cy ? n.y + 17 : n.y - 8}
                  textAnchor="end"
                >
                  {n.label}
                </text>
              ) : null,
            ),
          )}
          {t.groups.flatMap((g) =>
            g.nodes.map((n) => (
              <Node
                key={n.d.info.device_id}
                n={n}
                side="on"
                onOpen={props.onOpen}
              />
            )),
          )}
          <g
            className="tn me"
            role="button"
            tabIndex={0}
            aria-label="打开本机"
            onClick={() => props.onOpen('')}
            onKeyDown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault();
                props.onOpen('');
              }
            }}
          >
            <circle className="tme-ring" cx={cx} cy={t.cy} r={ring} />
            <circle className="tme-fill" cx={cx} cy={t.cy} r={ring - 9} />
            <g transform={`translate(${cx - 15} ${t.cy - 15})`}>
              <Icon name={me ? deviceIcon(me) : 'laptop'} size={30} />
            </g>
            <text className="tme-n" x={cx} y={t.cy + ring + 24}>
              {short(me?.info.name ?? '本机', 16)}
            </text>
            <text className="tn-s" x={cx} y={t.cy + ring + 42}>
              本机
            </text>
          </g>
        </svg>
      )}
      <div className="topo-foot">
        <span>连接方式会自动切换，延迟是最近一次测量的往返时间</span>
        {(off > 0 || t.hiddenOffline > 0) && (
          <button className="btn ghost" onClick={() => setShowOff(!showOff)}>
            {showOff ? '收起离线设备' : `显示离线设备（${t.hiddenOffline} 台）`}
          </button>
        )}
      </div>
    </section>
  );
}
