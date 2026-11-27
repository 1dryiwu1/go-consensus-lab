import { mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { join, resolve } from "node:path";
import { gzipSync } from "node:zlib";

const root = resolve(import.meta.dirname, "..");
const dist = join(root, "dist");
const assets = join(dist, "assets");
const env = { ...process.env, GOOS: "js", GOARCH: "wasm", CGO_ENABLED: "0", GOTOOLCHAIN: "local" };
function go(args, options = {}) {
  return execFileSync("go", args, { cwd: root, maxBuffer: 8 * 1024 * 1024, ...options });
}
function gzipFile(path, data) {
  writeFileSync(path, gzipSync(data, { level: 6 }));
}


mkdirSync(assets, { recursive: true });
for (const file of readdirSync(join(root, "web"))) writeFileSync(join(dist,file),readFileSync(join(root,"web",file)));
for (const file of ["browser-api.js", "compiler-worker.js"]) writeFileSync(join(dist,file),readFileSync(join(root,"pages",file)));
const page = join(dist, "index.html");
const html = readFileSync(page, "utf8");
const scriptTag = '<script defer src="./app.js"></script>';
if (!html.includes(scriptTag)) throw Error("Could not find application entry point");
writeFileSync(page, html.replace(scriptTag, '<script defer src="./browser-api.js"></script>\n' + scriptTag));
writeFileSync(join(dist, ".nojekyll"), "");

const goroot = go(["env", "GOROOT"]).toString().trim();
writeFileSync(join(dist,"wasm_exec.js"),readFileSync(join(goroot,"lib","wasm","wasm_exec.js")));
writeFileSync(join(dist,"go-LICENSE.txt"),readFileSync(join(goroot,"LICENSE")));
writeFileSync(join(assets, "lab.json"), go(["run", ".", "-pages-metadata"]));
for (const tool of ["compile", "link"]) {
  console.log("Building browser Go " + tool);
  const output = join(assets, tool + ".wasm");
  go(["build", "-trimpath", "-ldflags=-s -w", "-o", output, "cmd/" + tool], { env, stdio: "inherit" });
  gzipFile(output + ".gz", readFileSync(output));
  rmSync(output);
}
console.log("Packing Go standard library for the simulator");
const importcfg = [];
const index = [];
const archives = [];
let offset = 0;
const exports = go(["list", "-trimpath", "-deps", "-export",
  "-f", "{{if .Standard}}{{if .Export}}{{.ImportPath}}={{.Export}}{{end}}{{end}}", "./worker"], { env }).toString();
for (const line of exports.split(/\r?\n/).filter(Boolean)) {
  const split = line.indexOf("=");
  const name = line.slice(0, split);
  const archive = readFileSync(line.slice(split + 1));
  const target = "/stdlib/" + index.length + ".a";
  index.push([target, offset, archive.length]);
  offset += archive.length;
  archives.push(archive);
  importcfg.push("packagefile " + name + "=" + target);
}
writeFileSync(join(assets, "stdlib.json"), JSON.stringify({ index, importcfg: importcfg.join("\n") + "\n" }));
gzipFile(join(assets, "stdlib.bin.gz"), Buffer.concat(archives));
for (const file of ["compile.wasm.gz", "link.wasm.gz", "stdlib.bin.gz"]) {
  console.log(file, (statSync(join(assets,file)).size / 1048576).toFixed(1) + " MiB");
}


