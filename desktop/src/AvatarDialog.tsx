import { useEffect, useRef, useState } from 'react';
import {
  avatarColors,
  avatarEmoji,
  avatarSide,
  avatarText,
  cropped,
  dragged,
  faceOf,
  wholePicture,
} from '../../shared/avatar';
import type { Avatar } from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';
import { LookFace } from './Face';
import { Icon } from './Icon';
import { Segmented } from './SettingRow';

const SHOWN = 120;
type Kind = 'text' | 'emoji' | 'image';

const isEmoji = (s: string) => /\p{Extended_Pictographic}/u.test(s);

// AvatarDialog has the user pick how a boss looks.
export function AvatarDialog(props: {
  name: string;
  avatar?: Avatar;
  // Resolves with why it did not work, or ''.
  onPick: (a: Avatar) => Promise<string>;
  onClose: () => void;
}) {
  const { name, avatar } = props;
  const [kind, setKind] = useState<Kind>(
    avatar?.image ? 'image' : isEmoji(avatar?.text ?? '') ? 'emoji' : 'text',
  );
  const [text, setText] = useState(
    avatar?.text && !isEmoji(avatar.text) ? avatar.text : '',
  );
  const [emoji, setEmoji] = useState(
    avatar?.text && isEmoji(avatar.text) ? avatar.text : avatarEmoji[0],
  );
  const [color, setColor] = useState(avatar?.color ?? 'ink');
  const [picture, setPicture] = useState<ImageBitmap>();
  const [crop, setCrop] = useState(wholePicture);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const canvas = useRef<HTMLCanvasElement>(null);
  const file = useRef<HTMLInputElement>(null);
  const from = useRef<{ x: number; y: number }>(undefined);

  useEffect(() => {
    const to = canvas.current?.getContext('2d');
    if (!to || !picture) return;
    const { side, left, top } = cropped(picture.width, picture.height, crop);
    to.fillStyle = 'white';
    to.fillRect(0, 0, avatarSide, avatarSide);
    to.imageSmoothingQuality = 'high';
    to.drawImage(picture, left, top, side, side, 0, 0, avatarSide, avatarSide);
  }, [picture, crop]);

  const open = async (f: File | undefined) => {
    if (!f) return;
    try {
      setPicture(await createImageBitmap(f));
      setCrop(wholePicture);
      setError('');
    } catch {
      setError('这张图片打不开，请换一张 PNG 或 JPEG');
    }
  };
  const pick: Avatar | undefined =
    kind === 'text'
      ? { text: avatarText(text), color }
      : kind === 'emoji'
        ? { text: emoji, color }
        : picture
          ? {}
          : avatar?.image
            ? { image: avatar.image }
            : undefined;
  const save = async (a: Avatar) => {
    setBusy(true);
    const said = await props.onPick(a);
    setBusy(false);
    if (said) setError(said);
    else props.onClose();
  };
  return (
    <ConfirmDialog
      title={`给${name}换头像`}
      body=""
      confirmLabel="用这个"
      disabled={busy || !pick}
      error={error}
      other={{
        label: '用名字里的字',
        onClick: () => void save({}),
      }}
      onConfirm={() => {
        if (kind === 'image' && picture && canvas.current)
          void save({
            image: canvas.current
              .toDataURL('image/jpeg', 0.9)
              .replace(/^[^,]*,/, ''),
          });
        else if (pick) void save(pick);
      }}
      onCancel={props.onClose}
    >
      <div className="av-pick">
        <div className="av-show">
          {kind === 'image' && picture ? (
            <canvas
              ref={canvas}
              width={avatarSide}
              height={avatarSide}
              style={{ width: SHOWN, height: SHOWN }}
              aria-label="拖动图片调整位置"
              onPointerDown={(e) => {
                e.currentTarget.setPointerCapture(e.pointerId);
                from.current = { x: e.clientX, y: e.clientY };
              }}
              onPointerMove={(e) => {
                const f = from.current;
                if (!f) return;
                from.current = { x: e.clientX, y: e.clientY };
                setCrop((c) =>
                  dragged(
                    picture.width,
                    picture.height,
                    c,
                    e.clientX - f.x,
                    e.clientY - f.y,
                    SHOWN,
                  ),
                );
              }}
              onPointerUp={() => (from.current = undefined)}
            />
          ) : (
            <LookFace look={faceOf(name, pick)} size={SHOWN} />
          )}
        </div>
        <div className="av-ways">
          <Segmented
            label="头像用什么"
            value={kind}
            options={[
              ['text', '字'],
              ['emoji', '表情'],
              ['image', '图片'],
            ]}
            onPick={setKind}
          />
          {kind === 'text' && (
            <input
              className="inp"
              aria-label="头像上的字"
              placeholder={`一两个字，不填就用“${faceOf(name, undefined).text}”`}
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
          )}
          {kind === 'emoji' && (
            <div className="av-emoji" role="radiogroup" aria-label="表情">
              {avatarEmoji.map((x) => (
                <button
                  key={x}
                  type="button"
                  role="radio"
                  aria-checked={x === emoji}
                  aria-label={x}
                  onClick={() => setEmoji(x)}
                >
                  {x}
                </button>
              ))}
              <input
                className="inp"
                aria-label="别的表情"
                placeholder="或者输入一个"
                value={avatarEmoji.includes(emoji) ? '' : emoji}
                onChange={(e) => {
                  const v = avatarText(e.target.value);
                  if (isEmoji(v)) setEmoji(v);
                }}
              />
            </div>
          )}
          {kind !== 'image' && (
            <div className="av-colors" role="radiogroup" aria-label="底色">
              {avatarColors.map((x) => (
                <button
                  key={x.id}
                  type="button"
                  role="radio"
                  aria-checked={x.id === color}
                  aria-label={x.name}
                  title={x.name}
                  className={`face c-${x.id}`}
                  onClick={() => setColor(x.id)}
                />
              ))}
            </div>
          )}
          {kind === 'image' && (
            <>
              <input
                ref={file}
                type="file"
                accept="image/png,image/jpeg,image/webp"
                aria-label="头像图片"
                hidden
                onChange={(e) => {
                  void open(e.target.files?.[0]);
                  e.target.value = '';
                }}
              />
              <button
                type="button"
                className="btn secondary"
                onClick={() => file.current?.click()}
              >
                <Icon name="plus" size={14} />
                {picture ? '换一张…' : '选图片…'}
              </button>
              {picture && (
                <label className="av-zoom">
                  大小
                  <input
                    type="range"
                    aria-label="放大图片"
                    min={1}
                    max={4}
                    step={0.05}
                    value={crop.zoom}
                    onChange={(e) =>
                      setCrop((c) => ({ ...c, zoom: Number(e.target.value) }))
                    }
                  />
                </label>
              )}
              <p>
                {picture
                  ? '在左边拖动图片，调整露出来的部分。'
                  : '会切成圆形，只存在你自己的设备上。'}
              </p>
            </>
          )}
        </div>
      </div>
    </ConfirmDialog>
  );
}
