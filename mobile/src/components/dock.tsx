import type { PermissionDecisionRequest } from '@shared/types';
import { type ReactNode, useState } from 'react';
import {
  StyleSheet,
  Text,
  TextInput,
  type TextInputProps,
  View,
} from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { Button } from '@/components/button';
import { usePanes } from '@/layout/panes';
import { drop, useKept } from '@/rift/kept';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// The widest a line of a conversation gets.
export const LINE = 680;

// Dock is what floats at the bottom of a conversation: the message box, or what waits for an answer.
export function Dock({ children }: { children: ReactNode }) {
  const c = usePalette();
  const { split } = usePanes();
  return (
    <View style={[styles.place, split && styles.wide]}>
      <View
        style={[
          styles.dock,
          { backgroundColor: c.surface, boxShadow: shadow.dock },
        ]}
      >
        {children}
      </View>
    </View>
  );
}

// DockHead says what is asked of the user.
export function DockHead(props: { title: string; note: string }) {
  const c = usePalette();
  return (
    <View style={styles.head}>
      <AwaitingDot />
      <Text
        accessibilityRole="header"
        numberOfLines={2}
        style={[styles.title, { color: c.text }]}
      >
        {props.title}
      </Text>
      <Text style={[styles.note, { color: c.textTertiary }]}>{props.note}</Text>
    </View>
  );
}

export function DockError({ children }: { children: string }) {
  const c = usePalette();
  if (!children) return null;
  return (
    <Text
      accessibilityRole="alert"
      style={[styles.note, { color: c.textError }]}
    >
      {children}
    </Text>
  );
}

export function DockInput(props: TextInputProps) {
  const c = usePalette();
  return (
    <TextInput
      placeholderTextColor={c.textTertiary}
      {...props}
      style={[
        styles.input,
        { color: c.text, backgroundColor: c.bg },
        props.style,
      ]}
    />
  );
}

// waitNote says why nothing moves; more is how many other requests wait after this one.
export const waitNote = (online: boolean, more: number, says = '任务暂停中') =>
  !online
    ? '设备离线，重新上线后才能处理'
    : more > 0
      ? `${says}，后面还有 ${more} 个`
      : says;

export type Respond = (
  req: PermissionDecisionRequest,
) => Promise<string | null>;

// useRespond runs one answer at a time and keeps why it failed.
export function useRespond(onRespond: Respond) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const respond = async (req: PermissionDecisionRequest) => {
    setBusy(true);
    setError('');
    const err = await onRespond(req);
    setBusy(false);
    if (err) setError(err);
    return !err;
  };
  return { busy, error, respond };
}

// Say takes the place of the buttons while the user writes what goes with their answer.
export function Say(props: {
  // Where what is written is kept until it is sent.
  keep: string;
  label: string;
  placeholder: string;
  send: string;
  disabled: boolean;
  onSend(text: string): Promise<boolean>;
  onCancel(): void;
}) {
  const [text, setText] = useKept(props.keep, () => '');
  const said = text.trim();
  return (
    <>
      <DockInput
        accessibilityLabel={props.label}
        autoFocus
        multiline
        value={text}
        onChangeText={setText}
        editable={!props.disabled}
        placeholder={props.placeholder}
        style={styles.tall}
      />
      <View style={dockStyles.pair}>
        <Button label="取消" onPress={props.onCancel} style={dockStyles.less} />
        <Button
          label={props.send}
          primary
          disabled={props.disabled || !said}
          onPress={() =>
            void props.onSend(said).then((sent) => {
              if (sent) drop(props.keep);
            })
          }
          style={dockStyles.more}
        />
      </View>
    </>
  );
}

export const dockStyles = StyleSheet.create({
  // The two answers; the likely one is the wider.
  pair: { flexDirection: 'row', gap: space.sm },
  less: { flex: 1 },
  more: { flex: 1.6 },
  // What scrolls when there is more than fits.
  scroll: { flexGrow: 0, flexShrink: 1 },
  small: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    justifyContent: 'space-between',
    marginTop: -space.xs,
    marginBottom: -space.sm,
    marginHorizontal: -space.sm,
  },
});

const styles = StyleSheet.create({
  place: { flexShrink: 1, maxHeight: '76%', padding: space.md, paddingTop: 0 },
  wide: { paddingHorizontal: 20, paddingBottom: 20 },
  dock: {
    flexShrink: 1,
    width: '100%',
    maxWidth: LINE,
    alignSelf: 'center',
    borderRadius: radius.sheet,
    padding: space.lg,
    gap: space.md,
  },
  head: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  title: { flex: 1, fontSize: 16, lineHeight: 22, fontWeight: '600' },
  note: { fontSize: 13, lineHeight: 18, flexShrink: 1 },
  input: {
    minHeight: 48,
    borderRadius: radius.container,
    paddingHorizontal: 14,
    fontSize: 16,
  },
  tall: {
    maxHeight: 140,
    lineHeight: 22,
    paddingVertical: space.md,
    textAlignVertical: 'top',
  },
});
