import fs from 'node:fs';
import path from 'node:path';
import { expect, type Page, test } from '@playwright/test';
import {
  launch,
  launchWeb,
  loginWeb,
  openNewTask,
  pick,
  riftdCall,
} from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

const drop = (page: Page, name: string, text: string) =>
  page.locator('.big .box').evaluate(
    (el, f) => {
      const dt = new DataTransfer();
      dt.items.add(new File([f.text], f.name, { type: 'text/plain' }));
      el.dispatchEvent(
        new DragEvent('drop', {
          bubbles: true,
          cancelable: true,
          dataTransfer: dt,
        }),
      );
    },
    { name, text },
  );
const text = (page: Page) => page.getByLabel('要做的事');
const said = (page: Page) => page.getByRole('main').getByRole('status');
const start = (page: Page) =>
  page.getByRole('button', { name: '开始', exact: true });

// Decision 0286.
test('a device that was chosen and goes away stays chosen; what is written goes on there or, when asked, on another', async () => {
  test.slow();
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');
  fs.mkdirSync(path.join(box.home, 'site'));
  await riftdCall(box.socket, 'POST', '/v1/workdirs', {
    path: path.join(box.home, 'site'),
  });
  await openNewTask(page);
  await expect(async () => {
    await pick(page, '执行设备', 'box');
  }).toPass({ timeout: 60_000 });
  await text(page).fill('照附件改');
  await drop(page, 'notes.txt', '第一行');
  const files = page.getByRole('list', { name: '待发送附件' });
  await expect(files).toContainText('notes.txt');
  await expect(files.getByLabel('上传中')).toHaveCount(0);
  await expect(start(page)).toBeEnabled({ timeout: 20_000 });

  await box.stop();
  await expect(said(page)).toContainText('「box」离线了，先发不出去', {
    timeout: 60_000,
  });
  await expect(said(page)).toContainText('附件会自动重新传');
  await expect(start(page)).toBeDisabled();
  await expect(page.getByRole('button', { name: '执行设备' })).toContainText(
    'box· 离线',
  );
  await expect(text(page)).toHaveValue('照附件改');
  await expect(files).toContainText('notes.txt');

  await box.restart();
  await expect(said(page)).toHaveCount(0, { timeout: 60_000 });
  await expect(start(page)).toBeEnabled({ timeout: 20_000 });

  await box.stop();
  await said(page)
    .getByRole('button', { name: /^换到/ })
    .click({ timeout: 60_000 });
  await expect(said(page)).toHaveCount(0);
  await expect(files).toContainText('notes.txt');
  await expect(files.getByLabel('上传中')).toHaveCount(0);
  // box has site only, so the project is for the user to pick.
  await page.getByRole('button', { name: '项目', exact: true }).click();
  await page
    .getByRole('listbox', { name: '选择项目' })
    .getByRole('option', { name: 'proj', exact: true })
    .click();
  await start(page).click();
  await expect(page.locator('.say').first()).toContainText('notes.txt', {
    timeout: 20_000,
  });
  await expect(page.locator('.head .title:visible')).toHaveText('照附件改');
});

test('a start whose answer got lost is made once, and the page finds out', async () => {
  test.slow();
  const rig = await launchWeb();
  close = rig.close;
  const { page, box } = rig;
  await loginWeb(page);
  const tasks = async () =>
    (await riftdCall(box.socket, 'GET', '/v1/tasks')).data as {
      title: string;
    }[];
  const only = async (title: string) =>
    (await tasks()).filter((t) => t.title === title).length;
  const begin = async (title: string) => {
    await openNewTask(page);
    await text(page).fill(title);
    await expect(start(page)).toBeEnabled({ timeout: 20_000 });
    await start(page).click();
  };

  // It never got there: the user begins it once more.
  await page.route('**/v1/tasks', (r) =>
    r.request().method() === 'POST' ? r.abort() : r.continue(),
  );
  await begin('没有送到的');
  await expect(said(page)).toContainText('再点开始也不会开出两份');
  await page.unroute('**/v1/tasks');
  await page.waitForTimeout(2_000);
  expect(await only('没有送到的')).toBe(0);
  await start(page).click();
  await expect(page.locator('.head .title:visible')).toHaveText('没有送到的', {
    timeout: 20_000,
  });
  expect(await only('没有送到的')).toBe(1);

  // It did, and only the answer is gone.
  await page.route('**/v1/tasks', async (r) => {
    if (r.request().method() !== 'POST') return r.continue();
    await r.fetch();
    await r.abort();
  });
  await begin('答复丢了的');
  await expect(said(page)).toContainText('收到了，任务已经开始', {
    timeout: 20_000,
  });
  await page.unroute('**/v1/tasks');
  await expect(start(page)).toBeDisabled();
  await said(page).getByRole('button', { name: '打开任务' }).click();
  await expect(page.locator('.head .title:visible')).toHaveText('答复丢了的');
  expect(await only('答复丢了的')).toBe(1);
});
