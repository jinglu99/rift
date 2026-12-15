import { describe, expect, it } from 'vitest';
import { externalUrl } from './links';

describe('externalUrl', () => {
  it.each([
    ['https://example.com/a?b=1', 'https://example.com/a?b=1'],
    ['http://127.0.0.1:8080', 'http://127.0.0.1:8080/'],
    ['javascript:alert(1)', null],
    ['file:///etc/passwd', null],
    ['mailto:a@b.c', null],
    ['/relative', null],
    ['', null],
    [42, null],
  ])('%s', (href, want) => {
    expect(externalUrl(href)).toBe(want);
  });
});
