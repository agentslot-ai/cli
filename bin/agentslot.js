#!/usr/bin/env node

import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";

const require = createRequire(import.meta.url);
const pkg = require("../package.json");

function platformAsset() {
  const plat = process.platform;
  const arch = process.arch;
  if (plat === "darwin" && arch === "arm64") return { asset: "agentslot-darwin-arm64.tar.gz", bin: "agentslot", zip: false };
  if (plat === "darwin" && arch === "x64") return { asset: "agentslot-darwin-amd64.tar.gz", bin: "agentslot", zip: false };
  if (plat === "linux" && arch === "x64") return { asset: "agentslot-linux-amd64.tar.gz", bin: "agentslot", zip: false };
  if (plat === "linux" && arch === "arm64") return { asset: "agentslot-linux-arm64.tar.gz", bin: "agentslot", zip: false };
  if (plat === "win32" && arch === "x64") return { asset: "agentslot-windows-amd64.zip", bin: "agentslot.exe", zip: true };
  throw new Error(`Unsupported platform: ${plat}/${arch}. Build from source with: go install github.com/agentslot-ai/cli/cmd/agentslot@v${pkg.version}`);
}

function cacheBinaryPath(binName) {
  const versionDir = `v${pkg.version}`;
  if (process.platform === "win32") {
    const base = process.env.LOCALAPPDATA || path.join(os.homedir(), "AppData", "Local");
    return path.join(base, "AgentSlot", "cli", versionDir, binName);
  }
  const base = process.env.XDG_DATA_HOME || path.join(os.homedir(), ".local", "share");
  return path.join(base, "agentslot", "cli", versionDir, binName);
}

function downloadBases() {
  if (process.env.AGENTSLOT_DOWNLOAD_BASE) {
    return [process.env.AGENTSLOT_DOWNLOAD_BASE.replace(/\/+$/, "")];
  }
  return [
    `https://github.com/agentslot-ai/cli/releases/download/v${pkg.version}`,
    "https://app.agentslot.ai/downloads/agentslot",
  ];
}

async function fetchBuffer(url) {
  const res = await fetch(url, { redirect: "follow" });
  if (!res.ok) {
    throw new Error(`HTTP ${res.status} fetching ${url}`);
  }
  return Buffer.from(await res.arrayBuffer());
}

function expectedSha256(sumsText, assetName) {
  for (const line of sumsText.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const parts = trimmed.split(/\s+/);
    if (parts.length >= 2 && parts[1] === assetName) {
      return parts[0].toLowerCase();
    }
  }
  return "";
}

function extractArchive(archivePath, destDir, isZip) {
  if (isZip) {
    const res = spawnSync(
      "powershell",
      [
        "-NoProfile",
        "-NonInteractive",
        "-Command",
        `Expand-Archive -LiteralPath '${archivePath.replace(/'/g, "''")}' -DestinationPath '${destDir.replace(/'/g, "''")}' -Force`,
      ],
      { stdio: "pipe", encoding: "utf8" }
    );
    if (res.status !== 0) {
      throw new Error(`Failed to extract ${archivePath}: ${res.stderr || res.stdout}`);
    }
    return;
  }
  const res = spawnSync("tar", ["-xzf", archivePath, "-C", destDir], { stdio: "pipe", encoding: "utf8" });
  if (res.status !== 0) {
    throw new Error(`Failed to extract ${archivePath}: ${res.stderr || res.stdout}`);
  }
}

async function ensureBinary() {
  if (process.env.AGENTSLOT_BINARY) {
    return process.env.AGENTSLOT_BINARY;
  }
  const { asset, bin, zip } = platformAsset();
  const targetPath = cacheBinaryPath(bin);
  if (fs.existsSync(targetPath)) {
    return targetPath;
  }

  const errors = [];
  for (const base of downloadBases()) {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "agentslot-cli-"));
    try {
      const archiveBuf = await fetchBuffer(`${base}/${asset}`);
      const sumsBuf = await fetchBuffer(`${base}/SHA256SUMS`);
      const expected = expectedSha256(sumsBuf.toString("utf8"), asset);
      if (!expected) {
        throw new Error(`SHA256SUMS at ${base} does not contain ${asset}`);
      }
      const actual = createHash("sha256").update(archiveBuf).digest("hex").toLowerCase();
      if (actual !== expected) {
        throw new Error(`SHA-256 mismatch for ${asset} from ${base}`);
      }

      const archivePath = path.join(tmpDir, asset);
      const extractDir = path.join(tmpDir, "extract");
      fs.mkdirSync(extractDir, { recursive: true });
      fs.writeFileSync(archivePath, archiveBuf);
      extractArchive(archivePath, extractDir, zip);

      const extractedBin = path.join(extractDir, bin);
      if (!fs.existsSync(extractedBin)) {
        throw new Error(`Archive ${asset} did not contain ${bin}`);
      }
      if (process.platform !== "win32") {
        fs.chmodSync(extractedBin, 0o755);
      }

      fs.mkdirSync(path.dirname(targetPath), { recursive: true });
      const stagedPath = `${targetPath}.tmp-${process.pid}`;
      fs.copyFileSync(extractedBin, stagedPath);
      if (process.platform !== "win32") {
        fs.chmodSync(stagedPath, 0o755);
      }
      fs.renameSync(stagedPath, targetPath);
      return targetPath;
    } catch (err) {
      errors.push(`${base}: ${err.message}`);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  }

  throw new Error(
    `Failed to download native agentslot binary (${asset}).\n` +
      errors.map((e) => `  - ${e}`).join("\n") +
      `\nInstall directly via: curl -fsSL https://agentslot.ai/install.sh | sh`
  );
}

async function main() {
  const binPath = await ensureBinary();
  const res = spawnSync(binPath, process.argv.slice(2), { stdio: "inherit" });
  if (res.error) {
    console.error(`[agentslot] Failed to execute ${binPath}: ${res.error.message}`);
    process.exit(1);
  }
  process.exit(res.status ?? 1);
}

main().catch((err) => {
  console.error(`[agentslot] ${err.message}`);
  process.exit(1);
});
