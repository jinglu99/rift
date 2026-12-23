import {
  type Grouping,
  groupings,
  type ListView,
  type Sorting,
  sortings,
} from '@shared/sessionlist';

import { Choice, Sheet, SheetHeading, SheetItem } from '@/components/sheet';

// ViewSheet picks how the task list is grouped and sorted; a pick shows in the list at once.
export function ViewSheet(props: {
  view: ListView;
  onView(view: ListView): void;
  onClose(): void;
}) {
  const { view, onView } = props;
  return (
    <Sheet label="分组和排序" onClose={props.onClose}>
      <SheetHeading>分组</SheetHeading>
      {Object.entries(groupings).map(([group, label]) => (
        <Choice
          key={group}
          label={label}
          on={view.group === group}
          onPress={() => onView({ ...view, group: group as Grouping })}
        />
      ))}
      <SheetHeading>排序</SheetHeading>
      {Object.entries(sortings).map(([sort, label]) => (
        <Choice
          key={sort}
          label={label}
          on={view.sort === sort}
          onPress={() => onView({ ...view, sort: sort as Sorting })}
        />
      ))}
      <SheetItem label="完成" quiet onPress={props.onClose} />
    </Sheet>
  );
}
