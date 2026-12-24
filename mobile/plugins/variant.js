// RIFT_APP_VARIANT=test is the package CI builds on every dev push (decision 0075): its own id, name and
// link scheme so it installs beside the release app, signed with a separate test key.
module.exports = function applyVariant(config, variant) {
  if (!variant) return config;
  if (variant !== 'test')
    throw new Error(`未知的 RIFT_APP_VARIANT：${variant}`);
  return {
    ...config,
    name: `${config.name} 测试版`,
    scheme: `${config.scheme}-test`,
    extra: { ...config.extra, variant },
    ios: {
      ...config.ios,
      bundleIdentifier: `${config.ios.bundleIdentifier}.test`,
    },
    android: { ...config.android, package: `${config.android.package}.test` },
  };
};
