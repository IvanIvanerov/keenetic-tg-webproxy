#!/usr/bin/env node
'use strict';

/*
 * npx launcher for keenetic-tg-webproxy.
 *
 * Works directly from GitHub without publishing to npm:
 *   npx github:IvanIvanerov/keenetic-tg-webproxy --hostname proxy.example.com
 *   npx github:IvanIvanerov/keenetic-tg-webproxy doctor --remote
 *   npx github:IvanIvanerov/keenetic-tg-webproxy tui
 *   npx github:IvanIvanerov/keenetic-tg-webproxy tui --once
 *   npx github:IvanIvanerov/keenetic-tg-webproxy uninstall --purge
 *
 * The launcher is a thin wrapper that runs the repository's bash scripts on
 * the target Linux host, using sudo when not already root. It has no runtime
 * dependencies besides Node.js 18+.
 */

const { spawnSync } = require('child_process');
const fs = require('fs');
const path = require('path');

let pkg = { version: '0.0.0' };
try {
  pkg = require('../package.json');
} catch (_) {
  // Keep going with a placeholder version if package metadata is missing.
}

const ROOT = path.resolve(__dirname, '..');
const IS_WINDOWS = process.platform === 'win32';
const ETC_DIR = '/etc/keenetic-tg-webproxy';
const LINK_FILE = path.join(ETC_DIR, 'tg-webproxy-link.txt');
const TUI_INSTALLED_BIN = '/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui';

const HELP = `keenetic-tg-webproxy ${pkg.version} — Telegram WEB proxy behind KeenDNS

Usage:
  npx github:IvanIvanerov/keenetic-tg-webproxy [install] [options]
  npx github:IvanIvanerov/keenetic-tg-webproxy doctor [--remote]
  npx github:IvanIvanerov/keenetic-tg-webproxy tui [options]
  npx github:IvanIvanerov/keenetic-tg-webproxy link
  npx github:IvanIvanerov/keenetic-tg-webproxy uninstall [--purge]
  npx github:IvanIvanerov/keenetic-tg-webproxy version | help

Commands:
  install     Install or upgrade the stack on this Linux host (default).
              Requires root; the launcher uses sudo automatically.
  doctor      Run read-only health checks (--remote also probes KeenDNS).
  tui         Open the terminal monitoring dashboard (sessions, clients,
              traffic, events, system); no root required. Pass --once for a
              plain-text snapshot or --once --json for machine-readable output.
  link        Print the generated tg://webproxy link from the config dir.
  uninstall   Stop and remove services, binaries, and configuration.
  version     Print the launcher version.
  help        Show this help.

Install options (passed to scripts/install.sh):
  --hostname HOST            public KeenDNS hostname (required), e.g. proxy.example.com
  --listen ADDR              ingress listen address (default: 0.0.0.0:8004)
  --http-backend ADDR        loopback tproxy-server address (default: 127.0.0.1:8082)
  --raw-backend ADDR         loopback tg-ws-proxy address (default: 127.0.0.1:18004)
  --admin-listen ADDR        ingress health listener (default: 127.0.0.1:8084)
  --site-dir DIR             custom static site directory (must contain index.html)
  --secret HEX               existing 32-hex MTProto secret (default: reuse or generate)
  --tg-ws-proxy-bin PATH     prebuilt tg-ws-proxy binary
  --tproxy-server-bin PATH   prebuilt tproxy-server binary
  --ingress-bin PATH         prebuilt tg-webproxy-ingress binary
  --tui-bin PATH             prebuilt tg-webproxy-tui binary
  --no-start                 install files and units without starting services
  --help                     show install.sh help and exit

Examples:
  npx github:IvanIvanerov/keenetic-tg-webproxy --hostname proxy.example.com
  npx github:IvanIvanerov/keenetic-tg-webproxy install --hostname proxy.example.com
  npx github:IvanIvanerov/keenetic-tg-webproxy doctor --remote
  npx github:IvanIvanerov/keenetic-tg-webproxy tui
  npx github:IvanIvanerov/keenetic-tg-webproxy tui --once --json
  npx github:IvanIvanerov/keenetic-tg-webproxy uninstall --purge

After publishing to npm the same commands work as:
  npx keenetic-tg-webproxy@latest --hostname proxy.example.com
`;

function isRoot() {
  return typeof process.getuid === 'function' && process.getuid() === 0;
}

function fail(message, code) {
  process.stderr.write(`error: ${message}\n`);
  process.exit(typeof code === 'number' ? code : 1);
}

function hasHelpFlag(args) {
  return args.includes('--help') || args.includes('-h');
}

