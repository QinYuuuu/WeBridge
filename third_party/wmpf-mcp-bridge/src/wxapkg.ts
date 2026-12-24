import crypto from "node:crypto";
import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";

const MAX_PACKAGE_BYTES = 256 * 1024 * 1024;
export interface PackageFile { name: string; content: Buffer }

export function decryptPackage(raw: Buffer, appId?: string): Buffer {
  if (raw[0] === 0xbe) return raw;
  if (raw.subarray(0, 6).toString("ascii") !== "V1MMWX") throw new Error("Unsupported wxapkg format");
  if (raw.length < 1030) throw new Error("Truncated V1MMWX header");
  if (!appId || !/^wx[0-9a-f]{16}$/i.test(appId)) throw new Error("Encrypted packages require a valid wx AppID");
  const key = crypto.pbkdf2Sync(appId, "saltiest", 1000, 32, "sha1");
  const aes = crypto.createDecipheriv("aes-256-cbc", key, Buffer.from("the iv: 16 bytes"));
  aes.setAutoPadding(false);
  const header = Buffer.concat([aes.update(raw.subarray(6, 1030)), aes.final()]).subarray(0, 1023);
  const tail = Buffer.from(raw.subarray(1030));
  const xor = appId.charCodeAt(appId.length - 2);
  for (let i = 0; i < tail.length; i++) tail[i] ^= xor;
  return Buffer.concat([header, tail]);
}

function packageName(name: string): string {
  // Archive names conventionally start with '/', but must never escape the output root.
  if (name.includes("\\") || name.includes(":" ) || /[\x00-\x1f]/.test(name)) throw new Error(`Unsafe package path: ${JSON.stringify(name)}`);
  const parts = name.replace(/^\/+/, "").split("/");
  if (parts.some(p => !p || p === "." || p === ".." || /[. ]$/.test(p) || /^(con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)/i.test(p))) {
    throw new Error(`Unsafe package path: ${JSON.stringify(name)}`);
  }
  return parts.join("/");
}

export function unpackPackage(data: Buffer): PackageFile[] {
  if (data.length < 18 || data[0] !== 0xbe || data[13] !== 0xed) throw new Error("Invalid wxapkg header (check AppID if encrypted)");
  const indexEnd = 14 + data.readUInt32BE(5);
  const bodyLength = data.readUInt32BE(9);
  const count = data.readUInt32BE(14);
  if (indexEnd < 18 || indexEnd > data.length || bodyLength !== data.length - indexEnd || count > 100_000) throw new Error("Invalid wxapkg lengths");
  let cursor = 18;
  const files: PackageFile[] = [];
  const names = new Set<string>();
  const directories = new Set<string>();
  const ranges: { start: number; end: number }[] = [];
  let outputBytes = 0;
  for (let i = 0; i < count; i++) {
    if (cursor + 4 > indexEnd) throw new Error("Truncated wxapkg index");
    const length = data.readUInt32BE(cursor);
    cursor += 4;
    if (length === 0 || length > 4096 || cursor + length + 8 > indexEnd) throw new Error("Invalid wxapkg filename length");
    const name = packageName(data.subarray(cursor, cursor + length).toString("utf8"));
    cursor += length;
    const offset = data.readUInt32BE(cursor);
    const size = data.readUInt32BE(cursor + 4);
    cursor += 8;
    if (offset < indexEnd || offset + size > data.length) throw new Error(`Invalid file bounds: ${name}`);
    const key = process.platform === "win32" ? name.toLowerCase() : name;
    if (names.has(key)) throw new Error(`Duplicate package path: ${name}`);
    if (directories.has(key)) throw new Error(`Package file/directory collision: ${name}`);
    const parts = key.split("/");
    for (let depth = 1; depth < parts.length; depth++) {
      const parent = parts.slice(0, depth).join("/");
      if (names.has(parent)) throw new Error(`Package file/directory collision: ${name}`);
      directories.add(parent);
    }
    names.add(key);
    outputBytes += size;
    if (outputBytes > MAX_PACKAGE_BYTES) throw new Error("Expanded package exceeds 256 MiB");
    if (size) ranges.push({ start: offset, end: offset + size });
    files.push({ name, content: data.subarray(offset, offset + size) });
  }
  if (cursor !== indexEnd) throw new Error("wxapkg index length mismatch");
  ranges.sort((a, b) => a.start - b.start);
  for (let i = 1; i < ranges.length; i++) {
    if (ranges[i].start < ranges[i - 1].end) throw new Error("Overlapping wxapkg file ranges");
  }
  return files;
}

export async function readPackage(filename: string, appId?: string): Promise<PackageFile[]> {
  const stat = await fs.stat(filename);
  if (!stat.isFile() || stat.size > MAX_PACKAGE_BYTES) throw new Error("Package must be a file no larger than 256 MiB");
  return unpackPackage(decryptPackage(await fs.readFile(filename), appId));
}

export async function extractPackage(filename: string, outputDir: string, appId?: string) {
  const files = await readPackage(filename, appId);
  const root = path.resolve(outputDir);
  // A new directory prevents existing junctions/symlinks and files from redirecting writes.
  await fs.mkdir(path.dirname(root), { recursive: true });
  await fs.mkdir(root);
  for (const file of files) {
    const destination = path.join(root, ...file.name.split("/"));
    await fs.mkdir(path.dirname(destination), { recursive: true });
    await fs.writeFile(destination, file.content, { flag: "wx" });
  }
  return { outputDir: root, files: files.map(f => ({ name: f.name, size: f.content.length })) };
}

function defaultRoots(): string[] {
  const home = os.homedir();
  if (process.platform === "win32") return [
    path.join(process.env.APPDATA || path.join(home, "AppData/Roaming"), "Tencent/xwechat/radium/Applet/packages"),
    path.join(home, "Documents/WeChat Files/Applet")
  ];
  if (process.platform === "darwin") return [path.join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/users")];
  return [];
}

export async function listPackages(baseDir?: string, limit = 300) {
  const roots = baseDir ? [path.resolve(baseDir)] : defaultRoots();
  const packages: { path: string; name: string; appId?: string; size: number }[] = [];
  const errors: { path: string; error: string }[] = [];
  let visited = 0;
  async function walk(dir: string, depth: number): Promise<void> {
    if (depth > 16 || visited >= 20_000 || packages.length >= limit) return;
    try {
      for (const entry of await fs.readdir(dir, { withFileTypes: true })) {
        if (++visited > 20_000 || packages.length >= limit) break;
        const filename = path.join(dir, entry.name);
        if (entry.isDirectory()) await walk(filename, depth + 1);
        else if (entry.isFile() && /\.wxapkg$/i.test(entry.name)) {
          packages.push({ path: filename, name: entry.name, appId: filename.match(/wx[0-9a-f]{16}/i)?.[0], size: (await fs.stat(filename)).size });
        }
      }
    } catch (error) { errors.push({ path: dir, error: String(error) }); }
  }
  for (const root of roots) await walk(root, 0);
  return { roots, packages, errors, truncated: packages.length >= limit || visited >= 20_000 };
}
