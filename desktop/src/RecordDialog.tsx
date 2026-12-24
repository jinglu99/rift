import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { agentName, clockTime } from '../../shared/format';
import { activeAt, awaitingReply, conversation } from '../../shared/state';
import type { DeviceTask } from '../../shared/state';
import {
  endedSteps,
  recentRows,
  turnEnds,
  turnTimes,
} from '../../shared/turns';
import type { AttachmentRef, Event } from '../../shared/types';
import { AttachmentLightbox } from './AttachmentViews';
import { useFollow } from './follow';
import { useEarlierFeed, useHistory } from './history';
import { Icon } from './Icon';
import { MdImages } from './Markdown';
import { findAgent } from './panels/agents';
import { ProjectIcon } from './ProjectIcon';
import { DeviceTag } from './SessionList';
import {
  AgentDetail,
  Blocks,
  StepMedia,
  Thinking,
  ToLatest,
  LoadingHistory,
  EarlierRow,
  useTaskImages,
} from './TaskView';

const noEvents: Event[] = [];

// A task's conversation, to read only: it opens at the newest message and keeps up with a running task (design
// section 6).
export function RecordDialog(props: {
  // undefined once it has been deleted.
  task: DeviceTask | undefined;
  events: Event[] | undefined;
  loaded: boolean;
  complete: boolean;
  online: boolean;
  // '' when there is only one.
  deviceName: string;
  project: string;
  now: Date;
  onOpenTask: () => void;
  onClose: () => void;
}) {
  const id = useId();
  const shown = useRef(props.task);
  shown.current = props.task ?? shown.current;
  const task = shown.current;
  const [image, setImage] = useState<AttachmentRef | null>(null);
  // Before anything in here takes the focus.
  const [opener] = useState(() => document.activeElement as HTMLElement | null);
  const close = useRef(() => {});
  close.current = () => (image ? setImage(null) : props.onClose());
  useEffect(() => {
    // Captured first so Esc closes this, or the picture over it, and not the settings behind.
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation();
      close.current();
    };
    window.addEventListener('keydown', key, true);
    return () => {
      window.removeEventListener('keydown', key, true);
      opener?.focus();
    };
  }, [opener]);
  if (!task) return null;
  return (
    <>
      <div className="dialog-scrim" onMouseDown={props.onClose}>
        <div
          className="dialog rec"
          role="dialog"
          aria-modal="true"
          aria-labelledby={id}
          onMouseDown={(e) => e.stopPropagation()}
        >
          <div className="rec-head">
            <div className="grow">
              <div className="rec-title" id={id}>
                {task.title}
              </div>
              <div className="rec-meta">
                {props.deviceName && (
                  <DeviceTag name={props.deviceName} online={props.online} />
                )}
                <span className="rec-proj">
                  {!task.chat && <ProjectIcon name={props.project} size={14} />}
                  {props.project}
                </span>
                <span>{agentName[task.agent]}</span>
                <span>
                  {clockTime(task.created_at, props.now)} 创建，
                  {clockTime(activeAt(task), props.now)} 最近活动
                </span>
              </div>
            </div>
            <button
              className="ibtn icon"
              aria-label="关闭"
              onClick={props.onClose}
            >
              <Icon name="close" size={16} />
            </button>
          </div>
          {props.task ? (
            <Record
              task={task}
              events={props.events ?? noEvents}
              loaded={props.loaded}
              complete={props.complete}
              online={props.online}
              onImage={setImage}
            />
          ) : (
            <div className="rec-gone">这个任务已经删除</div>
          )}
          {props.task && (
            <div className="rec-foot">
              <button className="btn secondary" onClick={props.onOpenTask}>
                <Icon name="external" size={13} />
                在任务页打开
              </button>
            </div>
          )}
        </div>
      </div>
      {image && (
        <AttachmentLightbox
          device={task.device}
          taskId={task.id}
          att={image}
          onClose={() => setImage(null)}
        />
      )}
    </>
  );
}

function Record(props: {
  task: DeviceTask;
  events: Event[];
  loaded: boolean;
  complete: boolean;
  online: boolean;
  onImage: (att: AttachmentRef) => void;
}) {
  const { task, events, complete, onImage } = props;
  const history = useHistory(props.online ? task : undefined, props.loaded);
  const historyReady = !history.loading && !history.error;
  const items = useMemo(() => conversation(events), [events]);
  const turns = useMemo(() => turnTimes(events), [events]);
  const ends = useMemo(() => turnEnds(items, turns.ended), [items, turns]);
  const ended = useMemo(() => endedSteps(items, turns.ended), [items, turns]);
  const recent = useMemo(() => recentRows(items, turns), [items, turns]);
  const sentAt = useMemo(
    () => new Map(events.map((e) => [String(e.seq), e.ts])),
    [events],
  );
  const images = useTaskImages(task, events, onImage);
  const media = useMemo(
    () => ({ device: task.device, taskId: task.id, onOpen: onImage }),
    [task.device, task.id, onImage],
  );
  const [path, setPath] = useState<string[]>([]);
  const agent = findAgent(items, path);
  const feed = useRef<HTMLDivElement>(null);
  const follow = useFollow(feed, items, task.key, items[0]?.key);
  const earlier = useEarlierFeed({
    history,
    events,
    complete,
    ready: historyReady,
    feed,
    reset: task.key,
  });
  // So the arrow and page keys scroll it at once.
  useEffect(() => feed.current?.focus({ preventScroll: true }), []);
  return (
    <MdImages.Provider value={images}>
      <StepMedia.Provider value={media}>
        {history.loading && <LoadingHistory />}
        {history.error && (
          <div className="banner-d" role="alert">
            <span className="grow">没能加载对话记录：{history.error}</span>
            <button className="hbtn" onClick={history.retry}>
              重试
            </button>
          </div>
        )}
        {!props.online && (
          <div className="banner-d" role="status">
            <Icon name="alert" />
            <span>设备离线，等它连上才能看到后面的内容。</span>
          </div>
        )}
        {agent && (
          <div className="rec-agent">
            <AgentDetail
              key={path.join('/')}
              card={agent}
              back={path.length > 1 ? '返回上一层' : '返回对话'}
              workdir={task.workdir}
              onOpen={(key) => setPath((p) => [...p, key])}
              onStep={undefined}
              onBack={() => setPath((p) => p.slice(0, -1))}
            />
          </div>
        )}
        {/* Kept while a sub-agent shows, so coming back is to the same place. */}
        <div
          className="feed"
          ref={feed}
          tabIndex={-1}
          style={agent ? { display: 'none' } : undefined}
        >
          <div className="col">
            <EarlierRow state={earlier} />
            <Blocks
              items={items}
              workdir={task.workdir}
              device={task.device}
              taskId={task.id}
              onOpenAttachment={onImage}
              onOpen={(key) => setPath([key])}
              onStep={undefined}
              times={sentAt}
              ends={ends}
              ended={ended}
              recent={recent}
            />
            {awaitingReply(items, task.status) && <Thinking />}
          </div>
          {follow.away && (
            <ToLatest
              unread={follow.unread}
              onClick={() => follow.toBottom(true)}
            />
          )}
        </div>
      </StepMedia.Provider>
    </MdImages.Provider>
  );
}
