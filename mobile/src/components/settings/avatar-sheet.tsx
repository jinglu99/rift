import { avatarColors, avatarEmoji, avatarText } from '@shared/avatar';
import type { Avatar } from '@shared/types';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Face } from '@/components/bosses';
import { Button } from '@/components/button';
import { Field, Note, Problem } from '@/components/setting-page';
import { Segments, Sheet } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { pickAvatar } from '@/rift/files';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Kind = 'text' | 'emoji' | 'image';
const isEmoji = (s = '') => /\p{Extended_Pictographic}/u.test(s);

// AvatarSheet has the user pick how a boss looks.
export function AvatarSheet(props: {
  name: string;
  avatar?: Avatar;
  // Resolves with why it did not work, or null.
  onPick(a: Avatar): Promise<string | null>;
  onClose(): void;
}) {
  const { name, avatar } = props;
  const c = usePalette();
  const [kind, setKind] = useState<Kind>(
    avatar?.image ? 'image' : isEmoji(avatar?.text) ? 'emoji' : 'text',
  );
  const [text, setText] = useState(isEmoji(avatar?.text) ? '' : avatar?.text);
  const [emoji, setEmoji] = useState(
    isEmoji(avatar?.text) ? avatar?.text : avatarEmoji[0],
  );
  const [color, setColor] = useState(avatar?.color ?? 'ink');
  const [image, setImage] = useState(avatar?.image);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const pick: Avatar =
    kind === 'image'
      ? { image }
      : { text: kind === 'emoji' ? emoji : avatarText(text ?? ''), color };
  const save = async (a: Avatar) => {
    setBusy(true);
    const e = await props.onPick(a);
    setBusy(false);
    if (e) setError(e);
    else props.onClose();
  };
  const choose = async () => {
    try {
      const got = await pickAvatar();
      if (got) setImage(got);
      setError('');
    } catch {
      setError('这张图片打不开，请换一张');
    }
  };
  const ring = (on: boolean) => ({ borderColor: on ? c.text : 'transparent' });
  return (
    <Sheet label="换头像" title={`给${name}换头像`} onClose={props.onClose}>
      <View style={styles.show}>
        <Face name={name} avatar={pick} size={96} />
      </View>
      <Segments
        label="头像用什么"
        options={
          [
            ['text', '字'],
            ['emoji', '表情'],
            ['image', '图片'],
          ] as const
        }
        value={kind}
        onPick={(k: Kind) => setKind(k)}
      />
      {kind === 'text' && (
        <Field
          label="一两个字，不填就用名字的最后一个字"
          value={text}
          onChangeText={setText}
        />
      )}
      {kind === 'emoji' && (
        <View accessibilityRole="radiogroup" style={styles.grid}>
          {avatarEmoji.map((x) => (
            <Pressable
              key={x}
              accessibilityRole="radio"
              accessibilityLabel={x}
              accessibilityState={{ checked: x === emoji }}
              onPress={() => setEmoji(x)}
              style={[styles.cell, ring(x === emoji)]}
            >
              <Text allowFontScaling={false} style={styles.emoji}>
                {x}
              </Text>
            </Pressable>
          ))}
        </View>
      )}
      {kind === 'image' ? (
        <>
          <Button
            label={image ? '换一张' : '选图片'}
            onPress={() => void choose()}
          />
          <Note>会切成圆形，只存在你自己的设备上。</Note>
        </>
      ) : (
        <View
          accessibilityRole="radiogroup"
          accessibilityLabel="底色"
          style={styles.grid}
        >
          {avatarColors.map((x) => (
            <Pressable
              key={x.id}
              accessibilityRole="radio"
              accessibilityLabel={x.name}
              accessibilityState={{ checked: x.id === color }}
              onPress={() => setColor(x.id)}
              style={[styles.cell, ring(x.id === color)]}
            >
              <Face name="　" avatar={{ color: x.id }} size={32} />
            </Pressable>
          ))}
        </View>
      )}
      <Problem>{error}</Problem>
      <Button
        label="用这个"
        primary
        busy={busy}
        disabled={kind === 'image' && !image}
        onPress={() => void save(pick)}
      />
      <TextButton label="用名字里的字" quiet onPress={() => void save({})} />
    </Sheet>
  );
}

const styles = StyleSheet.create({
  show: { alignItems: 'center', paddingVertical: space.md },
  grid: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    justifyContent: 'center',
    paddingVertical: space.sm,
  },
  cell: {
    alignItems: 'center',
    justifyContent: 'center',
    width: 44,
    height: 44,
    borderWidth: 2,
    borderRadius: 22,
  },
  emoji: { fontSize: 24 },
});
