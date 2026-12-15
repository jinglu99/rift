const path = require('path');

const versionCode = require('./plugins/version-code');

// make mobile-native publishes the phone node AAR here; Gradle needs an absolute path to the local maven repo.
module.exports = ({ config }) => ({
  ...config,
  android: { ...config.android, versionCode: versionCode(config.version) },
  plugins: [
    ...config.plugins,
    [
      'expo-build-properties',
      {
        android: {
          extraMavenRepos: [
            path.join(__dirname, 'modules/rift-node/android/libs/repo'),
          ],
        },
      },
    ],
    './plugins/with-loopback-cleartext',
    './plugins/with-release-signing',
  ],
});
