import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

// A separate full-census fixture contract; the established fixture remains unchanged by default.
export function enableUnitRoute(target) {
  const file = path.join(target, 'ci/units.json');
  const definition = JSON.parse(fs.readFileSync(file, 'utf8'));
  definition.units.push({
    schema: 1, id: 'synthetic-policy', owner: 'test-maintainers',
    paths: ['ci/**', '.kd-ci.json', '.gitignore', 'package.json', 'package-lock.json',
      'private-test-content.txt'],
    test_paths: [], inputs: [], platforms: ['linux-debian'],
    required_in: ['affected', 'full', 'candidate'], timeout_seconds: 60,
    resources: { weight: 1 }, needs: [], depends_on: [], optional_contracts: [],
    cache: { policy: 'none' }, assertions: [], outputs: { visibility: 'private-runner-only' },
    pack: 'workspace', cost_class: 'quick', checks: {
      lint: { census: ['policy/configuration'], paths: ['ci/**', '.kd-ci.json'],
        test_paths: [], inputs: [], platforms: ['linux-debian'], needs: [], depends_on: [],
        variants: [], assertions: [], reports: ['ci/reports/policy.xml'],
        commands: { default: [{ cwd: '.', argv: ['node', '--test', '--test-reporter=junit',
          '--test-reporter-destination=ci/reports/policy.xml', 'ci/unit-policy.test.mjs'] }] } },
    },
  });
  for (const pack of Object.values(definition.packs)) pack.tools.node = 'v24.22.1';
  fs.writeFileSync(file, JSON.stringify(definition, null, 2) + '\n');
  const fixture = path.dirname(fileURLToPath(import.meta.url));
  fs.copyFileSync(path.join(fixture, 'unit-policy.test.mjs'),
    path.join(target, 'ci/unit-policy.test.mjs'));
  fs.appendFileSync(path.join(target, 'ci/setup.mjs'),
    "\nfs.mkdirSync('ci/reports', {recursive:true,mode:0o700});\n");
  for (const name of ['native-ios-simulator', 'native-android-emulator', 'native-web-linux']) {
    const descriptor = path.join(target, name, 'ci-unit.json');
    const unit = JSON.parse(fs.readFileSync(descriptor, 'utf8'));
    unit.paths = [name + '/**'];
    unit.test_paths = [];
    unit.checks.unit.paths = [name + '/**'];
    unit.checks.unit.test_paths = [];
    unit.checks.unit.inputs.push('ci/native*');
    fs.writeFileSync(descriptor, JSON.stringify(unit, null, 2) + '\n');
  }
}

await import('./materialize.mjs');
enableUnitRoute(process.argv[2]);
