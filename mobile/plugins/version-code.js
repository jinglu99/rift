// Android only installs an update over an older build when its versionCode is larger, so it is
// derived from VERSION: 0.1.1 -> 101, 1.2.3 -> 10203.
module.exports = function versionCode(version) {
  const m = /^(\d+)\.(\d+)\.(\d+)$/.exec(version);
  if (!m) throw new Error(`版本号 ${version} 不是 x.y.z`);
  const [maj, min, patch] = m.slice(1).map(Number);
  if (min > 99 || patch > 99)
    throw new Error(`版本号 ${version} 的次版本或修订号超过 99`);
  return maj * 10000 + min * 100 + patch;
};
