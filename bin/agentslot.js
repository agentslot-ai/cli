#!/usr/bin/env node

import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const pkg = require("../package.json");

const args = process.argv.slice(2);
const cmd = args[0] || "help";

function printHelp() {
  console.log(`AgentSlot CLI v${pkg.version}
Isolated seats & unified multi-protocol gateway for coding agents.

Usage:
  npx agentslot <command> [options]

Commands:
  auth <token>      Launch isolated local browser session for seat authorization
  connect <token>   Bridge a local self-hosted agent environment to AgentSlot
  status            Inspect active local bridge and gateway connectivity
  help              Show this help message

Options:
  -v, --version     Print CLI version
  -h, --help        Show help

Documentation:      https://agentslot.ai/docs
Dashboard:          https://app.agentslot.ai
Gateway Endpoint:   https://api.agentslot.dev`);
}

if (cmd === "-v" || cmd === "--version" || cmd === "version") {
  console.log(pkg.version);
  process.exit(0);
}

if (cmd === "-h" || cmd === "--help" || cmd === "help") {
  printHelp();
  process.exit(0);
}

if (cmd === "auth" || cmd === "connect" || cmd === "status") {
  console.log(
    `[agentslot] '${cmd}' requires an active seat token from https://app.agentslot.ai`
  );
  process.exit(0);
}

console.error(`[agentslot] Unknown command: ${cmd}\n`);
printHelp();
process.exit(1);
