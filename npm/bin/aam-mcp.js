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

const args = process.argv.slice(2);
const helper = args[0] === 'helper';
if (helper) args.shift();

if (!suffix) {
  console.error(`android-agent-fast-mcp: unsupported platform ${platform}/${arch}`);
  process.exit(1);
}

const root = path.resolve(__dirname, '..');
const name = helper ? 'aam-helper' : 'aam-mcp';
const executable = path.join(root, 'dist', `${name}-${suffix}${platform === 'win32' ? '.exe' : ''}`);

if (!fs.existsSync(executable)) {
  console.error(`android-agent-fast-mcp: bundled binary not found: ${executable}`);
  console.error('This npm package is incomplete. Reinstall it or use the GitHub release binaries.');
  process.exit(1);
}

if (platform !== 'win32') {
  try { fs.chmodSync(executable, 0o755); } catch (_) {}
}

const child = spawn(executable, args, { stdio: 'inherit' });
child.on('error', (error) => {
  console.error(`android-agent-fast-mcp: failed to start ${name}: ${error.message}`);
  process.exit(1);
});
child.on('exit', (code, signal) => {
  if (signal) {
    process.kill(process.pid, signal);
  } else {
    process.exit(code === null ? 1 : code);
  }
});
