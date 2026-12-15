/// <reference types="@electron-forge/plugin-vite/forge-vite-env" />
declare module '*.css';

// The part of `ws` the main process uses; its own types would be one more dependency (decision 0058).
declare module 'ws' {
  export default class WebSocket {
    constructor(address: string);
    on(event: string, listener: (...args: never[]) => void): this;
    send(data: Buffer | string): void;
    close(): void;
    terminate(): void;
  }
}
