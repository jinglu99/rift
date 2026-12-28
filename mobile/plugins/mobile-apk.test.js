const { execFileSync, spawnSync } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');

const REPO_ROOT = path.resolve(__dirname, '../..');
const MOBILE_APK_SCRIPT = path.join(REPO_ROOT, 'scripts/mobile-apk.sh');
const CERT_CHECK_SCRIPT = path.join(REPO_ROOT, 'scripts/apk-cert-check.sh');
const CI_SIGNING_SCRIPT = path.join(REPO_ROOT, 'scripts/ci-android-signing.sh');

const DEBUG_CERT =
  'Signer #1 certificate DN: CN=Android Debug, O=Android, C=US\n' +
  'Signer #1 certificate SHA-256 digest: 1111111111111111111111111111111111111111111111111111111111111111\n';
const RELEASE_CERT =
  'Signer #1 certificate DN: CN=Rift\n' +
  'Signer #1 certificate SHA-256 digest: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n';

const OTHER_CERT = RELEASE_CERT.replace(/a{64}/, 'b'.repeat(64));

const tempDirs = [];

function makeTempDir(prefix) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  tempDirs.push(dir);
  return dir;
}

function writeExecutable(filePath, content) {
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  fs.writeFileSync(filePath, content, { mode: 0o755 });
}

function cleanBaseEnv() {
  const env = { ...process.env };
  delete env.CI;
  delete env.GITHUB_ACTIONS;
  delete env.RIFT_APP_VARIANT;
  delete env.RIFT_ANDROID_SIGNING;
  delete env.RIFT_REQUIRE_SIGNING;
  delete env.SIGNING_PREFIX;
  delete env.SIGNING_KEYSTORE_BASE64;
  delete env.SIGNING_STORE_PASSWORD;
  delete env.SIGNING_KEY_ALIAS;
  delete env.SIGNING_KEY_PASSWORD;
  return env;
}

function createFixture() {
  const root = makeTempDir('rift-apk-test-');
  const repo = path.join(root, 'repo');
  const fakeBin = path.join(root, 'bin');
  const androidHome = path.join(root, 'android-sdk');
  const signingDir = path.join(root, 'signing');

  fs.mkdirSync(path.join(repo, 'scripts'), { recursive: true });
  fs.copyFileSync(MOBILE_APK_SCRIPT, path.join(repo, 'scripts/mobile-apk.sh'));
  fs.chmodSync(path.join(repo, 'scripts/mobile-apk.sh'), 0o755);
  fs.copyFileSync(
    CERT_CHECK_SCRIPT,
    path.join(repo, 'scripts/apk-cert-check.sh'),
  );
  fs.chmodSync(path.join(repo, 'scripts/apk-cert-check.sh'), 0o755);
  fs.writeFileSync(path.join(repo, 'VERSION'), '0.1.1\n');

  const aarPath = path.join(
    repo,
    'mobile/modules/rift-node/android/libs/repo/rift/riftbind/0.0.0/riftbind-0.0.0.aar',
  );
  fs.mkdirSync(path.dirname(aarPath), { recursive: true });
  fs.writeFileSync(aarPath, 'fake-aar');
  fs.writeFileSync(
    path.join(repo, 'mobile/release-cert.sha256'),
    `${'a'.repeat(64)}\n`,
  );

  writeExecutable(
    path.join(repo, 'mobile/android/gradlew'),
    '#!/bin/sh\nset -eu\nmkdir -p app/build/outputs/apk/release\nprintf "fake-apk" > app/build/outputs/apk/release/app-release.apk\n',
  );
  writeExecutable(path.join(fakeBin, 'npx'), '#!/bin/sh\nexit 0\n');
  writeExecutable(
    path.join(androidHome, 'build-tools/35.0.0/apksigner'),
    `#!/bin/sh
set -eu
for apk; do :; done
[ -s "$apk.cert" ] && exec cat "$apk.cert"
[ -n "\${FAKE_APKSIGNER_CERT:-}" ] || { echo "DOES NOT VERIFY"; exit 1; }
printf "%s" "$FAKE_APKSIGNER_CERT"
`,
  );

  fs.mkdirSync(signingDir, { recursive: true });
  const keystore = path.join(signingDir, 'rift.jks');
  fs.writeFileSync(keystore, 'fake-keystore-bytes');
  const signingProps = path.join(signingDir, 'android-signing.properties');
  fs.writeFileSync(
    signingProps,
    [
      `storeFile=${keystore}`,
      'storePassword=super-secret-store-pass',
      'keyAlias=rift',
      'keyPassword=super-secret-key-pass',
      '',
    ].join('\n'),
  );

  return {
    root,
    repo,
    fakeBin,
    androidHome,
    signingDir,
    keystore,
    signingProps,
    runApk(extraEnv = {}) {
      const env = {
        ...cleanBaseEnv(),
        ANDROID_HOME: androidHome,
        JAVA_HOME: fakeBin,
        PATH: `${fakeBin}:${process.env.PATH}`,
        FAKE_APKSIGNER_CERT: RELEASE_CERT,
        ...extraEnv,
      };
      try {
        const stdout = execFileSync(
          '/bin/sh',
          [path.join(repo, 'scripts/mobile-apk.sh')],
          { env, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] },
        );
        return { status: 0, stdout, stderr: '' };
      } catch (err) {
        return {
          status: err.status ?? 1,
          stdout: err.stdout ? String(err.stdout) : '',
          stderr: err.stderr ? String(err.stderr) : '',
        };
      }
    },
  };
}

