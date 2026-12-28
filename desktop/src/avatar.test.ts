import { describe, expect, it } from 'vitest';
import {
  avatarText,
  cropped,
  dragged,
  faceOf,
  wholePicture,
} from '../../shared/avatar';

describe('how a boss looks', () => {
  it('is what the user picked, else the end of its name', () => {
    expect(faceOf('小北', undefined)).toEqual({
      image: '',
      text: '北',
      color: 'ink',
    });
    expect(faceOf('小北', { text: '🌱', color: 'green' })).toMatchObject({
      text: '🌱',
      color: 'green',
    });
    expect(faceOf('小北', { image: 'QUJD' }).image).toBe(
      'data:image/jpeg;base64,QUJD',
    );
    // A color of a newer Rift.
    expect(faceOf('船长👩‍🚀', { color: 'pink' })).toMatchObject({
      text: '👩‍🚀',
      color: 'ink',
    });
  });

  it('takes one emoji or two characters of what is typed', () => {
    expect(avatarText(' 小 北京 ')).toBe('小北');
    expect(avatarText('我👩‍🚀好')).toBe('👩‍🚀');
    expect(avatarText('  ')).toBe('');
  });

  it('takes a square out of a picture and keeps it inside', () => {
    expect(cropped(400, 200, wholePicture)).toEqual({
      side: 200,
      left: 100,
      top: 0,
    });
    expect(cropped(400, 200, { zoom: 2, x: 0, y: 1 })).toEqual({
      side: 100,
      left: 0,
      top: 100,
    });
    // Moved to the right by a quarter of the preview, more of the left shows.
    const c = dragged(400, 200, wholePicture, 40, 40, 160);
    expect(cropped(400, 200, c)).toEqual({ side: 200, left: 50, top: 0 });
    const far = dragged(400, 200, c, 9_999, 0, 160);
    expect(cropped(400, 200, far).left).toBe(0);
    expect(cropped(400, 200, dragged(400, 200, far, -40, 0, 160)).left).toBe(
      50,
    );
  });
});
