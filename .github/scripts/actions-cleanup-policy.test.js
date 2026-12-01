'use strict';

const assert = require('node:assert/strict');
const {
  completedRetention,
  freshRunAllowsArtifactDeletion,
  freshRunAllowsRunDeletion,
  isActiveRun,
  shouldDeleteArtifact,
  shouldDeleteRun,
} = require('./actions-cleanup-policy.js');

const runs = [
  { id: 40, workflow_id: 1, run_attempt: 1, status: 'completed', created_at: '2026-01-04T00:00:00Z' },
  { id: 30, workflow_id: 1, run_attempt: 1, status: 'completed', created_at: '2026-01-03T00:00:00Z' },
  { id: 20, workflow_id: 1, run_attempt: 1, status: 'completed', created_at: '2026-01-02T00:00:00Z' },
  { id: 10, workflow_id: 1, run_attempt: 2, status: 'completed', created_at: '2026-01-01T00:00:00Z' },
  { id: 50, workflow_id: 1, run_attempt: 1, status: 'queued', created_at: '2026-01-05T00:00:00Z' },
  { id: 60, workflow_id: 1, run_attempt: 3, status: 'in_progress', created_at: '2026-01-06T00:00:00Z' },
];
const cutoff = Date.parse('2026-01-02T12:00:00Z');
const retention = completedRetention(runs, 2);
assert.deepEqual([...retention.keepRunIds].sort(), ['30', '40']);
assert.deepEqual([...retention.activeRunIds].sort(), ['50', '60']);
assert.equal(isActiveRun(runs[4]), true);
assert.equal(isActiveRun(runs[0]), false);

const basePolicy = {
  ...retention,
  cutoff,
  keepOrphanArtifactIds: new Set(['orphan-new']),
  currentRunId: '60',
};
assert.equal(shouldDeleteArtifact({ id: 1, workflow_run: { id: 50 }, created_at: '2025-01-01T00:00:00Z' }, basePolicy), false, 'queued run artifacts must survive');
assert.equal(shouldDeleteArtifact({ id: 2, workflow_run: { id: 60 }, created_at: '2025-01-01T00:00:00Z' }, basePolicy), false, 'running rerun attempt must survive under the same run ID');
assert.equal(shouldDeleteArtifact({ id: 3, workflow_run: { id: 40 }, created_at: '2026-01-04T00:00:00Z' }, basePolicy), false, 'recent completed run artifact must survive');
assert.equal(shouldDeleteArtifact({ id: 4, workflow_run: { id: 10 }, created_at: '2025-12-01T00:00:00Z' }, basePolicy), true, 'old completed run outside the keep window must be deleted');
assert.equal(shouldDeleteArtifact({ id: 'orphan-new', created_at: '2026-01-06T00:00:00Z' }, basePolicy), false, 'recent orphan must survive');
assert.equal(shouldDeleteArtifact({ id: 'orphan-old', created_at: '2026-01-06T00:00:00Z' }, basePolicy), true, 'orphan outside its keep window must be deleted');
assert.equal(shouldDeleteRun(runs[4], basePolicy), false, 'queued run must not be deleted');
assert.equal(shouldDeleteRun(runs[5], basePolicy), false, 'running run must not be deleted');
assert.equal(shouldDeleteRun(runs[3], basePolicy), true, 'old completed run must be deleted');
assert.equal(shouldDeleteArtifact({ id: 5, workflow_run: { id: 999, run_attempt: 1 }, created_at: '2025-01-01T00:00:00Z' }, basePolicy), false, 'unknown run IDs fail closed');

const completedArtifact = { id: 6, workflow_run: { id: 10, run_attempt: 2 }, created_at: '2025-01-01T00:00:00Z' };
assert.equal(freshRunAllowsArtifactDeletion(completedArtifact, runs[3]), true, 'unchanged completed attempt may be deleted');
assert.equal(freshRunAllowsArtifactDeletion(completedArtifact, { ...runs[3], status: 'in_progress' }), false, 'active transition fails closed');
assert.equal(freshRunAllowsArtifactDeletion(completedArtifact, { ...runs[3], run_attempt: 3 }), false, 'new rerun attempt fails closed');
assert.equal(freshRunAllowsArtifactDeletion(completedArtifact, undefined), false, 'lookup failure fails closed');
assert.equal(freshRunAllowsArtifactDeletion({ id: 7, workflow_run: { id: 10 } }, { ...runs[3], run_attempt: 1 }), true, 'artifact without attempt metadata is deletable on a first attempt only');
assert.equal(freshRunAllowsArtifactDeletion({ id: 8, workflow_run: { id: 10 } }, { ...runs[3], run_attempt: 3 }), false, 'artifact without attempt metadata fails closed on reruns');
assert.equal(freshRunAllowsRunDeletion(runs[3], runs[3], '60'), true, 'unchanged stale run may be deleted');
assert.equal(freshRunAllowsRunDeletion(runs[3], { ...runs[3], status: 'queued' }, '60'), false, 'run becoming active fails closed');
assert.equal(freshRunAllowsRunDeletion(runs[3], { ...runs[3], run_attempt: 3 }, '60'), false, 'run rerun transition fails closed');
assert.equal(freshRunAllowsRunDeletion(runs[3], undefined, '60'), false, 'run lookup failure fails closed');

console.log('Actions cleanup policy tests passed');
