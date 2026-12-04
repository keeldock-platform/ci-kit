import fs from 'node:fs';
import assert from 'node:assert/strict';
import { test } from 'node:test';

test('policy/configuration', () => {
  const config = JSON.parse(fs.readFileSync('.kd-ci.json', 'utf8'));
  assert.equal(config.concern, 'canary');
  assert.equal(config.kit_api, 1);
  assert.equal(config.unit_roots.length, 7);
  const shared = JSON.parse(fs.readFileSync('ci/units.json', 'utf8'));
  assert.deepEqual(shared.units.map(unit => unit.id), ['synthetic-policy']);
  assert.equal(shared.units[0].cache.policy, 'none');
});
