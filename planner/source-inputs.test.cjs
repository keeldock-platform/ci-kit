'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const crypto = require('node:crypto');
const { extract } = require('./source-inputs.cjs');

function request(files) {
  const compiler = process.env.CI_TYPESCRIPT_COMPILER;
  assert.ok(compiler, 'provision reviewed TypeScript compiler for source extraction tests');
  const compilerHash = crypto.createHash('sha256').update(fs.readFileSync(compiler)).digest('hex');
  return { root: '/synthetic', files, compiler, compilerHash };
}

test('named, namespace, barrel, subpath and commented imports retain real inputs', () => {
  const result = extract(request({
    'alpha/test.ts': '// an ordinary comment\nimport { value } from "../beta/index.js";\n'
      + 'import * as space from "../beta/index.js"; import { value as v } from "pkg/sub";',
    'beta/package.json': '{"name":"pkg","exports":{"./sub":"./value.ts"}}',
    'beta/index.ts': 'export { value } from "./value.js";',
    'beta/value.ts': 'export const value = 1;',
  }));
  assert.deepEqual(result.unknown, []);
  assert.ok(result.facts.some(fact => fact.source === 'alpha/test.ts'
    && fact.input === 'beta/value.ts' && fact.kind === 'module-export'));
});

test('literal file reads are inputs and dynamic/environment reads refuse completeness', () => {
  const result = extract(request({
    'alpha/test.ts': 'import fs from "node:fs"; const fixture = new URL("../data/a.json", '
      + 'import.meta.url); fs.readFileSync(fixture); fs.readFileSync(process.env.INPUT); '
      + 'import(variable);',
    'data/a.json': '{}',
  }));
  assert.ok(result.facts.some(fact => fact.input === 'data/a.json' && fact.kind === 'path-read'));
  assert.ok(result.unknown.some(item => item.reason === 'dynamic file input'));
  assert.ok(result.unknown.some(item => item.reason === 'dynamic module input'));
  assert.ok(result.unknown.some(item => item.reason === 'environment input: INPUT'));
});

test('compiler substitution and missing local modules are refused', () => {
  const input = request({ 'alpha/test.ts': 'import "./missing.js";' });
  assert.ok(extract(input).unknown.some(item => item.reason.includes('unresolved import')));
  assert.throws(() => extract({ ...input, compilerHash: '0'.repeat(64) }), /identity mismatch/);
});

test('invalid configuration never becomes a complete graph', () => {
  const result = extract(request({ 'alpha/test.ts': 'export const value = 1;',
    'alpha/tsconfig.json': '{"compilerOptions":' }));
  assert.ok(result.unknown.some(item =>
    item.reason === 'TypeScript configuration is not resolved'));
});

test('reader aliases retain inputs and custom path operations remain unknown', () => {
  const result = extract(request({
    'alpha/test.ts': 'import { readFileSync as read } from "node:fs"; '
      + 'import { resolve as locate } from "node:path"; '
      + 'read(locate(__dirname, "../data/a.json")); '
      + 'const path = { join() { return "/synthetic/other.json"; } }; '
      + 'read(path.join(__dirname, "fake.json"));',
    'data/a.json': '{}',
  }));
  assert.ok(result.facts.some(fact => fact.input === 'data/a.json' && fact.kind === 'path-read'));
  assert.ok(result.unknown.some(item => item.reason === 'dynamic file input'));
  assert.ok(!result.facts.some(fact => fact.input.endsWith('fake.json')));
});

test('filesystem API aliases, promises and streams cannot silently omit a read', () => {
  const forms = [
    'fs.createReadStream(input)', 'const read = fs.readFileSync; read(input)',
    'fs.promises.readFile(input)', 'const p = fs.promises; p.readFile(input)',
    'const {readFile: read} = fs.promises; read(input)',
    'const handle = await fs.promises.open(input); await handle.readFile()',
    'fs[operation](input)', 'const read = fs.customReader; read(input)',
    'consume(fs)', 'require("node:fs").customReader(input)',
  ];
  for (const form of forms) {
    const result = extract(request({ 'alpha/test.ts': 'import * as fs from "node:fs"; '
      + 'const input = new URL("../data/a.json", import.meta.url); ' + form,
    'data/a.json': '{}' }));
    assert.ok(result.facts.some(f => f.input === 'data/a.json') || result.unknown.length, form);
  }
  const result = extract(request({ 'alpha/test.ts': 'import {readFile} from "node:fs/promises"; '
    + 'await readFile(new URL("../data/a.json", import.meta.url));', 'data/a.json': '{}' }));
  assert.ok(result.facts.some(f => f.input === 'data/a.json'));
});


test('FileHandle parameters cannot silently hide reads', () => {
  for (const operation of ['read', 'readv', 'readLines', 'readableWebStream', 'readFile']) {
    const result = extract(request({ 'alpha/test.ts':
      `export function consume(handle) { return handle.${operation}(); }` }));
    assert.ok(result.unknown.length, operation);
  }
});


test('unresolved filesystem capabilities deny by default', async t => {
  const forms = [
    'const fs = process.getBuiltinModule("fs"); fs["read" + "FileSync"](input)',
    'const get = process.getBuiltinModule; const fs = get("fs"); fs.readFileSync(input)',
    'const {getBuiltinModule: get} = process; get("fs")[operation](input)',
    'const fs = process.binding("fs"); fs[operation](input)',
    'const p = process; const bind = p.binding; bind("fs")[operation](input)',
    'const load = module.createRequire(import.meta.url); load("fs")[operation](input)',
    'import {createRequire as factory} from "node:module"; factory(url)("fs")[key](input)',
    'const name = "node:fs"; require(name)[operation](input)',
    'const name = "node:fs"; (await import(name))[operation](input)',
    'globalThis[key]("fs")[operation](input)',
    'globalThis["process"]["getBuiltinModule"]("fs")[operation](input)',
    'process[key]("fs")[operation](input)',
    'import * as fs from "node:fs"; fs[key](input)',
    'import fs from "node:fs/promises"; fs[key](input)',
    'import fs from "node:fs"; fs.promises[key](input)',
    'export function read(handle) { return handle[key](input); }',
    'export function read(handle) { const member = handle[key]; return member(input); }',
    'const object = globalThis; const get = object.getBuiltinModule; get("fs")[key](input)',
    'import {getBuiltinModule as get} from "node:process"; get("fs")[key](input)',
  ];
  for (const form of forms) {
    await t.test(form, () => {
      const result = extract(request({ 'alpha/test.ts':
        'const input = new URL("../data/a.json", import.meta.url); ' + form,
      'data/a.json': '{}' }));
      assert.ok(result.unknown.length, form);
    });
  }
});