function runCiSigning(args, extraEnv = {}) {
  const env = {
    ...cleanBaseEnv(),
    ...extraEnv,
  };
  try {
    const stdout = execFileSync('/bin/sh', [CI_SIGNING_SCRIPT, ...args], {
      env,
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    return { status: 0, stdout, stderr: '' };
  } catch (err) {
    return {
      status: err.status ?? 1,
      stdout: err.stdout ? String(err.stdout) : '',
      stderr: err.stderr ? String(err.stderr) : '',
    };
  }
}

afterEach(() => {
  while (tempDirs.length > 0) {
    fs.rmSync(tempDirs.pop(), { recursive: true, force: true });
  }
});

describe('scripts/mobile-apk.sh', () => {
  it('builds a signed release APK when RIFT_ANDROID_SIGNING is valid', () => {
    const fx = createFixture();
    const res = fx.runApk({ RIFT_ANDROID_SIGNING: fx.signingProps });
    expect(res.status).toBe(0);
    expect(
      fs.existsSync(path.join(fx.repo, 'bin/rift-0.1.1-android-arm64.apk')),
    ).toBe(true);
    expect(res.stdout).toContain('certificate SHA-256 digest');
    expect(res.stdout + res.stderr).not.toContain('super-secret');
  });

  it('builds a signed test APK when RIFT_APP_VARIANT=test and RIFT_ANDROID_SIGNING is set', () => {
    const fx = createFixture();
    const res = fx.runApk({
      CI: 'true',
      RIFT_APP_VARIANT: 'test',
      RIFT_ANDROID_SIGNING: fx.signingProps,
    });
    expect(res.status).toBe(0);
    expect(
      fs.existsSync(
        path.join(fx.repo, 'bin/rift-0.1.1-test-android-arm64.apk'),
      ),
    ).toBe(true);
    expect(res.stdout + res.stderr).not.toContain('super-secret');
  });

  it('rejects a debug-signed APK for test variant when RIFT_ANDROID_SIGNING is provided', () => {
    const fx = createFixture();
    const res = fx.runApk({
      RIFT_APP_VARIANT: 'test',
      RIFT_ANDROID_SIGNING: fx.signingProps,
      FAKE_APKSIGNER_CERT: DEBUG_CERT,
    });
    expect(res.status).not.toBe(0);
    expect(res.stderr).toMatch(/调试密钥/);
    expect(
      fs.existsSync(
        path.join(fx.repo, 'bin/rift-0.1.1-test-android-arm64.apk'),
      ),
    ).toBe(false);
  });

  it('rejects a debug-signed release APK', () => {
    const fx = createFixture();
    const res = fx.runApk({
      RIFT_ANDROID_SIGNING: fx.signingProps,
      FAKE_APKSIGNER_CERT: DEBUG_CERT,
    });
    expect(res.status).not.toBe(0);
    expect(res.stderr).toMatch(/调试密钥/);
  });

  it.each([
    ['an unsigned', '', /没有有效签名/],
    ['another key’s', OTHER_CERT, /不一致/],
    ['a twice signed', RELEASE_CERT + OTHER_CERT, /不一致/],
  ])('leaves no release APK behind for %s build', (_, cert, why) => {
    const fx = createFixture();
    const res = fx.runApk({
      RIFT_ANDROID_SIGNING: fx.signingProps,
      FAKE_APKSIGNER_CERT: cert,
    });
    expect(res.status).not.toBe(0);
    expect(res.stderr).toMatch(why);
    expect(
      fs.existsSync(path.join(fx.repo, 'bin/rift-0.1.1-android-arm64.apk')),
    ).toBe(false);
  });

  it('does not hold test APKs to the release certificate', () => {
    const fx = createFixture();
    const res = fx.runApk({
      RIFT_APP_VARIANT: 'test',
      RIFT_ANDROID_SIGNING: fx.signingProps,
      FAKE_APKSIGNER_CERT: OTHER_CERT,
    });
    expect(res.status).toBe(0);
  });

  it('allows local unsigned test APK fallback to debug key when RIFT_ANDROID_SIGNING is unset', () => {
    const fx = createFixture();
    const res = fx.runApk({
      RIFT_APP_VARIANT: 'test',
      FAKE_APKSIGNER_CERT: DEBUG_CERT,
    });
    expect(res.status).toBe(0);
    expect(
      fs.existsSync(
        path.join(fx.repo, 'bin/rift-0.1.1-test-android-arm64.apk'),
      ),
    ).toBe(true);
  });

  it.each([
    { CI: 'true' },
    { GITHUB_ACTIONS: 'true' },
    { RIFT_REQUIRE_SIGNING: '1' },
  ])('refuses test APK without RIFT_ANDROID_SIGNING in CI (%j)', (ciEnv) => {
    const fx = createFixture();
    const res = fx.runApk({
      ...ciEnv,
      RIFT_APP_VARIANT: 'test',
      FAKE_APKSIGNER_CERT: DEBUG_CERT,
    });
    expect(res.status).not.toBe(0);
    expect(res.stderr).toMatch(/RIFT_ANDROID_SIGNING/);
  });

  it('refuses release APK without RIFT_ANDROID_SIGNING', () => {
    const fx = createFixture();
    const res = fx.runApk({});
    expect(res.status).not.toBe(0);
    expect(res.stderr).toMatch(/RIFT_ANDROID_SIGNING/);
  });

  it('refuses unknown RIFT_APP_VARIANT', () => {
    const fx = createFixture();
    const res = fx.runApk({
      RIFT_APP_VARIANT: 'staging',
      RIFT_ANDROID_SIGNING: fx.signingProps,
    });
    expect(res.status).not.toBe(0);
    expect(res.stderr).toMatch(/RIFT_APP_VARIANT/);
  });

  it('refuses relative, in-repo, or missing RIFT_ANDROID_SIGNING paths', () => {
    const fx = createFixture();
    const inRepo = path.join(fx.repo, 'android-signing.properties');
    fs.copyFileSync(fx.signingProps, inRepo);

    expect(
      fx.runApk({ RIFT_ANDROID_SIGNING: 'relative/signing.properties' }).status,
    ).not.toBe(0);
    expect(
      fx.runApk({
        RIFT_APP_VARIANT: 'test',
        RIFT_ANDROID_SIGNING: inRepo,
      }).status,
    ).not.toBe(0);
    expect(
      fx.runApk({
        RIFT_ANDROID_SIGNING: path.join(fx.signingDir, 'missing.properties'),
      }).status,
    ).not.toBe(0);
  });

  it.each(['storeFile', 'storePassword', 'keyAlias', 'keyPassword'])(
    'refuses signing properties missing %s without leaking secrets',
    (missingKey) => {
      const fx = createFixture();
      const entries = [
        `storeFile=${fx.keystore}`,
        'storePassword=secret-store-val',
        'keyAlias=rift',
        'keyPassword=secret-key-val',
      ].filter((line) => !line.startsWith(`${missingKey}=`));
      const badProps = path.join(
        fx.signingDir,
        `missing-${missingKey}.properties`,
      );
      fs.writeFileSync(badProps, `${entries.join('\n')}\n`);

      const res = fx.runApk({
        RIFT_APP_VARIANT: 'test',
        RIFT_ANDROID_SIGNING: badProps,
      });
      expect(res.status).not.toBe(0);
      expect(res.stderr).toContain(missingKey);
      expect(res.stdout + res.stderr).not.toContain('secret-store-val');
      expect(res.stdout + res.stderr).not.toContain('secret-key-val');
    },
  );

  it('refuses storeFile that is relative, missing, or inside the repo', () => {
    const fx = createFixture();
    const inRepoKey = path.join(fx.repo, 'rift.jks');
    fs.writeFileSync(inRepoKey, 'fake-key');

    for (const badStoreFile of [
      'relative.jks',
      path.join(fx.signingDir, 'missing.jks'),
      inRepoKey,
    ]) {
      const props = path.join(fx.signingDir, 'bad-store.properties');
      fs.writeFileSync(
        props,
        [
          `storeFile=${badStoreFile}`,
          'storePassword=p1',
          'keyAlias=rift',
          'keyPassword=p2',
          '',
        ].join('\n'),
      );
      const res = fx.runApk({ RIFT_ANDROID_SIGNING: props });
      expect(res.status).not.toBe(0);
      expect(res.stderr).toMatch(/storeFile/);
    }
  });
});

describe('scripts/apk-cert-check.sh', () => {
  // Each APK is given by the certificates apksigner finds in it; '' is an unsigned one, null a missing one.
  function check(certs, pin) {
    const fx = createFixture();
    if (pin !== undefined)
      fs.writeFileSync(path.join(fx.repo, 'mobile/release-cert.sha256'), pin);
    const apks = certs.map((cert, i) => {
      const apk = path.join(fx.root, `${i}.apk`);
      if (cert === null) return apk;
      fs.writeFileSync(apk, 'fake-apk');
      fs.writeFileSync(`${apk}.cert`, cert);
      return apk;
    });
    const res = spawnSync(
      path.join(fx.repo, 'scripts/apk-cert-check.sh'),
      apks,
      {
        env: { ...cleanBaseEnv(), ANDROID_HOME: fx.androidHome },
        encoding: 'utf8',
      },
    );
    return { status: res.status, stderr: res.stderr };
  }

  it('passes an update signed like the previous release', () => {
    expect(check([RELEASE_CERT, RELEASE_CERT])).toEqual({
      status: 0,
      stderr: '',
    });
  });

  it('reads the wording of newer build tools', () => {
    const cert = `V2 Signer: certificate SHA-256 digest: ${'a'.repeat(64)}\n`;
    expect(check([cert]).status).toBe(0);
  });

  it.each([
    ['unsigned', ['', RELEASE_CERT], /^安装包没有有效签名/],
    ['signed with another key', [OTHER_CERT, RELEASE_CERT], /^安装包.*不一致/],
    [
      'unlike the previous release',
      [RELEASE_CERT, OTHER_CERT],
      /^上一个正式版的安装包.*不一致/,
    ],
    ['missing', [null, RELEASE_CERT], /^找不到安装包/],
    [
      'without a previous release',
      [RELEASE_CERT, null],
      /^找不到上一个正式版的安装包/,
    ],
    ['one of several', [RELEASE_CERT, RELEASE_CERT, RELEASE_CERT], /用法/],
  ])('refuses one that is %s', (_, certs, why) => {
    const res = check(certs);
    expect(res.status).not.toBe(0);
    expect(res.stderr).toMatch(why);
  });

  it('refuses to run without a certificate to compare with', () => {
    const res = check([RELEASE_CERT], '\n');
    expect(res.status).not.toBe(0);
    expect(res.stderr).toMatch(/release-cert\.sha256/);
  });
});

describe('scripts/ci-android-signing.sh', () => {
  const validKeystore = Buffer.from([0xfe, 0xed, 0xfe, 0xed, 0x00, 0x01, 0x02]);
  const validBase64 = validKeystore.toString('base64');

  it('passes --check when all secrets are valid', () => {
    const res = runCiSigning(['--check'], {
      SIGNING_PREFIX: 'ANDROID_TEST',
      SIGNING_KEYSTORE_BASE64: `${validBase64.slice(0, 4)}\n  ${validBase64.slice(4)}\r\n`,
      SIGNING_STORE_PASSWORD: 'p1',
      SIGNING_KEY_ALIAS: 'rift-test',
      SIGNING_KEY_PASSWORD: 'p2',
    });
    expect(res.status).toBe(0);
    expect(res.stdout).toBe('');
  });

  it('reports all missing secret names in --check without leaking set secrets', () => {
    const res = runCiSigning(['--check'], {
      SIGNING_PREFIX: 'ANDROID_TEST',
      SIGNING_STORE_PASSWORD: 'very-secret-password',
    });
    expect(res.status).not.toBe(0);
    expect(res.stderr).toContain('ANDROID_TEST_KEYSTORE_BASE64');
    expect(res.stderr).toContain('ANDROID_TEST_KEY_ALIAS');
    expect(res.stderr).toContain('ANDROID_TEST_KEY_PASSWORD');
    expect(res.stderr).not.toContain('ANDROID_TEST_STORE_PASSWORD');
    expect(res.stdout + res.stderr).not.toContain('very-secret-password');
  });

  it('rejects invalid base64 without echoing it', () => {
    const res = runCiSigning(['--check'], {
      SIGNING_PREFIX: 'ANDROID_RELEASE',
      SIGNING_KEYSTORE_BASE64: '!!!bad-secret-b64!!!',
      SIGNING_STORE_PASSWORD: 'p1',
      SIGNING_KEY_ALIAS: 'rift',
      SIGNING_KEY_PASSWORD: 'p2',
    });
    expect(res.status).not.toBe(0);
    expect(res.stderr).toContain('ANDROID_RELEASE_KEYSTORE_BASE64');
    expect(res.stdout + res.stderr).not.toContain('bad-secret-b64');
  });

  it('writes chmod 600 keystore and escaped properties outside repo and works with mobile-apk.sh', () => {
    const fx = createFixture();
    const outDir = path.join(fx.root, 'runner-temp/rift-android-signing');
    const storePass = ' pass\\with=special#chars$1';
    const keyPass = 'key\\pass:2!';

    const prep = runCiSigning([outDir], {
      SIGNING_PREFIX: 'ANDROID_TEST',
      SIGNING_KEYSTORE_BASE64: `${validBase64}\n`,
      SIGNING_STORE_PASSWORD: storePass,
      SIGNING_KEY_ALIAS: 'rift-test',
      SIGNING_KEY_PASSWORD: keyPass,
    });
    expect(prep.status).toBe(0);
    const propsPath = prep.stdout.trim();
    expect(propsPath).toBe(path.join(outDir, 'android-signing.properties'));
    expect(prep.stdout + prep.stderr).not.toContain(storePass);
    expect(prep.stdout + prep.stderr).not.toContain(keyPass);
    expect(prep.stdout + prep.stderr).not.toContain(validBase64);

    const keystorePath = path.join(outDir, 'keystore.jks');
    expect(fs.statSync(outDir).mode & 0o777).toBe(0o700);
    expect(fs.statSync(keystorePath).mode & 0o777).toBe(0o600);
    expect(fs.statSync(propsPath).mode & 0o777).toBe(0o600);
    expect(fs.readFileSync(keystorePath).equals(validKeystore)).toBe(true);

    const propsContent = fs.readFileSync(propsPath, 'utf8');
    expect(propsContent).toContain(`storeFile=${keystorePath}\n`);
    expect(propsContent).toContain(
      'storePassword=\\ pass\\\\with=special#chars$1\n',
    );
    expect(propsContent).toContain('keyAlias=rift-test\n');
    expect(propsContent).toContain('keyPassword=key\\\\pass:2!\n');

    const build = fx.runApk({
      CI: 'true',
      RIFT_APP_VARIANT: 'test',
      RIFT_ANDROID_SIGNING: propsPath,
    });
    expect(build.status).toBe(0);
    expect(
      fs.existsSync(
        path.join(fx.repo, 'bin/rift-0.1.1-test-android-arm64.apk'),
      ),
    ).toBe(true);
  });

  it('refuses output directory inside the repository or relative path', () => {
    const env = {
      SIGNING_PREFIX: 'ANDROID_RELEASE',
      SIGNING_KEYSTORE_BASE64: validBase64,
      SIGNING_STORE_PASSWORD: 'p1',
      SIGNING_KEY_ALIAS: 'rift',
      SIGNING_KEY_PASSWORD: 'p2',
    };
    expect(runCiSigning(['relative-dir'], env).status).not.toBe(0);
    expect(
      runCiSigning([path.join(REPO_ROOT, 'tmp-signing-forbidden')], env).status,
    ).not.toBe(0);
  });

  it('rejects embedded newlines in password and leaves no partial files', () => {
    const outDir = path.join(makeTempDir('rift-nl-'), 'signing');
    const res = runCiSigning([outDir], {
      SIGNING_PREFIX: 'ANDROID_RELEASE',
      SIGNING_KEYSTORE_BASE64: validBase64,
      SIGNING_STORE_PASSWORD: 'line1\nline2',
      SIGNING_KEY_ALIAS: 'rift',
      SIGNING_KEY_PASSWORD: 'p2',
    });
    expect(res.status).not.toBe(0);
    expect(fs.existsSync(outDir)).toBe(false);
  });
});

describe('Android CI workflows secret isolation', () => {
  const testSecrets = [
    'ANDROID_TEST_KEYSTORE_BASE64',
    'ANDROID_TEST_STORE_PASSWORD',
    'ANDROID_TEST_KEY_ALIAS',
    'ANDROID_TEST_KEY_PASSWORD',
  ];
  const releaseSecrets = [
    'ANDROID_RELEASE_KEYSTORE_BASE64',
    'ANDROID_RELEASE_STORE_PASSWORD',
    'ANDROID_RELEASE_KEY_ALIAS',
    'ANDROID_RELEASE_KEY_PASSWORD',
  ];

  it('uses only ANDROID_TEST_* secrets in dev-build.yml', () => {
    const yml = fs.readFileSync(
      path.join(REPO_ROOT, '.github/workflows/dev-build.yml'),
      'utf8',
    );
    for (const s of testSecrets) expect(yml).toContain(`secrets.${s}`);
    for (const s of releaseSecrets) expect(yml).not.toContain(s);
  });

  it('uses only ANDROID_RELEASE_* secrets in release.yml', () => {
    const yml = fs.readFileSync(
      path.join(REPO_ROOT, '.github/workflows/release.yml'),
      'utf8',
    );
    for (const s of releaseSecrets) expect(yml).toContain(`secrets.${s}`);
    for (const s of testSecrets) expect(yml).not.toContain(s);
  });
});
