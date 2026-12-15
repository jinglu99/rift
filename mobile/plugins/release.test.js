const { addReleaseSigning } = require('./with-release-signing');
const versionCode = require('./version-code');

// The parts of Expo's generated android/app/build.gradle that the plugin edits.
const GRADLE = `android {
    signingConfigs {
        debug {
            storeFile file('debug.keystore')
        }
    }
    buildTypes {
        debug {
            signingConfig signingConfigs.debug
        }
        release {
            // Caution!
            signingConfig signingConfigs.debug
            minifyEnabled enableMinifyInReleaseBuilds
        }
    }
}
`;

describe('addReleaseSigning', () => {
  it('signs release builds with the key named by RIFT_ANDROID_SIGNING and debug builds as before', () => {
    const out = addReleaseSigning(GRADLE);
    expect(out).toMatch(
      /signingConfigs \{\s+release \{\s+def riftSigning = System\.getenv\('RIFT_ANDROID_SIGNING'\)/,
    );
    const release = out.slice(
      out.indexOf('release {', out.indexOf('buildTypes {')),
    );
    expect(release).toMatch(
      /^release \{\s+\/\/ Caution!\s+signingConfig System\.getenv\('RIFT_ANDROID_SIGNING'\) \? signingConfigs\.release : signingConfigs\.debug\s+minifyEnabled/,
    );
    const debug = out.slice(
      out.indexOf('debug {', out.indexOf('buildTypes {')),
    );
    expect(debug).toMatch(
      /^debug \{\s+signingConfig signingConfigs\.debug\s+\}/,
    );
  });

  it('keeps passwords out of the generated project', () => {
    const out = addReleaseSigning(GRADLE);
    expect(out).not.toMatch(/storePassword\s+['"]/);
    expect(out).toContain("storePassword p['storePassword']");
  });

  it('runs once when prebuild applies it again', () => {
    const once = addReleaseSigning(GRADLE);
    expect(addReleaseSigning(once)).toBe(once);
  });

  it('refuses a build.gradle it does not recognise instead of shipping a debug-signed release', () => {
    expect(() =>
      addReleaseSigning(
        GRADLE.replace(/signingConfig signingConfigs\.debug/g, ''),
      ),
    ).toThrow(/找不到/);
  });
});

describe('versionCode', () => {
  it.each([
    ['0.1.1', 101],
    ['0.2.0', 200],
    ['1.2.3', 10203],
  ])('%s -> %i', (v, code) => expect(versionCode(v)).toBe(code));

  it.each(['0.1', '0.100.0', 'v0.1.1'])('rejects %s', (v) =>
    expect(() => versionCode(v)).toThrow(),
  );
});
