import { fireEvent, render, screen } from '@testing-library/react-native';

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
