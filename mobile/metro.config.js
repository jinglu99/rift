const path = require('node:path');
const { getDefaultConfig } = require('expo/metro-config');

const config = getDefaultConfig(__dirname);
// Pure TS shared with the desktop app lives outside this project.
config.watchFolders = [
  ...(config.watchFolders ?? []),
  path.resolve(__dirname, '../shared'),
];
// Babel helpers injected into those files must still resolve from this project's node_modules.
config.resolver.nodeModulesPaths = [
  ...(config.resolver.nodeModulesPaths ?? []),
  path.resolve(__dirname, 'node_modules'),
];
module.exports = config;
