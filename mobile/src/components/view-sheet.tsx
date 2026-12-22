import {
  type Grouping,
  groupings,
  type ListView,
  type Sorting,
  sortings,
} from '@shared/sessionlist';
import { Pressable, StyleSheet, Text } from 'react-native';

import { Sheet, SheetItem } from '@/components/sheet';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// ViewSheet picks how the task list is grouped and sorted; a pick shows in the list at once.
export function ViewSheet(props: {
  view: ListView;
  onView(view: ListView): void;
  onClose(): void;
}) {
  const { view, onView } = props;
  return (
    <Sheet label="分组和排序" onClose={props.onClose}>
      <Heading>分组</Heading>
      {Object.entries(groupings).map(([group, label], i) => (
        <Choice
          key={group}
          label={label}
          first={i === 0}
          on={view.group === group}
          onPress={() => onView({ ...view, group: group as Grouping })}
        />
      ))}
      <Heading>排序</Heading>
      {Object.entries(sortings).map(([sort, label], i) => (
        <Choice
          key={sort}
          label={label}
          first={i === 0}
          on={view.sort === sort}
          onPress={() => onView({ ...view, sort: sort as Sorting })}
        />
      ))}
      <SheetItem label="完成" onPress={props.onClose} />
    </Sheet>
  );
}

function Heading({ children }: { children: string }) {
  const c = usePalette();
  return (
    <Text
      accessibilityRole="header"
      style={[styles.heading, { color: c.textTertiary }]}
    >
      {children}
    </Text>
  );
}

function Choice(props: {
  label: string;
  first: boolean;
  on: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  const weight = props.on ? '600' : '400';
  return (
    <Pressable
      accessibilityRole="radio"
      accessibilityLabel={props.label}
      accessibilityState={{ checked: props.on }}
      onPress={props.onPress}
      style={[
        styles.choice,
        {
          borderTopColor: c.separator,
          borderTopWidth: props.first ? 0 : StyleSheet.hairlineWidth,
        },
      ]}
    >
      <Text style={[styles.text, { color: c.text, fontWeight: weight }]}>
        {props.label}
      </Text>
      {props.on && <Text style={[styles.text, { color: c.text }]}>✓</Text>}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  heading: {
    fontSize: 13,
    lineHeight: 18,
    fontWeight: '600',
    paddingHorizontal: space.lg,
    paddingTop: 14,
    paddingBottom: 6,
  },
  choice: {
    minHeight: 48,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: space.lg,
  },
  text: { fontSize: 16, lineHeight: 22 },
});
