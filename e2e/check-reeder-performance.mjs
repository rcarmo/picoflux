import { readFile } from "node:fs/promises";

const resultPath = process.argv[2];
const baselinePath = process.env.REEDER_BROWSER_PERF_BASELINE || new URL("../performance/reeder-browser-baseline-v1.json", import.meta.url).pathname;
const multiplier = Number(process.env.REEDER_BROWSER_PERF_MULTIPLIER || 1);
if (!resultPath) throw new Error("usage: node check-reeder-performance.mjs RESULT.json");
const result = JSON.parse(await readFile(resultPath, "utf8"));
const baseline = JSON.parse(await readFile(baselinePath, "utf8"));

function percentile(values, fraction) {
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.min(sorted.length - 1, Math.max(0, Math.ceil(sorted.length * fraction) - 1))];
}
function summary(samples) {
  return {
    medianTwoRAF: percentile(samples.map(sample => sample.twoRAF), .5),
    p95TwoRAF: percentile(samples.map(sample => sample.twoRAF), .95),
    maxLongTasks: Math.max(...samples.map(sample => sample.longTasks)),
    maxLongTaskTotal: Math.max(...samples.map(sample => sample.longTaskTotal)),
    maxDroppedFrames: Math.max(...samples.map(sample => sample.droppedFrames)),
    maxWorstGap: Math.max(...samples.map(sample => sample.worstGap)),
    maxCLS: Math.max(...samples.map(sample => sample.cls)),
  };
}
function fail(message) { failures.push(message); }

const failures = [];
const expectedProfiles = ["phone", "tablet"];
const expectedViewports = {phone:{width:393,height:852}, tablet:{width:834,height:900}};
const finiteNonNegative = value => Number.isFinite(value) && value >= 0;
if (result.schema !== 1) failures.push(`result schema=${result.schema} is unsupported`);
if (result.cpuRate !== 4) failures.push(`result CPU rate=${result.cpuRate}, expected 4`);
if (!finiteNonNegative(multiplier) || multiplier <= 0) failures.push(`budget multiplier ${multiplier} is invalid`);
if (!Array.isArray(result.profiles)) failures.push("result profiles are not an array");
const profiles = Array.isArray(result.profiles) ? result.profiles : [];
for (const name of expectedProfiles) {
  if (profiles.filter(profile => profile?.name === name).length !== 1) failures.push(`${name}: expected exactly one profile, found ${profiles.filter(profile => profile?.name === name).length}`);
}
if (profiles.length !== expectedProfiles.length) failures.push(`expected ${expectedProfiles.length} profiles, found ${profiles.length}`);
console.log(`budget=${baseline.schema} multiplier=${multiplier}`);
for (const profile of profiles) {
  const limits = baseline.profiles[profile.name];
  if (!limits) { fail(`${profile.name}: baseline profile missing`); continue; }
  if (profile.cpuRate !== 4 || result.cpuRate !== 4) fail(`${profile.name}: CPU rate is not 4x`);
  const viewport = expectedViewports[profile.name];
  if (!viewport || profile.viewport?.width !== viewport.width || profile.viewport?.height !== viewport.height) fail(`${profile.name}: viewport=${JSON.stringify(profile.viewport)}, expected=${JSON.stringify(viewport)}`);
  if (!Number.isInteger(profile.rows) || profile.rows < 100) fail(`${profile.name}: rendered rows=${profile.rows}, expected >=100`);
  if (!Number.isInteger(profile.samples) || profile.samples < 5 || profile.samples !== result.samples) fail(`${profile.name}: samples=${profile.samples}, result=${result.samples}; expected matching >=5`);
  for (const transition of ["pane", "back"]) {
    if (!Array.isArray(profile[transition]) || profile[transition].length !== profile.samples) {
      fail(`${profile.name}/${transition}: expected ${profile.samples} samples, found ${profile[transition]?.length ?? 0}`);
      continue;
    }
    for (const metric of ["twoRAF", "longTasks", "longTaskTotal", "droppedFrames", "worstGap", "cls"]) {
      if (profile[transition].some(sample => !finiteNonNegative(sample?.[metric]))) fail(`${profile.name}/${transition}: missing, negative or non-finite ${metric}`);
    }
  }
  for (const transition of ["pane", "back"]) {
    if (!Array.isArray(profile[transition]) || profile[transition].length !== profile.samples || profile[transition].some(sample => ["twoRAF", "longTasks", "longTaskTotal", "droppedFrames", "worstGap", "cls"].some(metric => !finiteNonNegative(sample?.[metric])))) continue;
    const stats = summary(profile[transition]);
    const budget = limits[transition];
    const p95Limit = budget.p95TwoRAF * multiplier;
    const longTaskLimit = budget.maxLongTasks * multiplier;
    const droppedLimit = budget.maxDroppedFrames * multiplier;
    const gapLimit = budget.maxWorstGap * multiplier;
    const clsLimit = budget.maxCLS * multiplier;
    console.log(`${profile.name}/${transition}: median=${stats.medianTwoRAF.toFixed(1)}ms p95=${stats.p95TwoRAF.toFixed(1)}ms longTasks=${stats.maxLongTasks} dropped=${stats.maxDroppedFrames} worstGap=${stats.maxWorstGap.toFixed(1)}ms CLS=${stats.maxCLS.toFixed(4)}; limits p95=${p95Limit.toFixed(1)}ms longTasks=${longTaskLimit.toFixed(1)} dropped=${droppedLimit.toFixed(1)} worstGap=${gapLimit.toFixed(1)}ms CLS=${clsLimit.toFixed(4)}`);
    if (stats.p95TwoRAF > p95Limit) fail(`${profile.name}/${transition}: p95 two-rAF ${stats.p95TwoRAF.toFixed(1)}ms > ${p95Limit.toFixed(1)}ms`);
    if (stats.maxLongTasks > longTaskLimit) fail(`${profile.name}/${transition}: ${stats.maxLongTasks} long tasks > ${longTaskLimit.toFixed(1)}`);
    if (stats.maxDroppedFrames > droppedLimit) fail(`${profile.name}/${transition}: ${stats.maxDroppedFrames} dropped frames > ${droppedLimit.toFixed(1)}`);
    if (stats.maxWorstGap > gapLimit) fail(`${profile.name}/${transition}: worst frame gap ${stats.maxWorstGap.toFixed(1)}ms > ${gapLimit.toFixed(1)}ms`);
    if (stats.maxCLS > clsLimit) fail(`${profile.name}/${transition}: CLS ${stats.maxCLS.toFixed(4)} > ${clsLimit.toFixed(4)}`);
  }
}
if (failures.length) {
  console.error(`Reeder browser performance regression(s):\n- ${failures.join("\n- ")}`);
  process.exit(1);
}
console.log("Reeder browser performance gate passed.");
