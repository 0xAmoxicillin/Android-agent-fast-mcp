#!/usr/bin/env node
const { spawn } = require('child_process');
const fs = require('fs');
const path = require('path');

const platform = process.platform;
const arch = process.arch;
const suffix = {
  'darwin-arm64': 'darwin-arm64',
  'darwin-x64': 'darwin-amd64',
  'linux-x64': 'linux-amd64',
  'linux-arm64': 'linux-arm64',
  'win32-x64': 'windows-amd64',
}[`${platform}-${arch}`];

if (!suffix) {
  console.error(`aam-helper: unsupported platform ${platform}/${arch}`);
  process.exit(1);
}

const executable = path.join(
  path.resolve(__dirname, '..'),
  'dist',
  `aam-helper-${suffix}${platform === 'win32' ? '.exe' : ''}`
);

if (!fs.existsSync(executable)) {
  console.error(`aam-helper: bundled binary not found: ${executable}`);
  process.exit(1);
}
if (platform !== 'win32') {
  try { fs.chmodSync(executable, 0o755); } catch (_) {}
}

const child = spawn(executable, process.argv.slice(2), { stdio: 'inherit' });
child.on('error', (error) => {
  console.error(`aam-helper: failed to start: ${error.message}`);
  process.exit(1);
});
child.on('exit', (code, signal) => {
  if (signal) process.kill(process.pid, signal);
  else process.exit(code === null ? 1 : code);
});
