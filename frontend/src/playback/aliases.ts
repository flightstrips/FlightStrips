import path from 'node:path';

/** Shared by the dedicated build and its component integration tests only. */
export const playbackAliases = [
  {find: /^@\/store\/localHiddenStrips(?:\.ts)?$/, replacement: path.resolve(import.meta.dirname, 'local-hidden.ts')},
  {find: '@auth0/auth0-react', replacement: path.resolve(import.meta.dirname, 'passive-auth.ts')},
  {find: '@', replacement: path.resolve(import.meta.dirname, '..')},
];