function runScript(scriptName, args) {
  if (IS_WINDOWS) {
    fail('keenetic-tg-webproxy installs services on Linux only; run it on the target Linux host (WSL is not supported).');
  }
  const scriptPath = path.join(ROOT, scriptName);
  if (!fs.existsSync(scriptPath)) {
    fail(`cannot find ${scriptName} next to the launcher; use "npx github:IvanIvanerov/keenetic-tg-webproxy" or run from a full repository checkout.`);
  }

  // Help output never needs root; run bash directly without asking for sudo.
  const helpOnly = hasHelpFlag(args);
  let command;
  let commandArgs;
  if (isRoot() || helpOnly) {
    command = 'bash';
    commandArgs = [scriptPath].concat(args);
  } else {
    command = 'sudo';
    commandArgs = ['--', 'bash', scriptPath].concat(args);
  }

  const result = spawnSync(command, commandArgs, { stdio: 'inherit' });
  if (result.error) {
    if (result.error.code === 'ENOENT') {
      if (command === 'sudo') {
        fail('this command needs root privileges: re-run as root or install sudo. No sudo binary was found.');
      }
      fail('bash was not found on PATH; it is required to run the installer.');
    }
    fail(`failed to start ${command}: ${result.error.message}`);
  }
  if (result.signal) {
    process.exit(1);
  }
  process.exit(typeof result.status === 'number' ? result.status : 1);
}

function runTUI(args) {
  if (IS_WINDOWS) {
    fail('the monitoring TUI runs on the target Linux host (WSL is not supported).');
  }
  let command;
  let commandArgs;
  const envBin = process.env.TG_WEBPROXY_TUI_BIN;
  if (envBin && fs.existsSync(envBin)) {
    command = envBin;
    commandArgs = args;
  } else if (fs.existsSync(TUI_INSTALLED_BIN)) {
    command = TUI_INSTALLED_BIN;
    commandArgs = args;
  } else {
    // Not installed yet: allow running the same TUI directly from the package
    // checkout when Go is available (useful for `npx ... tui --once`).
    const probe = spawnSync('go', ['version'], { stdio: 'ignore' });
    if (!probe.error && probe.status === 0) {
      command = 'go';
      commandArgs = ['run', '-ldflags', `-X main.version=${pkg.version}`, './cmd/tg-webproxy-tui'].concat(args);
    } else {
      fail(`monitoring TUI is not installed at ${TUI_INSTALLED_BIN}; run the installer first, or install Go 1.22+ to run it from source.`);
    }
  }
  const result = spawnSync(command, commandArgs, { stdio: 'inherit', cwd: ROOT });
  if (result.error) {
    if (result.error.code === 'ENOENT') {
      fail(`failed to start ${command}: command not found.`);
    }
    fail(`failed to start ${command}: ${result.error.message}`);
  }
  if (result.signal) {
    process.exit(1);
  }
  process.exit(typeof result.status === 'number' ? result.status : 1);
}

function showLink(args) {
  if (args.length > 0) {
    fail(`unexpected arguments for link: ${args.join(' ')}`);
  }
  let content;
  if (IS_WINDOWS) {
    fail('the link file is stored on the Linux host running the stack.');
  }
  if (isRoot()) {
    if (!fs.existsSync(LINK_FILE)) {
      fail(`no link file at ${LINK_FILE}; run the installer first.`);
    }
    content = fs.readFileSync(LINK_FILE, 'utf8');
  } else {
    const result = spawnSync('sudo', ['--', 'cat', LINK_FILE], { encoding: 'utf8' });
    if (result.error && result.error.code === 'ENOENT') {
      fail('this command needs root privileges to read the link file; install sudo or run as root.');
    }
    if (result.error) {
      fail(`failed to read ${LINK_FILE}: ${result.error.message}`);
    }
    if (result.status !== 0) {
      fail(`could not read ${LINK_FILE}; run the installer first.`);
    }
    content = result.stdout || '';
  }
  const link = content.trim();
  if (!link) {
    fail(`${LINK_FILE} is empty; run the installer first.`);
  }
  process.stdout.write(`Proxy link: ${link}\n`);
  try {
    const url = new URL(link);
    const server = url.searchParams.get('server');
    const secret = url.searchParams.get('secret');
    if (server) {
      process.stdout.write(`Server:     ${server}\n`);
    }
    if (secret) {
      process.stdout.write(`Secret:     ${secret}\n`);
    }
  } catch (_) {
    // The file may contain a custom link; printing the raw line is enough.
  }
  process.stdout.write(`Link file:  ${LINK_FILE}\n`);
  process.stdout.write('Keep the link and secret private: anyone with them can use your relay.\n');
}

function main(argv) {
  const args = argv.slice(2);
  if (args.length === 0) {
    // Avoid asking for sudo before the user has seen what is required.
    process.stdout.write(HELP);
    process.exit(2);
  }

  const first = args[0];
  switch (first) {
    case 'install':
      runScript('scripts/install.sh', args.slice(1));
      break;
    case 'doctor':
    case 'check':
      runScript('scripts/doctor.sh', args.slice(1));
      break;
    case 'tui':
    case 'monitor':
      runTUI(args.slice(1));
      break;
    case 'uninstall':
    case 'remove':
      runScript('scripts/uninstall.sh', args.slice(1));
      break;
    case 'link':
      showLink(args.slice(1));
      break;
    case 'version':
    case '--version':
    case '-v':
      process.stdout.write(`${pkg.version}\n`);
      break;
    case 'help':
    case '--help':
    case '-h':
      process.stdout.write(HELP);
      break;
    default:
      if (first.startsWith('-')) {
        // Treat leading flags as install options:
        //   npx github:... --hostname proxy.example.com
        runScript('scripts/install.sh', args);
      } else {
        fail(`unknown command: ${first} (try "help")`, 2);
      }
  }
}

main(process.argv);
