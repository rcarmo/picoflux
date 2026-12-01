'use strict';

function runId(run) {
  if (run?.id === undefined || run?.id === null) return '';
  return String(run.id);
}

function isActiveRun(run) {
  return run?.status !== 'completed';
}

function newestFirst(items, field = 'created_at') {
  return [...items].sort((a, b) => new Date(b[field]) - new Date(a[field]));
}

function completedRetention(runs, keepRuns) {
  const keepRunIds = new Set();
  const activeRunIds = new Set();
  const keptPerWorkflow = new Map();

  for (const run of newestFirst(runs)) {
    const id = runId(run);
    if (!id) continue;
    if (isActiveRun(run)) {
      activeRunIds.add(id);
      continue;
    }

    const workflowId = String(run.workflow_id || run.name || 'unknown');
    const count = keptPerWorkflow.get(workflowId) || 0;
    if (count < keepRuns) {
      keepRunIds.add(id);
      keptPerWorkflow.set(workflowId, count + 1);
    }
  }

  const knownRunIds = new Set(runs.map(runId).filter(Boolean));
  return { keepRunIds, activeRunIds, knownRunIds };
}

function shouldDeleteArtifact(artifact, policy) {
  const id = String(artifact?.workflow_run?.id || '');
  if (id && (!policy.knownRunIds.has(id) || policy.activeRunIds.has(id))) return false;

  const created = new Date(artifact.created_at).getTime();
  const outsideRunWindow = id
    ? !policy.keepRunIds.has(id)
    : !policy.keepOrphanArtifactIds.has(artifact.id);
  return Boolean(artifact.expired || created < policy.cutoff || outsideRunWindow);
}

function shouldDeleteRun(run, policy) {
  return !isActiveRun(run) &&
    runId(run) !== policy.currentRunId &&
    new Date(run.created_at).getTime() < policy.cutoff;
}

function freshRunAllowsArtifactDeletion(artifact, freshRun) {
  if (!freshRun || isActiveRun(freshRun)) return false;
  const artifactId = String(artifact?.workflow_run?.id || '');
  if (!artifactId || artifactId !== runId(freshRun)) return false;
  const artifactAttempt = artifact?.workflow_run?.run_attempt;
  if (artifactAttempt === undefined) return Number(freshRun.run_attempt) === 1;
  return String(artifactAttempt) === String(freshRun.run_attempt);
}

function freshRunAllowsRunDeletion(staleRun, freshRun, currentRunId) {
  if (!freshRun || isActiveRun(staleRun) || runId(staleRun) === currentRunId) return false;
  return !isActiveRun(freshRun) &&
    runId(freshRun) === runId(staleRun) &&
    String(freshRun.run_attempt) === String(staleRun.run_attempt);
}

module.exports = {
  completedRetention,
  freshRunAllowsArtifactDeletion,
  freshRunAllowsRunDeletion,
  isActiveRun,
  newestFirst,
  shouldDeleteArtifact,
  shouldDeleteRun,
};
