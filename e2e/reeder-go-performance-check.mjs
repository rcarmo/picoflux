import { readFile } from "node:fs/promises";

const [logPath] = process.argv.slice(2);
const baselinePath = process.env.REEDER_GO_PERF_BASELINE || new URL("../performance/reeder-go-baseline-v1.json", import.meta.url).pathname;
const multiplier = Number(process.env.REEDER_GO_PERF_MULTIPLIER || 1);
if (!logPath) throw new Error("usage: node reeder-go-performance-check.mjs BENCH.log");
const lines = (await readFile(logPath, "utf8")).split("\n");
const baseline = JSON.parse(await readFile(baselinePath, "utf8"));
const samples = new Map();
let current = "";
for (const line of lines) {
  const declaration = line.match(/(BenchmarkReeder[A-Za-z]+)-\d+/);
  if (declaration) current = declaration[1];
  const values = line.match(/([0-9.]+)\s+ns\/op\s+([0-9.]+)\s+B\/op\s+([0-9.]+)\s+allocs\/op/);
  if (current && values) {
    if (!samples.has(current)) samples.set(current, []);
    samples.get(current).push({ns:Number(values[1]), bytes:Number(values[2]), allocs:Number(values[3])});
  }
}
function median(values) {
  const sorted = [...values].sort((a,b) => a-b);
  return sorted[Math.floor(sorted.length / 2)];
}
const failures = [];
console.log(`budget=${baseline.schema} multiplier=${multiplier}`);
for (const [name, expected] of Object.entries(baseline.benchmarks)) {
  const rows = samples.get(name) || [];
  if (rows.length < 5) { failures.push(`${name}: expected >=5 samples, found ${rows.length}`); continue; }
  const actual = {ns:median(rows.map(row => row.ns)), bytes:median(rows.map(row => row.bytes)), allocs:median(rows.map(row => row.allocs))};
  const limits = {ns:expected.maxNS * multiplier, bytes:expected.maxBytes * multiplier, allocs:expected.maxAllocs * multiplier};
  console.log(`${name}: median=${actual.ns.toFixed(0)}ns ${actual.bytes.toFixed(0)}B ${actual.allocs}allocs (${rows.length} samples); limits=${limits.ns.toFixed(0)}ns ${limits.bytes.toFixed(0)}B ${limits.allocs.toFixed(1)}allocs`);
  if (actual.ns > limits.ns) failures.push(`${name}: median ${actual.ns.toFixed(0)}ns > ${limits.ns.toFixed(0)}ns`);
  if (actual.bytes > limits.bytes) failures.push(`${name}: median ${actual.bytes.toFixed(0)}B > ${limits.bytes.toFixed(0)}B`);
  if (actual.allocs > limits.allocs) failures.push(`${name}: median ${actual.allocs.toFixed(2)}allocs > ${limits.allocs.toFixed(2)}allocs`);
}
if (failures.length) {
  console.error(`Reeder Go performance regression(s):\n- ${failures.join("\n- ")}`);
  process.exit(1);
}
console.log("Reeder Go performance gate passed.");
