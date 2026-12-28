import type { SnapConfig } from '@metamask/snaps-cli';

const config: SnapConfig = {
  input: 'src/index.tsx',
  output: {
    path: 'dist',
  },
  server: {
    port: 8081,
  },
};

export default config;
