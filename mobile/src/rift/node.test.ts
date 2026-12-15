import { nodeErrorMessage } from './node';

describe('nodeErrorMessage', () => {
  it.each([
    [
      new Error(
        "Call to function 'RiftNode.start' has been rejected.\n→ Caused by: 手机里的 Rift 没能启动",
      ),
      '手机里的 Rift 没能启动',
    ],
    [new Error('连不上服务端'), '连不上服务端'],
    ['plain', 'plain'],
  ])('%s', (e, want) => {
    expect(nodeErrorMessage(e)).toBe(want);
  });
});
