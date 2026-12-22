import { checkTitle } from '@shared/title';

import { TextPrompt } from '@/components/text-prompt';
import { useTaskStore } from '@/rift/tasks';

// RenameTask asks for a task's new name; empty or too long names are refused before any request.
export function RenameTask(props: {
  device: string;
  id: string;
  title: string;
  onClose(): void;
}) {
  const { rename } = useTaskStore();
  return (
    <TextPrompt
      title="重命名任务"
      label="任务名称"
      initial={props.title}
      onSave={(raw) => {
        const r = checkTitle(raw);
        if ('error' in r) return Promise.resolve(r.error);
        return rename(props.device, props.id, r.title);
      }}
      onClose={props.onClose}
    />
  );
}
