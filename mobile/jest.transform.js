const preset = require('jest-expo/jest-preset');

// jest-expo's own transform with the React compiler on, as in the packaged app: it drops dependencies a component does
// not use, so code that relies on them works in tests and not on the phone.
const [babelJest, options] = preset.transform['\\.[jt]sx?$'];
module.exports = require(babelJest).default.createTransformer({
  ...options,
  caller: { ...options.caller, supportsReactCompiler: true },
});
