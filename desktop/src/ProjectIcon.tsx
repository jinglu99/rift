import { letterIcon } from '../../shared/projects';

export function ProjectIcon({
  name,
  size = 18,
}: {
  name: string;
  size?: number;
}) {
  const { letter, tone } = letterIcon(name);
  return (
    <span
      className={`pico t${tone}`}
      style={{ width: size, height: size, fontSize: Math.round(size * 0.6) }}
      aria-hidden
    >
      {letter}
    </span>
  );
}
