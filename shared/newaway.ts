import type { Boss } from './bosses';
import { splitMessage } from './pasted';
import type { DeviceTask } from './state';
import type { CreateTaskRequest } from './types';

// What the page for something new does while whom or what it is for cannot be reached: the choice stays, and nothing
// begins anywhere else unless the user says so (decision 0286).

// Said is a note over what is written. hold goes on with title where there is room; go is what a button does about it,
// brief its name where there is little room.
export type Said = {
  title: string;
  hold?: string;
  text: string;
  go?: string;
  brief?: string;
};

const HOLD = '先发不出去';
const kept = (files: number) => (files ? '写的字和附件都留着' : '写的都留着');

// awaySaid is for a device that is away, or the boss that lives there.
export function awaySaid(p: {
  device: string;
  boss?: string;
  // The thing on the board this is for is on that device.
  thing?: boolean;
  // The device to change to; without one nothing else is there.
  other?: string;
  files: number;
}): Said {
  if (p.thing)
    return {
      title: `这件事存在「${p.device}」上，那台离线了`,
      text: '现在换哪台都开始不了。写的都留着，连上后再开始。',
    };
  if (p.other === undefined)
    return {
      title: '你的设备都离线了',
      hold: HOLD,
      text: `${kept(p.files)}，「${p.device}」连上后就能发。`,
    };
  const again = (to: string) =>
    `${kept(p.files)}，连上后能接着发。${p.files ? `${to}的话，附件会自动重新传。` : ''}`;
  if (p.boss)
    return {
      title: `${p.boss}在「${p.device}」上，那台离线了`,
      hold: HOLD,
      text: again('改给新的 Agent '),
      go: '改给新的 Agent',
      brief: '改给 Agent',
    };
  return {
    title: `「${p.device}」离线了`,
    hold: HOLD,
    text: again(`换到「${p.other}」`),
    go: `换到「${p.other}」`,
    brief: '换一台',
  };
}

// whomIn are the bosses something new can be for, also those on a device that is away; where a boss is on several
// devices, those that are there count.
export const whomIn = (
  bosses: Boss[],
  online: (device: string) => boolean,
): Boss[] =>
  bosses.filter(
    (b, i) =>
      b.category &&
      (online(b.device) ||
        !bosses.some(
          (o, j) =>
            o.category &&
            o.task.category_id === b.task.category_id &&
            (online(o.device) || j < i),
        )),
  );

// Asked is a request nobody heard the answer to: it may have arrived.
export type Asked = {
  // Its client_msg_id. The same one never begins a second task on a device, nor says something twice.
  id: string;
  device: string;
  message: string;
  // For a new task: what it is to do, the tasks there were on the device, and the id it is to have when that is known.
  request?: CreateTaskRequest;
  before?: string[];
  task?: string;
  // The device said that it had it already.
  had?: boolean;
};

// What riftd answers when it knows the device is off: it sent nothing there.
const OFF = '这台设备现在离线';

// unheard is whether an answer leaves open that the request arrived; status 0 is none at all.
export const unheard = (status: number, error: string): boolean =>
  (status === 0 || (status >= 502 && status <= 504)) && error !== OFF;

// taskFrom is the task that came of what was asked, once the device shows it: one that was not there before and is what
// was asked for.
export function taskFrom(
  tasks: DeviceTask[],
  a: Asked,
): DeviceTask | undefined {
  const r = a.request;
  if (!r) return undefined;
  const first = splitMessage(r.prompt).text.split('\n')[0];
  return tasks.find(
    (t) =>
      t.device === a.device &&
      (a.task
        ? t.id === a.task
        : !a.before?.includes(t.id) &&
          !t.parent_task_id &&
          t.agent === r.agent &&
          !!t.chat === !!r.chat &&
          (r.chat || (t.worktree_of || t.workdir) === r.workdir) &&
          (!first || first.startsWith(t.title.replace(/…$/, '')))),
  );
}

// askedSaid is what is known of it: for a boss, saying the same again is all there is to do.
export function askedSaid(p: {
  device: string;
  boss?: boolean;
  online: boolean;
  had?: boolean;
  // It is there.
  found?: boolean;
  // Another device is chosen by now.
  moved?: boolean;
}): Said {
  const { device } = p;
  if (p.found)
    return {
      title: `「${device}」收到了，任务已经开始`,
      text: '不用再发一次。',
      go: '打开任务',
      brief: '打开任务',
    };
  if (p.moved)
    return {
      title: `「${device}」可能已经收到了`,
      text: '现在换一台开始，可能会做两份。等它连上，就知道收到没有。',
      go: '还是换一台',
      brief: '还是换',
    };
  if (p.had)
    return {
      title: `「${device}」已经收到过`,
      text: '建好后这里会告诉你。一直没有的话，再重新开始。',
      go: '重新开始',
      brief: '重新开始',
    };
  if (p.boss)
    return {
      title: `「${device}」没有回应，不知道收到没有`,
      text: `写的都留着。${p.online ? '' : '连上后'}再点一次发送就行，收到过也不会发两遍。`,
    };
  return p.online
    ? {
        title: `「${device}」没有回应，还没看到这个任务`,
        text: '可能没收到，也可能还在建。再点开始也不会开出两份。',
      }
    : {
        title: `「${device}」没有回应，不知道收到没有`,
        text: '写的都留着。连上后会自己核对，收到了就告诉你。',
      };
}

// unsentFiles says which files did not get to the device: nothing begins without them unless they are taken off.
export function unsentFiles(
  drafts: { name: string; status: string }[],
): string {
  const failed = drafts.filter((d) => d.status === 'error');
  return failed.length
    ? `${failed.map((d) => `「${d.name}」`).join('、')}没有传上去，重试或者移除后再开始`
    : '';
}
