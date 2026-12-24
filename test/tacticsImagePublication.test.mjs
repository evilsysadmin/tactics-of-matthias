import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
const workflow = readFileSync(new URL('../.github/workflows/api.yml',import.meta.url),'utf8');

test('staging image candidate is main-only after both contracts, never a deployment',()=>{
 const job=workflow.slice(workflow.indexOf('\n  publish:\n'));
 assert.ok(job.startsWith('\n  publish:\n'));
 assert.match(job,/needs: \[api, image-contracts\]/);
 assert.match(job,/github\.event_name == 'push' && github\.ref == 'refs\/heads\/main' && github\.repository == 'evilsysadmin\/tactics-of-matthias'/);
 assert.match(job,/gh api "repos\/\$GITHUB_REPOSITORY\/commits\/main" --jq .sha/);
 assert.match(job,/steps\.admission\.outputs\.publish == 'true'/);
 assert.match(job,/tags: \$\{\{ env\.IMAGE \}\}:staging-\$\{\{ github\.sha \}\}/);
 assert.match(job,/file: api\/Dockerfile/);
 assert.match(job,/platforms: linux\/arm64,linux\/amd64/);
 assert.match(job,/subject-digest: \$\{\{ steps\.push\.outputs\.digest \}\}/);
 assert.match(job,/push-to-registry: true/);
 assert.doesNotMatch(job,/secrets\.(?!GITHUB_TOKEN)/);
 assert.doesNotMatch(job,/workflow_dispatch|:latest|:production/);
});
