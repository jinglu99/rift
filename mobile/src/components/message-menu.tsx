import { useState } from 'react';
import { StyleSheet, Text } from 'react-native';

import { Button } from '@/components/button';
import { Sheet, SheetItem } from '@/components/sheet';
import { Parts } from '@/components/quotes';
import { copy } from '@/components/toast';
import { usePalette } from '@/theme/use-palette';

// One message the user has held a finger on.
export type Held = {
  text: string;
  // Has the message being written quote all of it, or a part.
  quote?(part?: string): void;
  // Going back to before it was sent; why says what keeps that from being done now.
  // edit changes the message and sends it again from there.
  rewind?: { go(): void; edit(): void; why?: string };
};

export function MessageMenu({ of, onClose }: { of: Held; onClose(): void }) {
  const c = usePalette();
  const [choosing, setChoosing] = useState(false);
  const [parting, setParting] = useState(false);
  if (parting)
    return (
      <Sheet label="引用哪一段" title="引用哪一段" onClose={onClose}>
        <Parts
          text={of.text}
          onPick={(part) => {
            onClose();
            of.quote?.(part);
          }}
        />
      </Sheet>
    );
  if (choosing)
    return (
      <Sheet label="选择文字" title="选择文字" onClose={onClose}>
        <Text selectable style={[styles.text, { color: c.text }]}>
          {of.text}
        </Text>
        <Button label="好了" onPress={onClose} />
      </Sheet>
    );
  return (
    <Sheet label="这条消息" onClose={onClose}>
      {of.quote && (
        <SheetItem
          label="引用"
          icon="quote"
          onPress={() => {
            onClose();
            of.quote!();
          }}
        />
      )}
      {of.quote && !!of.text && (
        <SheetItem
          label="选一段引用"
          icon="list"
          note="只引用其中一段"
          onPress={() => setParting(true)}
        />
      )}
      <SheetItem
        label="复制"
        icon="copy"
        disabled={!of.text}
        onPress={() => {
          onClose();
          void copy(of.text);
        }}
      />
      <SheetItem
        label="选择文字"
        icon="font"
        disabled={!of.text}
        onPress={() => setChoosing(true)}
      />
      {of.rewind && (
        <SheetItem
          label="编辑后重试"
          icon="pen"
          note="修改这条消息，从这里重新开始"
          why={of.rewind.why}
          disabled={!!of.rewind.why}
          onPress={() => {
            onClose();
            of.rewind!.edit();
          }}
        />
      )}
      {of.rewind && (
        <SheetItem
          label="回退到这里"
          icon="rewind"
          note="回到这条消息发出之前"
          why={of.rewind.why}
          disabled={!!of.rewind.why}
          onPress={() => {
            onClose();
            of.rewind!.go();
          }}
        />
      )}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  text: { fontSize: 16, lineHeight: 26, paddingBottom: 16 },
});
