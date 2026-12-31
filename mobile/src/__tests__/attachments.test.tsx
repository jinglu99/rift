import type { AttachmentRef, Event, Task } from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';

import { RiftError, type UploadOptions } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { later, openApp, openInW, wait } from '@/test-utils/open-app';

const mockCamera = jest.fn();
const mockLibrary = jest.fn();
const mockAllowed = jest.fn();
const mockLost = jest.fn();
const mockDocument = jest.fn();
const mockDeleted = jest.fn();
const mockSaved = jest.fn();
const mockResize = jest.fn();
jest.mock('expo-image-picker', () => ({
  requestCameraPermissionsAsync: () => mockAllowed(),
  launchCameraAsync: (o: unknown) => mockCamera(o),
  launchImageLibraryAsync: (o: unknown) => mockLibrary(o),
  getPendingResultAsync: () => mockLost(),
}));
jest.mock('expo-document-picker', () => ({
  getDocumentAsync: (o: unknown) => mockDocument(o),
}));
jest.mock('expo-file-system', () => ({
  File: function File(this: { size: number; delete(): void }, uri: string) {
    this.size = 1000;
    this.delete = () => mockDeleted(uri);
  },
}));
jest.mock('expo-image-manipulator', () => ({
  SaveFormat: { JPEG: 'jpeg' },
  ImageManipulator: {
    manipulate: () => ({
      resize: mockResize,
      renderAsync: async () => ({ saveAsync: mockSaved }),
    }),
  },
}));

const photo = (name: string, over = {}) => ({
  uri: `file:///cache/${name}`,
  fileName: name,
  fileSize: 2000,
  mimeType: 'image/jpeg',
  width: 400,
  height: 300,
  ...over,
});
const picked = (...assets: unknown[]) => ({ canceled: false, assets });

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());
beforeEach(() => {
  jest.clearAllMocks();
  mockAllowed.mockResolvedValue({ granted: true });
  mockLost.mockResolvedValue(null);
});

let seq = 0;
const ev = (over: Partial<Event>): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type: 'user_message',
  ...over,
});
beforeEach(() => {
  seq = 0;
});

const ref = (
  name: string,
  kind: 'image' | 'file' = 'image',
): AttachmentRef => ({
  id: `id-${name}`,
  name,
  mime: kind === 'image' ? 'image/png' : 'text/plain',
  size: 2048,
  kind,
});

const open = async (events: Event[] = [], over: Partial<Task> = {}) => {
  const f = await openInW({
    url: '/task/nA/t1',
    prep: (f) => f.history('nA', 't1', events),
  });
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle', over) }),
  );
  return f;
};
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByLabelText(name));
const add = async (how: string) => {
  await press(/^(添加附件|附件和设置)$/);
  await fireEvent.press(screen.getByRole('button', { name: how }));
  // The sheet goes first.
  await wait();
};
const strip = () => screen.queryByLabelText('要发送的附件');

