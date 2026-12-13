// Jest config for the live contract test only: src/api, the app's real API client, against
// a real qmember server. scripts/contract-test.sh (repository root) starts the server and runs
// this; see docs/ENGINEERING.md §2.
//
// It is jest-expo's preset (transform, resolver, test environment) without the preset's setup
// files. Those replace the global fetch with Expo's native fetch, which is a stub under Jest, so
// no request would ever reach the server. With them gone, the client's default fetch is Node's.
// src/api imports nothing from React Native or Expo, so it needs none of their mocks.
const preset = require('jest-expo/jest-preset');

module.exports = {
  ...preset,
  rootDir: __dirname,
  setupFiles: [],
  testMatch: ['<rootDir>/src/api/__tests__/contract.live.test.ts'],
  testPathIgnorePatterns: ['/node_modules/', '/android/'],
};
