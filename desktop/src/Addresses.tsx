import { useEffect, useRef, useState } from 'react';
import type { DeviceAddress } from '../../shared/types';
import { Icon } from './Icon';

// useCopied remembers which text was copied a moment ago, so what copied it can say so until that moment has passed.
export function useCopied(): [string, (text: string) => void] {
  const [copied, setCopied] = useState('');
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const copy = (text: string) => {
    void window.rift.copy(text).then(() => {
      setCopied(text);
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => setCopied(''), 1200);
    });
  };
  return [copied, copy];
}

// addressFrom is the small word after an address: where it comes from.
export const addressFrom = (a: DeviceAddress) =>
  a.kind === 'tailnet' ? 'tailnet' : (a.interface ?? '');

// AddressChips is the addresses a device reports of itself, one label each, to click for a copy (decision 0121).
export function AddressChips(props: { list: DeviceAddress[] }) {
  const [copied, copy] = useCopied();
  return (
    <div className="gr ip-row">
      IP 地址
      <span className="ips">
        {props.list.map((a, i) => (
          <button
            key={`${a.kind}:${a.interface ?? ''}:${i}`}
            type="button"
            className={`ip${copied === a.ip ? ' done' : ''}`}
            title="点击复制"
            aria-label={`复制 ${a.ip}`}
            onClick={() => copy(a.ip)}
          >
            {a.ip}
            {addressFrom(a) && <small>{addressFrom(a)}</small>}
            <Icon name={copied === a.ip ? 'check' : 'copy'} size={12} />
          </button>
        ))}
      </span>
    </div>
  );
}