describe('sending files', () => {
  it('uploads a photo at once, says how far it is, and sends it without words', async () => {
    const f = await open();
    const up = later<AttachmentRef>();
    f.client.upload.mockReturnValueOnce(up.answer);
    mockCamera.mockResolvedValue(picked(photo('屏幕.jpg')));
    await add('拍照');
    expect(f.client.upload.mock.calls[0].slice(0, 3)).toEqual([
      'nA',
      't1',
      {
        uri: 'file:///cache/屏幕.jpg',
        name: '屏幕.jpg',
        mime: 'image/jpeg',
        size: 2000,
      },
    ]);
    const { onProgress } = f.client.upload.mock.calls[0][3] as UploadOptions;
    await act(async () => onProgress?.(0.42));
    expect(screen.getByText('正在上传 42%')).toBeOnTheScreen();
    expect(screen.queryByLabelText('发送')).toBeNull();
    await up.done(ref('屏幕.jpg'));
    await press('发送');
    expect(f.client.send).toHaveBeenCalledWith(
      'nA',
      't1',
      expect.objectContaining({ text: '', attachment_ids: ['id-屏幕.jpg'] }),
    );
    expect(strip()).toBeNull();
    expect(mockDeleted).toHaveBeenCalledWith('file:///cache/屏幕.jpg');
  });

  it('keeps words and files when the message is refused, and what is written meanwhile', async () => {
    const f = await open();
    mockLibrary.mockResolvedValue(picked(photo('a.jpg'), photo('b.jpg')));
    await add('从相册选图片');
    expect(mockLibrary).toHaveBeenCalledWith(
      expect.objectContaining({ selectionLimit: 5 }),
    );
    await fireEvent.changeText(screen.getByLabelText('消息'), '看看这两张');
    f.client.send.mockRejectedValueOnce(new RiftError(502, '设备暂时连不上'));
    await press('发送');
    expect(screen.getByText('设备暂时连不上')).toBeOnTheScreen();
    expect(screen.getByLabelText('消息')).toHaveProp('value', '看看这两张');
    expect(within(strip()!).getAllByLabelText(/^移除/)).toHaveLength(2);
    const sent = later<void>();
    f.client.send.mockReturnValueOnce(sent.answer);
    await press('发送');
    await fireEvent.changeText(screen.getByLabelText('消息'), '还有一件事');
    await sent.done();
    expect(screen.getByLabelText('消息')).toHaveProp('value', '还有一件事');
    expect(strip()).toBeNull();
  });

  it('says why a file did not get there and tries again, or leaves it out', async () => {
    const f = await open();
    f.client.upload.mockRejectedValueOnce(new RiftError(0, '上传中断了'));
    mockDocument.mockResolvedValue(
      picked({
        uri: 'file:///cache/x',
        name: '日志.txt',
        size: 9,
        mimeType: 'text/plain',
      }),
    );
    await add('选文件');
    expect(screen.getByText('上传中断了，点一下重试')).toBeOnTheScreen();
    expect(screen.queryByLabelText('发送')).toBeNull();
    await press(/^日志.txt，上传中断了/);
    expect(screen.getByText('9 字节')).toBeOnTheScreen();
    expect(screen.getByLabelText('发送')).toBeOnTheScreen();
    await press('移除 日志.txt');
    expect(strip()).toBeNull();
    expect(mockDeleted).toHaveBeenCalledWith('file:///cache/x');

    f.client.upload.mockRejectedValueOnce(
      new RiftError(404, '404 page not found'),
    );
    await add('选文件');
    expect(screen.getByText(/太旧，请先更新它/)).toBeOnTheScreen();
  });

  it('makes a large picture smaller, and refuses what is too large still', async () => {
    const f = await open();
    mockSaved.mockResolvedValue({ uri: 'file:///cache/small' });
    mockCamera.mockResolvedValue(
      picked(
        photo('大.heic', { fileSize: 9_000_000, width: 8000, height: 6000 }),
      ),
    );
    await add('拍照');
    expect(mockResize).toHaveBeenCalledWith({ width: 2600 });
    expect(f.client.upload.mock.calls[0][2]).toEqual({
      uri: 'file:///cache/small',
      name: '大.jpg',
      mime: 'image/jpeg',
      size: 1000,
    });
    mockDocument.mockResolvedValue(
      picked(
        { uri: 'file:///cache/v', name: '录像.mp4', size: 30 << 20 },
        { uri: 'file:///cache/e', name: '空.txt', size: 0 },
      ),
    );
    await add('选文件');
    expect(
      screen.getByText('录像.mp4超过 20 MB 上限；空.txt是空的，不能上传'),
    ).toBeOnTheScreen();
    expect(f.client.upload).toHaveBeenCalledTimes(1);
  });

  it('sends a photo in a form that an Agent can look at', async () => {
    mockSaved.mockResolvedValue({ uri: 'file:///cache/out.jpg' });
    const f = await open();
    mockLibrary.mockResolvedValue(
      picked(photo('IMG_1.heic', { mimeType: 'image/heic' })),
    );
    await add('从相册选图片');
    expect(mockSaved).toHaveBeenCalledWith({ compress: 0.8, format: 'jpeg' });
    expect(mockResize).not.toHaveBeenCalled();
    expect(f.client.upload.mock.calls[0][2]).toMatchObject({
      name: 'IMG_1.jpg',
      mime: 'image/jpeg',
    });
  });

  it('takes five at most and says so', async () => {
    const f = await open();
    mockLibrary.mockResolvedValue(
      picked(...[1, 2, 3, 4, 5, 6].map((n) => photo(`${n}.jpg`))),
    );
    await add('从相册选图片');
    expect(f.client.upload).toHaveBeenCalledTimes(5);
    expect(screen.getByText('一条消息最多带 5 个附件')).toBeOnTheScreen();
    await press('附件和设置');
    expect(
      screen.getByRole('button', { name: /^拍照（一条消息最多/ }),
    ).toBeDisabled();
  });

  it('says how to allow the camera, and does nothing when the user changes their mind', async () => {
    const f = await open();
    mockAllowed.mockResolvedValue({ granted: false });
    await add('拍照');
    expect(screen.getByText(/^没有相机权限/)).toBeOnTheScreen();
    expect(mockCamera).not.toHaveBeenCalled();
    mockLibrary.mockResolvedValue({ canceled: true, assets: null });
    await add('从相册选图片');
    expect(screen.queryByText(/^没有相机权限/)).toBeNull();
    expect(f.client.upload).not.toHaveBeenCalled();
  });

  it('gets the photo back that was taken while Android had closed the app', async () => {
    mockLost.mockResolvedValue(picked(photo('回来.jpg')));
    jest.replaceProperty(require('react-native').Platform, 'OS', 'android');
    await open();
    expect(screen.getByText('回来.jpg')).toBeOnTheScreen();
    jest.restoreAllMocks();
  });

  it('starts a task with files, and sends them again when the device is changed', async () => {
    const f = await openApp({
      devices: [dev('nA', 'mbp', true), dev('nB', 'box', true)],
      url: '/new',
      prep: (f) =>
        f.client.projects.mockResolvedValue([
          { path: '/w', name: 'w', default_name: true, init_script: '' },
        ]),
    });
    mockLibrary.mockResolvedValue(picked(photo('a.jpg')));
    await add('从相册选图片');
    const to = () => f.client.upload.mock.calls.map((c) => c.slice(0, 2));
    expect(to()).toEqual([['nB', '']]);
    await press(/^设备：/);
    await fireEvent.press(screen.getByRole('radio', { name: 'mbp' }));
    expect(to()).toEqual([
      ['nB', ''],
      ['nA', ''],
    ]);
    // Long after, the device has thrown it away.
    await act(async () => jest.advanceTimersByTime(0));
    const now = Date.now();
    jest.spyOn(Date, 'now').mockReturnValue(now + 26 * 60_000);
    await fireEvent.press(screen.getByText('开始'));
    expect(to()).toHaveLength(3);
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nA',
      expect.objectContaining({ prompt: '', attachment_ids: ['a-a.jpg'] }),
    );
    jest.restoreAllMocks();
  });

  it('starts nothing without a file that did not get there, and sends it anew once the device is back', async () => {
    const one = (online: boolean) => [dev('nA', 'mbp', online)];
    const f = await openApp({
      devices: one(true),
      url: '/new',
      prep: (f) =>
        f.client.projects.mockResolvedValue([
          { path: '/w', name: 'w', default_name: true, init_script: '' },
        ]),
    });
    f.client.upload.mockRejectedValueOnce(new RiftError(502, '连不上这台设备'));
    mockLibrary.mockResolvedValue(picked(photo('a.jpg')));
    await add('从相册选图片');
    await fireEvent.changeText(screen.getByLabelText('要做的事'), '照图改');
    await fireEvent.press(screen.getByText('开始'));
    expect(screen.getByRole('alert')).toHaveTextContent(
      '「a.jpg」没有传上去，重试或者移除后再开始',
    );
    expect(f.client.createTask).not.toHaveBeenCalled();
    await f.setDevices(one(false));
    expect(f.client.upload).toHaveBeenCalledTimes(1);
    await f.setDevices(one(true));
    expect(f.client.upload).toHaveBeenCalledTimes(2);
    await fireEvent.press(screen.getByText('开始'));
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nA',
      expect.objectContaining({ attachment_ids: ['a-a.jpg'] }),
    );
  });
});

