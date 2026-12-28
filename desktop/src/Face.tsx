import './boss.css';
import type { ReactNode } from 'react';
import { type Face as Look, faceOf } from '../../shared/avatar';
import type { Avatar } from '../../shared/types';

// Face is a boss's avatar: round, so that it is not taken for a project.
export function Face(props: {
  name: string;
  avatar?: Avatar;
  size?: number;
  // It cannot be reached now.
  gone?: boolean;
  // Said at its corner, such as that it waits.
  badge?: ReactNode;
}) {
  return (
    <LookFace
      look={faceOf(props.name, props.avatar)}
      size={props.size}
      gone={props.gone}
      badge={props.badge}
    />
  );
}

export function LookFace(props: {
  look: Look;
  size?: number;
  gone?: boolean;
  badge?: ReactNode;
}) {
  const { look, size = 32 } = props;
  const long =
    look.text.length > 1 && !/\p{Extended_Pictographic}/u.test(look.text);
  return (
    <span
      className={`face c-${look.color}${props.gone ? ' gone' : ''}`}
      style={{
        width: size,
        height: size,
        fontSize: Math.round(size * (long ? 0.34 : 0.46)),
      }}
      aria-hidden
    >
      {look.image ? (
        <img src={look.image} alt="" draggable={false} />
      ) : (
        look.text
      )}
      {props.badge}
    </span>
  );
}
