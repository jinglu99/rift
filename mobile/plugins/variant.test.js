const applyVariant = require('./variant');
const { expo } = require('../app.json');

describe('applyVariant', () => {
  it('leaves the release app as it is without a variant', () => {
    expect(applyVariant(expo, undefined)).toBe(expo);
  });

  it('gives the test package its own id, name and scheme so it installs beside the release app', () => {
    const out = applyVariant(expo, 'test');
    expect(out.android.package).toBe('wang.jinglu.rift.test');
    expect(out.ios.bundleIdentifier).toBe('wang.jinglu.rift.test');
    expect(out.name).toBe('Rift 测试版');
    expect(out.scheme).toBe('rift-test');
    expect(out.extra.variant).toBe('test');
    expect(out.android.adaptiveIcon).toEqual(expo.android.adaptiveIcon);
    expect(out.version).toBe(expo.version);
  });

  it('refuses an unknown variant instead of building the release app', () => {
    expect(() => applyVariant(expo, 'staging')).toThrow(/RIFT_APP_VARIANT/);
  });
});