describe('what goes to a boss', () => {
  const ways = {
    name: '小北',
    style: 'steady',
    talk: '简短',
    batch: '由你判断',
    worker: 'claude-code',
    worker_mode: 'auto',
    hands: 4,
    wishes: [],
  };

  it('can have files and long pasted texts with it, also those put there for a new agent', async () => {
    const f = await openApp({
      devices: [dev('nA', 'mbp', true)],
      url: '/new',
      prep: (f) =>
        f.reply('GET', '/v1/devices/nA/v1/categories', [
          {
            id: 'work',
            name: '工作',
            projects: [],
            matched: [],
            repos: [],
            devices: [],
            extensions: [],
            boss_task_id: 'b1',
            home_device_id: 'nA',
            bosses: [{ task_id: 'b1', device_id: 'nA', n: 1, ways }],
            ways,
            avatar: {},
          },
        ]),
    });
    const boss = { title: '小北', role: 'boss', category_id: 'work' } as const;
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('b1', 'idle', boss) }),
    );
    mockLibrary.mockResolvedValueOnce(picked(photo('a.jpg')));
    await add('从相册选图片');
    await fireEvent.press(screen.getByRole('radio', { name: '小北，工作' }));
    mockLibrary.mockResolvedValueOnce(picked(photo('b.jpg')));
    await add('从相册选图片');
    // They are good only in the conversation they were uploaded to.
    expect(f.client.upload.mock.calls.map((c) => c.slice(0, 2))).toEqual([
      ['nA', ''],
      ['nA', 'b1'],
      ['nA', 'b1'],
    ]);
    const long = Array.from({ length: 30 }, (_, i) => `日志 ${i}`).join('\n');
    await fireEvent.changeText(screen.getByLabelText('告诉小北的事'), long);
    await wait();
    expect(screen.getByLabelText('查看复制的文本，30 行')).toBeOnTheScreen();
    await press('发给它');
    expect(f.client.send).toHaveBeenCalledWith(
      'nA',
      'b1',
      expect.objectContaining({
        text: `<pasted_text>\n${long}\n</pasted_text>`,
        attachment_ids: ['a-a.jpg', 'a-b.jpg'],
      }),
    );
  });
});

