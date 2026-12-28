import fs from 'node:fs';
import path from 'node:path';
import { expect, test } from '@playwright/test';
import { launch, openNewTask, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const onePixelBase64 =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';

async function dropFiles(
  page: Rig['page'],
  selector: string,
  files: { name: string; mime: string; base64: string }[],
) {
  await page.locator(selector).evaluate((el, list) => {
    const dt = new DataTransfer();
    for (const f of list) {
      const bin = atob(f.base64);
      const arr = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) arr[i] = bin.charCodeAt(i);
      dt.items.add(new File([arr], f.name, { type: f.mime }));
    }
    el.dispatchEvent(
      new DragEvent('drop', {
        bubbles: true,
        cancelable: true,
        dataTransfer: dt,
      }),
    );
  }, files);
}

async function pasteImage(
  page: Rig['page'],
  selector: string,
  file: { name: string; mime: string; base64: string },
) {
  await page.locator(selector).evaluate((el, f) => {
    const dt = new DataTransfer();
    const bin = atob(f.base64);
    const arr = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) arr[i] = bin.charCodeAt(i);
    dt.items.add(new File([arr], f.name, { type: f.mime }));
    const ev = new ClipboardEvent('paste', {
      bubbles: true,
      cancelable: true,
      clipboardData: dt,
    });
    el.dispatchEvent(ev);
  }, file);
}

test('new task and follow-up support drag-drop, paste, image lightbox and text file preview', async () => {
  rig = await launch();
  const { page } = rig;

  // 1. New task with dragged image only (no text).
  await openNewTask(page);
  await dropFiles(page, '.big .box', [
    { name: 'shot.png', mime: 'image/png', base64: onePixelBase64 },
  ]);
  const draftStrip = page.getByRole('list', { name: '待发送附件' });
  await expect(draftStrip).toContainText('shot.png');
  await expect(draftStrip.getByLabel('上传中')).toHaveCount(0);

  const startBtn = page.getByRole('button', { name: '开始' });
  await expect(startBtn).toBeEnabled();
  await startBtn.click();

  await expect(page.locator('.head .title:visible')).toHaveText(
    '图片：shot.png',
  );
  const expectedBytes = Buffer.from(onePixelBase64, 'base64').length;
  await expect(page.locator('.say')).toContainText(
    `[image:image/png:${expectedBytes}B]`,
  );

  // Click image thumbnail inside the user bubble -> opens lightbox, Escape closes it.
  const thumbBtn = page.getByRole('button', { name: '预览 shot.png' });
  await expect(thumbBtn).toBeVisible();
  await expect(thumbBtn.locator('img')).toBeVisible();
  await thumbBtn.click();
  const dialog = page.getByRole('dialog', { name: '附件预览：shot.png' });
  await expect(dialog).toBeVisible();
  expect(
    await dialog
      .locator('img')
      .evaluate((el: HTMLImageElement) => el.naturalWidth),
  ).toBe(1);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);

  // 2. Follow-up message: paste an image + drop a log file, send with [[read_attachment]].
  const logBase64 = Buffer.from('first line\nsecond line\n').toString('base64');
  await pasteImage(page, '.composer textarea', {
    name: 'pasted.png',
    mime: 'image/png',
    base64: onePixelBase64,
  });
  await dropFiles(page, '.composer .box', [
    { name: 'trace.log', mime: 'text/plain', base64: logBase64 },
  ]);
  const taskStrip = page.getByRole('list', { name: '待发送附件' });
  await expect(taskStrip).toContainText('pasted.png');
  await expect(taskStrip).toContainText('trace.log');
  await expect(taskStrip.getByLabel('上传中')).toHaveCount(0);

  await page.getByLabel('消息', { exact: true }).fill('[[read_attachment]]');
  await page.getByRole('button', { name: '发送' }).click();

  // Verify fakeclaude auto-allowed Read on the attachment file and replied.
  await expect(page.locator('.feed')).toContainText('ok:');
  // Click the file pill in the user bubble to open text preview with line numbers.
  await page.getByRole('button', { name: '查看 trace.log' }).click();
  const textDialog = page.getByRole('dialog', { name: '附件预览：trace.log' });
  await expect(textDialog).toBeVisible();
  await expect(textDialog.locator('.fsrc')).toContainText('second line');
  await expect(textDialog.locator('.fln')).toContainText('2');
  await textDialog.getByRole('button', { name: '关闭预览' }).click();
  await expect(textDialog).toHaveCount(0);

  // 3. Rejects more than 5 attachments with a clear Chinese error message.
  const sixFiles = Array.from({ length: 6 }, (_, i) => ({
    name: `f${i}.txt`,
    mime: 'text/plain',
    base64: Buffer.from(`hi ${i}`).toString('base64'),
  }));
  await dropFiles(page, '.composer .box', sixFiles);
  await expect(page.locator('.form-err')).toContainText(
    '最多只能附带 5 个附件',
  );
});

