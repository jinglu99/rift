import { expect, test } from '@playwright/test';
import { launchWeb, loginWeb } from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

test('code, quotes and what a change comes to are copied from an answer with one click', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await page.evaluate(() => {
    const w = window as unknown as { got: string[] };
    w.got = [];
    navigator.clipboard.writeText = async (t) => void w.got.push(t);
  });
  const got = () =>
    page.evaluate(() => (window as unknown as { got: string[] }).got.at(-1));
  // Nothing can begin before it is known where.
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir, { timeout: 20_000 });
  // The fake agent says back what it was told.
  await page
    .getByLabel('要做的事')
    .fill(
      '看\n\n> 把 **它** 更新\n\n```diff\n  a\n- b\n+ c\n```\n\n```sh\nls -l\n```',
    );
  await page.getByLabel('要做的事').press('Enter');
  const answer = page.locator('.say.md').last();
  await answer.getByRole('button', { name: '复制引用' }).click();
  await expect.poll(got).toBe('把 它 更新');
  await expect(answer.getByRole('button', { name: '已复制' })).toBeVisible();
  await answer.getByRole('button', { name: '复制改后的' }).click();
  await expect.poll(got).toBe('a\nc');
  await answer.getByRole('button', { name: '复制改前的' }).click();
  await expect.poll(got).toBe('a\nb');
  await answer.getByRole('button', { name: '复制代码' }).first().click();
  await expect.poll(got).toBe('  a\n- b\n+ c');
  await answer.getByRole('button', { name: '复制代码' }).last().click();
  await expect.poll(got).toBe('ls -l');

  // Before and after next to each other.
  await answer.getByRole('button', { name: '左右分开' }).click();
  const [was, is] = [
    answer.locator('.half.d-del'),
    answer.locator('.half.d-add'),
  ];
  await expect(was).toHaveText('− b');
  const [l, r] = [await was.boundingBox(), await is.boundingBox()];
  expect(l!.y).toBe(r!.y);
  expect(r!.x).toBeGreaterThanOrEqual(l!.x + l!.width);
  expect(
    await page.evaluate(() => localStorage.getItem('rift.diff_view')),
  ).toBe('two');
  await answer.getByRole('button', { name: '复制改后的' }).click();
  await expect.poll(got).toBe('a\nc');
  await answer.getByRole('button', { name: '合在一起' }).click();
  await expect(was).toHaveCount(0);

  // As in a page that did not come over https.
  await page.evaluate(() => {
    const w = window as unknown as { got: string[] };
    Object.defineProperty(navigator, 'clipboard', { value: undefined });
    document.addEventListener('copy', () =>
      w.got.push(
        (document.activeElement as HTMLTextAreaElement | null)?.value ?? '',
      ),
    );
  });
  await answer.getByRole('button', { name: '复制引用' }).click();
  await expect.poll(got).toBe('把 它 更新');
});
