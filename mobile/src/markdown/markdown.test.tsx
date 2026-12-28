import * as Clipboard from 'expo-clipboard';
import { fireEvent, render, screen } from '@testing-library/react-native';

import { DiffViewProvider } from '@/rift/diff-view';

import { cachedLoader } from '@shared/mdimage';

import { type Media, MediaContext } from './context';
import { Markdown } from './markdown';

it('opens web links and leaves other addresses as text', async () => {
  const open = jest.fn();
  await render(
    <Markdown
      text={'看 [文档](https://a.dev/x) 和 [本地](file:///etc)'}
      open={open}
    />,
  );
  await fireEvent.press(screen.getByRole('link'));
  expect(open).toHaveBeenCalledWith('https://a.dev/x');
  expect(screen.getAllByRole('link')).toHaveLength(1);
});

it('renders headings, lists and the streaming cursor', async () => {
  await render(<Markdown text={'## 结果\n\n- 一\n- 二'} cursor=" ▍" />);
  expect(screen.getByRole('header')).toHaveTextContent('结果');
  expect(screen.getByText('一')).toBeOnTheScreen();
  expect(screen.getByText(/二 ▍/)).toBeOnTheScreen();
});

describe('what can be copied', () => {
  const put = jest.spyOn(Clipboard, 'setStringAsync').mockResolvedValue(true);
  beforeEach(() => put.mockClear());

  it('is a quote as it reads, with what it quotes in turn', async () => {
    await render(
      <Markdown text={'> 把 **rift** 更新到 `dev`\n>\n> 1. 甲\n> 2. 乙'} />,
    );
    await fireEvent.press(screen.getByRole('button', { name: '复制引用' }));
    expect(put).toHaveBeenLastCalledWith('把 rift 更新到 dev\n\n1. 甲\n2. 乙');
    await render(<Markdown text={'> 外\n>\n> > 里'} />);
    expect(screen.getAllByRole('button', { name: '复制引用' })).toHaveLength(1);
  });

  it('is a change as it is, or what it comes to', async () => {
    await render(<Markdown text={'```diff\n  a\n- b\n+ c\n```'} />);
    await fireEvent.press(screen.getByRole('button', { name: '复制代码' }));
    expect(put).toHaveBeenLastCalledWith('  a\n- b\n+ c');
    await fireEvent.press(screen.getByRole('button', { name: '复制改后的' }));
    expect(put).toHaveBeenLastCalledWith('a\nc');
    await fireEvent.press(screen.getByRole('button', { name: '复制改前的' }));
    expect(put).toHaveBeenLastCalledWith('a\nb');
    // Before and after next to each other, for every change on this phone.
    const change = '```diff\n same\n-old\n+new\n```';
    await render(
      <DiffViewProvider>
        <Markdown text={`${change}\n\n${change}`} />
      </DiffViewProvider>,
    );
    expect(screen.getAllByText(/same/)).toHaveLength(2);
    await fireEvent.press(
      screen.getAllByRole('button', { name: '左右分开' })[0],
    );
    expect(screen.getAllByRole('button', { name: '合在一起' })).toHaveLength(2);
    // What stays is on both sides.
    expect(screen.getAllByText(/same/)).toHaveLength(4);
    expect(screen.getAllByText('− old')).toHaveLength(2);
    expect(screen.getAllByText('+ new')).toHaveLength(2);
    await render(<Markdown text={'```yaml\n- a\n- b\n```'} />);
    expect(screen.queryByRole('button', { name: '复制改后的' })).toBeNull();
  });
});

describe('images that were handed over', () => {
  const media = (attached: Media['attached']) =>
    ({
      workdir: '/w',
      attached,
      images: attached,
      exists: { peek: () => null, check: async () => null },
      gen: 0,
      attachment: () => undefined,
      openImage: jest.fn(),
      openUrl: jest.fn(),
    }) satisfies Media;

  it('show, or say why they cannot be seen', async () => {
    const attached = cachedLoader(async (id) => {
      if (id === 'a_1') return 'data:image/png;base64,AAA=';
      throw new Error('图在「书房」上，现在连不上那台设备');
    });
    await render(
      <MediaContext.Provider value={media(attached)}>
        <Markdown
          text={
            '![首页](rift-attachment://a_1)\n\n![设置](rift-attachment://a_2)\n\n![](rift-attachment://a_3)\n\n![草稿](none.png)'
          }
        />
      </MediaContext.Provider>,
    );
    expect(await screen.findByLabelText('查看 首页')).toBeOnTheScreen();
    const why = '（看不到这张图：图在「书房」上，现在连不上那台设备）';
    expect(await screen.findByText(`设置${why}`)).toBeOnTheScreen();
    expect(screen.getByText(`图片${why}`)).toBeOnTheScreen();
    expect(screen.getByText('草稿')).toBeOnTheScreen();
  });
});
