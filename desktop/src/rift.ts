import type { Reply } from './riftd';
import type { Connection, Notice } from './stream';
import type {
  CreateTaskRequest,
  Info,
  PermissionDecisionRequest,
  PermissionDecisionResponse,
  PermissionMode,
  SendMessageRequest,
  Task,
} from './types';

export type { Connection, Notice, Reply };

// The only door from the renderer to riftd; implemented in preload.ts over IPC.
export type Rift = {
  info(): Promise<Reply<Info>>;
  workdirs(): Promise<Reply<string[]>>;
  addWorkdir(): Promise<Reply<string[]> | null>;
  createTask(req: CreateTaskRequest): Promise<Reply<Task>>;
  send(id: string, req: SendMessageRequest): Promise<Reply<unknown>>;
  respond(
    id: string,
    rid: string,
    req: PermissionDecisionRequest,
  ): Promise<Reply<PermissionDecisionResponse>>;
  interrupt(id: string): Promise<Reply<unknown>>;
  setPermissionMode(id: string, mode: PermissionMode): Promise<Reply<Task>>;
  subscribe(
    onNotice: (n: Notice) => void,
    onConnection: (c: Connection) => void,
  ): () => void;
};

declare global {
  interface Window {
    rift: Rift;
  }
}
