const { withAppBuildGradle } = require('expo/config-plugins');

// Release builds are signed with the configured key when RIFT_ANDROID_SIGNING names a properties
// file outside the repo (decisions 0026, 0117). Gradle reads it at build time, so neither the path
// nor the passwords end up in the generated project, on a command line or in a log.
const SIGNING = `
        release {
            def riftSigning = System.getenv('RIFT_ANDROID_SIGNING')
            if (riftSigning) {
                def p = new Properties()
                file(riftSigning).withInputStream { p.load(it) }
                ['storeFile', 'storePassword', 'keyAlias', 'keyPassword'].each { k ->
                    if (!p[k]) throw new GradleException("RIFT_ANDROID_SIGNING 文件里缺少 " + k)
                }
                storeFile file(p['storeFile'])
                storePassword p['storePassword']
                keyAlias p['keyAlias']
                keyPassword p['keyPassword']
            }
        }`;

const RELEASE_USES = `signingConfig System.getenv('RIFT_ANDROID_SIGNING') ? signingConfigs.release : signingConfigs.debug`;

function addReleaseSigning(gradle) {
  if (gradle.includes('RIFT_ANDROID_SIGNING')) return gradle;
  const DEBUG = 'signingConfig signingConfigs.debug';
  const configs = gradle.indexOf('signingConfigs {');
  const release = gradle.indexOf('release {', gradle.indexOf('buildTypes {'));
  const uses = release < 0 ? -1 : gradle.indexOf(DEBUG, release);
  if (configs < 0 || release < 0 || uses < 0) {
    throw new Error(
      'with-release-signing: app/build.gradle 的结构变了，找不到 signingConfigs 或 buildTypes.release 的 signingConfig',
    );
  }
  const open = configs + 'signingConfigs {'.length;
  return (
    gradle.slice(0, open) +
    SIGNING +
    gradle.slice(open, uses) +
    RELEASE_USES +
    gradle.slice(uses + DEBUG.length)
  );
}

module.exports = function withReleaseSigning(config) {
  return withAppBuildGradle(config, (c) => {
    c.modResults.contents = addReleaseSigning(c.modResults.contents);
    return c;
  });
};
module.exports.addReleaseSigning = addReleaseSigning;
