import { nodeErrorMessage } from './node';

describe('nodeErrorMessage', () => {
  it.each([
    [
      new Error(
        "Call to function 'RiftNode.start' has been rejected.\n→ Caused by: 加入码无效或已过期",
      ),
      '加入码无效或已过期',
    ],
    [new Error('连不上服务端'), '连不上服务端'],
    ['plain', 'plain'],
  ])('%s', (e, want) => {
    expect(nodeErrorMessage(e)).toBe(want);
  });
});
