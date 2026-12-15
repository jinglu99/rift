const path = require('path');

// make mobile-native publishes the phone node AAR here; Gradle needs an absolute path to the local maven repo.
module.exports = ({ config }) => ({
  ...config,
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
  ],
});