describe('showing files', () => {
  it('shows what a message came with, without an empty bubble, and opens it', async () => {
    const f = await open([
      ev({ text: '', attachments: [ref('a.png'), ref('说明.txt', 'file')] }),
    ]);
    expect(screen.getByLabelText('查看 a.png').props.accessibilityRole).toBe(
      'imagebutton',
    );
    expect(screen.queryByText('')).toBeNull();
    await press('查看 a.png');
    expect(
      within(screen.getByLabelText('附件内容')).getByText('2 KB'),
    ).toBeOnTheScreen();
    await press('关闭');
    f.client.readAttachment.mockResolvedValueOnce({
      mime: 'text/plain; charset=utf-8',
      bytes: new TextEncoder().encode('第一行\n第二行'),
    });
    await press('查看 说明.txt');
    expect(f.client.readAttachment).toHaveBeenCalledWith(
      'nA',
      't1',
      'id-说明.txt',
    );
    expect(screen.getByText('第一行\n第二行')).toBeOnTheScreen();
    await press('关闭');
    f.client.readAttachment.mockRejectedValueOnce(
      new RiftError(404, '附件不存在'),
    );
    await press('查看 说明.txt');
    expect(screen.getByText('读不到附件：附件不存在')).toBeOnTheScreen();
  });

  it('shows the images a tool gave back once its step is opened', async () => {
    await open([
      ev({
        type: 'tool_call',
        tool: 'Read',
        tool_use_id: 'u1',
        input: { file_path: '/w/a.png' },
      }),
      ev({
        type: 'tool_result',
        tool_use_id: 'u1',
        text: '',
        attachments: [ref('a.png')],
      }),
      ev({ type: 'turn_done' }),
    ]);
    expect(screen.queryByLabelText('查看 a.png')).toBeNull();
    await fireEvent.press(screen.getByText(/a\.png/));
    expect(screen.getByLabelText('查看 a.png')).toBeOnTheScreen();
  });

  it('names the files of a queued message', async () => {
    await open(
      [
        ev({
          type: 'queue',
          queue: [
            { id: 'q1', text: '', created_at: '', attachments: [ref('a.png')] },
          ],
        }),
      ],
      { status: 'running' },
    );
    await fireEvent.press(screen.getByText(/a\.png/));
    expect(screen.getByText('附件：a.png')).toBeOnTheScreen();
  });

  it('shows images of the project a reply holds or only names, and none from the network', async () => {
    const f = await openInW({
      url: '/task/nA/t1',
      prep: (f) => {
        f.history('nA', 't1', [
          ev({
            type: 'assistant_text',
            text: '![首页](shots/home.png)\n\n另见 `shots/list.png` 和 shots/none.png\n\n![外面](https://a.dev/x.png)\n\n![成品](rift-attachment://out1)',
          }),
        ]);
        f.client.readAttachment.mockResolvedValue({
          mime: 'image/png',
          bytes: new Uint8Array([1]),
        });
        f.client.readFile.mockImplementation(async (_d, _t, path) => {
          if (path === 'shots/none.png')
            throw new RiftError(404, '没有这个文件');
          return {
            path,
            size: 1,
            kind: 'image',
            mime: 'image/png',
            data: 'AAAA',
          };
        });
      },
    });
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    const images = () =>
      screen.getAllByRole('imagebutton').map((b) => b.props.accessibilityLabel);
    expect(images()).toEqual(['查看 首页', '查看 shots/list.png', '查看 成品']);
    expect(screen.getByText('外面')).toBeOnTheScreen();
    // One that is not there is only named.
    expect(screen.getAllByText(/none\.png/)).toHaveLength(1);
    await press('查看 首页');
    expect(screen.getByLabelText('首页')).toBeOnTheScreen();
  });

  describe('an SVG', () => {
    const moving =
      '<svg><circle r="1"><animate attributeName="r" values="1;2"/></circle></svg>';
    const styled = '<svg><style>@keyframes a{to{r:2}}</style></svg>';
    const still = '<svg><circle r="1"/></svg>';
    const players = () => screen.queryAllByTestId('moving-image');
    const drawn = async (files: Record<string, string>) => {
      const f = await openInW({
        url: '/task/nA/t1',
        prep: (f) => {
          f.history('nA', 't1', [
            ev({
              type: 'assistant_text',
              text: Object.keys(files)
                .map((n) => `![${n}](${n})`)
                .join('\n\n'),
            }),
          ]);
          f.client.readFile.mockImplementation(async (_d, _t, path) => ({
            path,
            size: 1,
            kind: 'image',
            mime: 'image/svg+xml',
            data: btoa(files[path]),
          }));
        },
      });
      await act(async () =>
        f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
      );
      return f;
    };

    it('that moves is played, by a page that runs no script and goes nowhere', async () => {
      await drawn({ 'a.svg': moving, 'b.svg': styled, 'c.svg': still });
      expect(players()).toHaveLength(2);
      const { props } = players()[0];
      expect(props.source.html).toContain(
        `<img src="data:image/svg+xml;base64,${btoa(moving)}">`,
      );
      expect(props.source.html).toContain(`default-src 'none'; img-src data:;`);
      expect(props.javaScriptEnabled).toBe(false);
      expect(props.onShouldStartLoadWithRequest({ url: 'about:blank' })).toBe(
        true,
      );
      expect(props.onShouldStartLoadWithRequest({ url: 'https://a.dev' })).toBe(
        false,
      );
      await press('查看 a.svg');
      expect(players()).toHaveLength(3);
    });

    it('an agent hands over by its attachment address is played', async () => {
      const f = await openInW({
        url: '/task/nA/t1',
        prep: (f) => {
          f.history('nA', 't1', [
            ev({
              type: 'assistant_text',
              text: '![动画](rift-attachment://out1)\n\n![没了](rift-attachment://out2)',
            }),
          ]);
          f.client.readAttachment.mockImplementation((async (
            _d: string,
            _t: string,
            aid: string,
          ) => {
            if (aid === 'out2') throw new RiftError(404, '附件不存在');
            return {
              mime: 'image/svg+xml',
              bytes: new TextEncoder().encode(moving),
            };
          }) as never);
        },
      });
      await act(async () =>
        f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
      );
      expect(players()).toHaveLength(1);
      expect(
        screen.getByText('没了（看不到这张图：附件不存在）'),
      ).toBeOnTheScreen();
    });

    it('sent as an attachment is played too, and a photo is not read for it', async () => {
      const f = await openInW({
        url: '/task/nA/t1',
        prep: (f) => {
          f.history('nA', 't1', [
            ev({
              text: '',
              attachments: [
                { ...ref('a.svg'), mime: 'image/svg+xml' },
                ref('b.png'),
              ],
            }),
          ]);
          f.client.readAttachment.mockResolvedValue({
            mime: 'image/svg+xml',
            bytes: new TextEncoder().encode(moving),
          });
        },
      });
      await act(async () =>
        f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
      );
      expect(players()).toHaveLength(1);
      expect(f.client.readAttachment.mock.calls).toEqual([
        ['nA', 't1', 'id-a.svg'],
      ]);
      await press('查看 a.svg');
      expect(players()).toHaveLength(2);
    });
  });
});