test('shows images the agent returned: tool results and project images in replies', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  fs.writeFileSync(
    path.join(workdir, 'shot.png'),
    Buffer.from(onePixelBase64, 'base64'),
  );

  // 1. A tool result with an image: expand the step, see the thumbnail, open the lightbox.
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', workdir);
  await page.getByLabel('要做的事').fill('[[image_result png,svg]]');
  await page.getByRole('button', { name: '开始' }).click();
  await expect(page.locator('.say')).toContainText('看完了');
  await page.locator('.feed details.tool summary').first().click();
  const thumb = page.getByRole('button', { name: '预览 image-1.png' });
  await expect(thumb.locator('img')).toBeVisible();
  await expect(page.getByRole('button', { name: /^预览 image-2/ })).toHaveCount(
    0,
  );
  await thumb.click();
  const dialog = page.getByRole('dialog', { name: '附件预览：image-1.png' });
  expect(
    await dialog
      .locator('img')
      .evaluate((el: HTMLImageElement) => el.naturalWidth),
  ).toBe(1);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);

  // 2. A reply with a project image and a network image: only the project one loads.
  await page
    .getByLabel('消息', { exact: true })
    .fill('![效果图](shot.png) ![网图](https://example.com/a.png)');
  await page.getByRole('button', { name: '发送' }).click();
  const shown = page.locator('.say img.md-img[alt="效果图"]');
  await expect(shown).toBeVisible();
  expect(await shown.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(
    1,
  );
  await expect(page.locator('.say').last()).toContainText('网图');
  await expect(page.locator('.say img[alt="网图"]')).toHaveCount(0);
});

test('shows an image the agent delivered with send_image and opens it large', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  fs.mkdirSync(path.join(workdir, 'out'));
  fs.writeFileSync(
    path.join(workdir, 'out', 'chart.png'),
    Buffer.from(onePixelBase64, 'base64'),
  );
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', workdir);
  await page.getByLabel('要做的事').fill('[[send_image out/chart.png]]');
  await page.getByRole('button', { name: '开始' }).click();
  await expect(page.getByText('发送图片 out/chart.png')).toBeVisible();
  const shown = page.locator('.say img.md-img.zoom[alt="截图"]');
  await expect(shown).toBeVisible();
  expect(await shown.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(
    1,
  );
  await shown.click();
  const dialog = page.getByRole('dialog', { name: '附件预览：截图' });
  expect(
    await dialog
      .locator('img')
      .evaluate((el: HTMLImageElement) => el.naturalWidth),
  ).toBe(1);
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
});

test('a long pasted text is a card in the composer and in the message, and reaches the agent whole', async () => {
  rig = await launch();
  const { page } = rig;
  const paste = (selector: string, text: string) =>
    page.locator(selector).evaluate((el, t) => {
      const dt = new DataTransfer();
      dt.setData('text/plain', t);
      el.dispatchEvent(
        new ClipboardEvent('paste', {
          bubbles: true,
          cancelable: true,
          clipboardData: dt,
        }),
      );
    }, text);
  const long = Array.from({ length: 30 }, (_, i) => `日志 ${i + 1}`).join('\n');
  const cards = page.getByRole('list', { name: '复制的文本' });
  const card = page.getByRole('button', { name: '查看复制的文本，30 行' });
  const dialog = page.getByRole('dialog', { name: '复制的文本' });

  await openNewTask(page);
  await page.getByLabel('要做的事').fill('看下这段日志');
  await paste('.big textarea', long);
  await expect(cards).toContainText('30 行');
  await expect(page.getByLabel('要做的事')).toHaveValue('看下这段日志');
  await page.getByRole('button', { name: '开始' }).click();

  await expect(page.locator('.head .title:visible')).toHaveText('看下这段日志');
  await expect(page.locator('.me')).toContainText('看下这段日志');
  await expect(page.locator('.me')).not.toContainText('日志 30');
  // The fake agent says back what it was told.
  await expect(page.locator('.say')).toContainText('日志 30');
  await card.click();
  await expect(dialog).toContainText('日志 30');
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);

  // It can be changed after all, or left out.
  await paste('.box textarea >> visible=true', long);
  await cards.getByRole('button', { name: /^查看/ }).click();
  await dialog.getByRole('button', { name: '放进输入框修改' }).click();
  await expect(cards).toHaveCount(0);
  await expect(page.getByLabel('消息', { exact: true })).toHaveValue(long);
  await page.getByLabel('消息', { exact: true }).fill('');
  await paste('.box textarea >> visible=true', long);
  await cards.getByRole('button', { name: '移除复制的文本' }).click();
  await expect(cards).toHaveCount(0);
});
