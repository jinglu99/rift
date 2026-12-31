import type { ReactNode } from 'react';
import {
  KeyboardAvoidingView,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  type TextInputProps,
  View,
} from 'react-native';

import { Icon, type IconName } from '@/components/icon';
import { goBack } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function SettingPage(props: {
  title: string;
  sub?: string;
  // One of the pages another setting leads to, which has a way back to that also beside the list.
  below?: boolean;
  right?: ReactNode;
  // Stays at the bottom while the rest scrolls.
  foot?: ReactNode;
  children: ReactNode;
}) {
  const { split } = usePanes();
  return (
    <Page>
      <PageHead
        title={props.title}
        sub={props.sub}
        back={split && !props.below ? false : { go: goBack }}
        right={props.right}
      />
      <KeyboardAvoidingView behavior="padding" style={styles.fill}>
        <ScrollView
          keyboardShouldPersistTaps="handled"
          contentContainerStyle={styles.body}
        >
          {props.children}
        </ScrollView>
        {props.foot}
      </KeyboardAvoidingView>
    </Page>
  );
}

// Group is what belongs together, under a name; note says what it does.
export function Group(props: {
  title?: string;
  note?: string;
  children: ReactNode;
}) {
  return (
    <View accessibilityLabel={props.title} style={styles.group}>
      {!!props.title && <Heading>{props.title}</Heading>}
      {props.children}
      {!!props.note && <Note>{props.note}</Note>}
    </View>
  );
}

export function Heading({ children }: { children: string }) {
  const c = usePalette();
  return (
    <Text
      accessibilityRole="header"
      style={[styles.heading, { color: c.textSecondary }]}
    >
      {children}
    </Text>
  );
}

export function Note({ children }: { children: string }) {
  const c = usePalette();
  return (
    <Text style={[styles.note, { color: c.textTertiary }]}>{children}</Text>
  );
}

// Problem is why something did not work, where it was asked for.
export function Problem({ children }: { children?: string | null }) {
  const c = usePalette();
  if (!children) return null;
  return (
    <Text
      accessibilityRole="alert"
      style={[styles.problem, { color: c.textError }]}
    >
      {children}
    </Text>
  );
}

// Fact is something to know that cannot be changed here.
export function Fact(props: { name: string; value: string; warn?: boolean }) {
  const c = usePalette();
  return (
    <View style={[styles.fact, { borderBottomColor: c.separator }]}>
      <Text style={[styles.name, { color: c.text }]}>{props.name}</Text>
      <Text
        selectable
        style={[
          styles.value,
          { color: props.warn ? c.textAttention : c.textSecondary },
        ]}
      >
        {props.value}
      </Text>
    </View>
  );
}

// Entry leads somewhere or does something: a line with its name, what it is set to and what is said of it.
export function Entry(props: {
  label: string;
  icon?: IconName;
  mark?: ReactNode;
  value?: string;
  note?: string;
  // The note is a path or an address.
  mono?: boolean;
  // Nothing of it is cut off, however large the letters are.
  whole?: boolean;
  warn?: boolean;
  danger?: boolean;
  disabled?: boolean;
  selected?: boolean;
  // What is at its end instead of the arrow.
  end?: ReactNode;
  // Without it there is only something to see.
  onPress?(): void;
}) {
  const c = usePalette();
  const off = !!props.disabled || !props.onPress;
  const color = props.danger ? c.textError : c.text;
  return (
    <View style={[styles.line, { borderBottomColor: c.separator }]}>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={[props.label, props.value]
          .filter(Boolean)
          .join('，')}
        accessibilityState={{ disabled: off }}
        disabled={off}
        onPress={props.onPress}
        style={({ pressed }) => [
          styles.entry,
          { opacity: props.disabled ? 0.45 : pressed ? 0.5 : 1 },
        ]}
      >
        {props.icon && <Icon name={props.icon} size={20} color={color} />}
        {props.mark}
        <View style={styles.words}>
          <Text style={[styles.name, { color }]}>{props.label}</Text>
          {!!props.note && (
            <Text
              numberOfLines={props.whole ? undefined : 3}
              style={[
                styles.under,
                props.mono && styles.mono,
                { color: props.warn ? c.textAttention : c.textTertiary },
              ]}
            >
              {props.note}
            </Text>
          )}
        </View>
        {!!props.value && (
          <Text
            numberOfLines={props.whole ? undefined : 2}
            style={[styles.now, { color: c.textSecondary }]}
          >
            {props.value}
          </Text>
        )}
        {props.end === undefined && !props.danger && !!props.onPress && (
          <Icon name="chevron" size={17} color={c.textTertiary} />
        )}
      </Pressable>
      {props.end}
    </View>
  );
}

// Field is something to type, under its name.
export function Field(
  props: {
    label: string;
    // Said under it.
    help?: string;
    mono?: boolean;
    bad?: boolean;
  } & Pick<
    TextInputProps,
    | 'value'
    | 'onChangeText'
    | 'placeholder'
    | 'multiline'
    | 'secureTextEntry'
    | 'autoFocus'
    | 'editable'
    | 'maxLength'
    | 'onSubmitEditing'
    | 'onBlur'
    | 'keyboardType'
    | 'autoComplete'
  >,
) {
  const c = usePalette();
  const { label, help, mono, bad, ...input } = props;
  return (
    <View style={styles.field}>
      <Text style={[styles.label, { color: c.textSecondary }]}>{label}</Text>
      <TextInput
        accessibilityLabel={label}
        autoCapitalize="none"
        autoCorrect={!mono && !input.secureTextEntry}
        placeholderTextColor={c.textTertiary}
        {...input}
        style={[
          styles.input,
          input.multiline && styles.multi,
          mono && styles.mono,
          {
            color: c.text,
            backgroundColor: c.fill,
            opacity: input.editable === false ? 0.55 : 1,
          },
        ]}
      />
      {!!help && (
        <Text
          style={[styles.under, { color: bad ? c.textError : c.textTertiary }]}
        >
          {help}
        </Text>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
  body: {
    width: '100%',
    maxWidth: 640,
    paddingHorizontal: 20,
    paddingBottom: space.xl,
  },
  group: { paddingTop: space.sm },
  heading: {
    fontSize: 14,
    lineHeight: 20,
    fontWeight: '600',
    paddingTop: space.lg,
    paddingBottom: space.xs,
  },
  note: { fontSize: 13, lineHeight: 19, paddingTop: space.sm },
  problem: { fontSize: 15, lineHeight: 21, paddingVertical: space.sm },
  fact: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.lg,
    minHeight: 54,
    paddingVertical: space.sm,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  name: { fontSize: 16, lineHeight: 22 },
  value: { flex: 1, fontSize: 15, lineHeight: 21, textAlign: 'right' },
  line: {
    flexDirection: 'row',
    alignItems: 'center',
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  entry: {
    flex: 1,
    minWidth: 0,
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 54,
    paddingVertical: space.sm,
  },
  words: { flex: 1, minWidth: 0 },
  under: { fontSize: 13, lineHeight: 18 },
  now: { maxWidth: '55%', fontSize: 15, lineHeight: 21, textAlign: 'right' },
  mono: { fontFamily: 'monospace' },
  field: { gap: 6, paddingTop: space.md },
  label: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  input: {
    minHeight: 48,
    borderRadius: radius.control,
    paddingHorizontal: 14,
    fontSize: 16,
  },
  multi: {
    minHeight: 96,
    maxHeight: 260,
    fontSize: 14,
    lineHeight: 21,
    paddingVertical: space.md,
    textAlignVertical: 'top',
  },
});
